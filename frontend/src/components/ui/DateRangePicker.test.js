import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useTimelineLabelsStore } from '@/stores/timelineLabels'
import { useDateRangeStore } from '@/stores/dateRange'
import { useTimezone } from '@/composables/useTimezone'

const DatePickerStub = {
  name: 'DatePicker',
  props: {
    modelValue: { default: null },
    manualInput: { type: Boolean, default: false },
    placeholder: { default: null },
    ariaLabel: { default: null },
    inputId: { default: null }
  },
  template: '<div><input class="date-picker-stub" :id="inputId" :aria-label="ariaLabel" :data-manual-input="String(manualInput)" :data-placeholder="placeholder" /><slot name="footer" /></div>'
}

const mountPicker = async (props = {}) => {
  const pinia = createPinia()
  setActivePinia(pinia)
  vi.spyOn(useTimelineLabelsStore(), 'fetchTimelineLabels').mockResolvedValue()

  const DateRangePicker = (await import('./DateRangePicker.vue')).default

  return mount(DateRangePicker, {
    props,
    global: {
      plugins: [pinia],
      stubs: {
        DatePicker: DatePickerStub,
        FloatLabel: { template: '<div><slot /></div>' },
        DateRangePresetSelect: { name: 'DateRangePresetSelect', props: ['options'], template: '<div />' }
      }
    }
  })
}

describe('DateRangePicker typed input', () => {
  beforeEach(() => {
    useTimezone().setDateFormat('MDY')
  })

  it('accepts typed ranges by default', async () => {
    const input = (await mountPicker()).get('.date-picker-stub')

    expect(input.attributes('data-manual-input')).toBe('true')
    // The placeholder teaches the exact `start - end` shape PrimeVue parses.
    expect(input.attributes('data-placeholder')).toBe('MM/DD/YYYY - MM/DD/YYYY')
  })

  it('still allows picker-only consumers to opt out', async () => {
    const input = (await mountPicker({ manualInput: false })).get('.date-picker-stub')

    expect(input.attributes('data-manual-input')).toBe('false')
  })
})

describe('DateRangePicker accessible name', () => {
  it('uses a controlled range without modifying the shared range', async () => {
    useTimezone().setTimezone('UTC')
    useTimezone().setDateFormat('MDY')
    const initial = ['2026-12-10T00:00:00Z', '2026-12-16T23:59:59Z']
    const wrapper = await mountPicker({ modelValue: initial })
    const store = useDateRangeStore()
    const shared = store.dateRange
    expect(wrapper.get('input').attributes('aria-label')).toContain('12/10/2026')
    wrapper.findComponent(DatePickerStub).vm.$emit('update:modelValue', [new Date(2026, 11, 21), new Date(2026, 11, 22)])
    expect(wrapper.emitted('update:modelValue')[0][0][0]).toContain('2026-12-21')
    expect(store.dateRange).toEqual(shared)
    wrapper.unmount()
  })

  it('names the input with the selected range', async () => {
    useTimezone().setTimezone('UTC')
    useTimezone().setDateFormat('MDY')
    const wrapper = await mountPicker({ pickerId: 'navbar-dates' })
    useDateRangeStore().setDateRange(['2026-12-10T00:00:00Z', '2026-12-16T23:59:59Z'])
    await wrapper.vm.$nextTick()
    expect(wrapper.get('input').attributes('aria-label')).toBe('Select Dates: 12/10/2026 – 12/16/2026')
    expect(wrapper.get('input').attributes('id')).toBe('navbar-dates')
    wrapper.unmount()
  })
})

describe('DateRangePicker calendar presets', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-03-11T12:00:00Z'))
    useTimezone().setTimezone('America/New_York')
    useTimezone().setDateFormat('MDY')
  })

  afterEach(() => {
    vi.useRealTimers()
    useTimezone().setTimezone('UTC')
  })

  it.each([
    ['thisWeek', 'MDY', '2026-03-08T05:00:00.000Z', '2026-03-12T03:59:59.999Z'],
    ['thisWeek', 'DMY', '2026-03-09T04:00:00.000Z', '2026-03-12T03:59:59.999Z'],
    ['thisMonth', 'MDY', '2026-03-01T05:00:00.000Z', '2026-03-12T03:59:59.999Z'],
    ['previousCalendarMonth', 'MDY', '2026-02-01T05:00:00.000Z', '2026-03-01T04:59:59.999Z']
  ])('sets %s with %s dates using local calendar boundaries', async (value, format, start, end) => {
    useTimezone().setDateFormat(format)
    const wrapper = await mountPicker()
    const select = wrapper.getComponent({ name: 'DateRangePresetSelect' })
    expect(select.props('options').map(option => option.value)).toContain(value)
    select.vm.$emit('change', { value })
    expect(useDateRangeStore().dateRange).toEqual([start, end])
    expect(wrapper.emitted('date-change').at(-1)).toEqual([[start, end]])
    wrapper.unmount()
  })

  it('handles leap years and the previous year for calendar Last month', async () => {
    const wrapper = await mountPicker()
    const select = wrapper.getComponent({ name: 'DateRangePresetSelect' })
    vi.setSystemTime(new Date('2024-03-15T12:00:00Z'))
    select.vm.$emit('change', { value: 'previousCalendarMonth' })
    expect(useDateRangeStore().dateRange).toEqual(['2024-02-01T05:00:00.000Z', '2024-03-01T04:59:59.999Z'])
    vi.setSystemTime(new Date('2026-01-15T12:00:00Z'))
    select.vm.$emit('change', { value: 'previousCalendarMonth' })
    expect(useDateRangeStore().dateRange).toEqual(['2025-12-01T05:00:00.000Z', '2026-01-01T04:59:59.999Z'])
    wrapper.unmount()
  })

  it('keeps lastMonth as the existing rolling 30 day preset', async () => {
    const wrapper = await mountPicker()
    wrapper.getComponent({ name: 'DateRangePresetSelect' }).vm.$emit('change', { value: 'lastMonth' })
    const range = useTimezone().getLastMonthRange()
    expect(useDateRangeStore().dateRange).toEqual([range.start, range.end])
    wrapper.unmount()
  })
})
