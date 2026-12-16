import { mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import { useTimezone } from '@/composables/useTimezone'
import FavoriteDateTimeInput from './FavoriteDateTimeInput.vue'

const calendar = { name: 'DatePicker', props: ['modelValue'], emits: ['update:modelValue'], template: '<input />' }
it('shows the profile timezone before a date is entered', () => {
  const wrapper = mount(FavoriteDateTimeInput, { props: { id: 'empty' },
    global: { stubs: { DatePicker: calendar, InputText: true, Checkbox: true, Button: true } } })
  expect(wrapper.text()).toContain('Dates and times use ' + useTimezone().getTimezone())
  expect(wrapper.emitted('update:invalid')).toEqual([[true]])
  wrapper.unmount()
})

it('explains that an end date stops applying at the start of that day', () => {
  const wrapper = mount(FavoriteDateTimeInput, { props: { id: 'end', end: true, modelValue: '2026-06-01T00:00:00Z' },
    global: { stubs: { DatePicker: calendar, InputText: true, Checkbox: true, Button: true } } })
  expect(wrapper.text()).toContain('Stops at the start of')
  expect(wrapper.text()).toContain('use another name')
  wrapper.unmount()
})

it('keeps an explicitly cleared time incomplete instead of substituting midnight', async () => {
  const wrapper = mount(FavoriteDateTimeInput, { props: { id: 'time', modelValue: '2026-06-01T12:30:00Z' },
    global: { stubs: { DatePicker: calendar, InputText: true, Checkbox: true, Button: true } } })
  wrapper.vm.onTime('')
  await wrapper.vm.$nextTick()
  expect(wrapper.emitted('update:modelValue').at(-1)).toEqual([null])
  expect(wrapper.emitted('update:invalid').at(-1)).toEqual([true])
  wrapper.unmount()
})
it('keeps the complete imported instant unchanged until an input edit', async () => {
  const value = '2026-11-01T05:30:42.123456Z'
  const wrapper = mount(FavoriteDateTimeInput, { props: { id: 'bound', modelValue: value, allowNow: true },
    global: { stubs: { DatePicker: calendar, InputText: true, Checkbox: true, Button: true } } })
  expect(wrapper.emitted('update:modelValue')).toBeUndefined()
  await wrapper.setProps({ modelValue: '2026-11-01T06:30:00.000000Z' })
  expect(wrapper.emitted('update:modelValue')).toBeUndefined()
  vi.useFakeTimers(); vi.setSystemTime(new Date('2026-11-30T12:34:56.789Z'))
  wrapper.vm.setNow()
  expect(wrapper.emitted('update:modelValue').at(-1)[0]).toBe('2026-11-30T12:34:56.789Z')
  vi.useRealTimers(); wrapper.unmount()
})

it('emits an incomplete bound for a skipped DST time while retaining the invalid local input', async () => {
  const timezone = useTimezone()
  const previousZone = timezone.getTimezone()
  timezone.setTimezone('America/New_York')
  const wrapper = mount(FavoriteDateTimeInput, { props: { id: 'dst', modelValue: '2026-03-08T06:30:00Z' },
    global: { stubs: { DatePicker: calendar, InputText: true, Checkbox: true, Button: true } } })
  try {
    wrapper.vm.onTime('02:30')
    await wrapper.vm.$nextTick()
    expect(wrapper.emitted('update:modelValue').at(-1)).toEqual([null])
    expect(wrapper.text()).toContain('does not exist')
    await wrapper.setProps({ modelValue: null })
    expect(wrapper.vm.time).toBe('02:30')
    expect(wrapper.vm.exists).toBe(false)
  } finally { wrapper.unmount(); timezone.setTimezone(previousZone) }
})

it('picks the time in the profile 12- or 24-hour format, whatever the browser uses', async () => {
  const timezone = useTimezone()
  const previous = timezone.getTimeFormat()
  const stubs = { DatePicker: { name: 'DatePicker', props: ['modelValue', 'timeOnly', 'hourFormat'], emits: ['update:modelValue'], template: '<input />' },
    Checkbox: true, Button: true }
  try {
    for (const [format, hours] of [['24h', '24'], ['12h', '12']]) {
      timezone.setTimeFormat(format)
      const wrapper = mount(FavoriteDateTimeInput, { props: { id: 'format', modelValue: '2026-06-01T12:30:00Z' }, global: { stubs } })
      const picker = wrapper.findAllComponents({ name: 'DatePicker' }).find(item => item.props('timeOnly') !== undefined && item.props('timeOnly') !== false)
      expect(picker.props('hourFormat')).toBe(hours)
      picker.vm.$emit('update:modelValue', new Date(2000, 0, 1, 16, 21))
      await wrapper.vm.$nextTick()
      expect(wrapper.vm.time).toBe('16:21')
      wrapper.unmount()
    }
  } finally { timezone.setTimeFormat(previous) }
})
