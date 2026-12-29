import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import DigestHeader from './DigestHeader.vue'

vi.mock('@/composables/useTimezone', async () => {
  const { default: dayjs } = await import('dayjs')
  return { useTimezone: () => ({ now: () => dayjs('2026-03-01') }) }
})

const mountHeader = (props) => mount(DigestHeader, {
  props,
  global: { stubs: { Button: { props: ['icon'], emits: ['click'], template: '<button :data-icon="icon" @click="$emit(\'click\')" />' } } }
})

describe('DigestHeader period selects', () => {
  it('sit between the arrows and change the period', async () => {
    const wrapper = mountHeader({ viewMode: 'monthly', year: 2026, month: 3 })
    const selects = wrapper.findAll('.period-navigation select')

    expect(selects.map((select) => select.element.value)).toEqual(['2026', '3'])
    await selects[1].setValue(1)

    expect(wrapper.emitted('period-changed')).toEqual([[{ viewMode: 'monthly', year: 2026, month: 1 }]])
  })

  it('still show the year after the arrow goes back past 2020', async () => {
    const wrapper = mountHeader({ viewMode: 'yearly', year: 2020, month: null })

    await wrapper.find('[data-icon="pi pi-chevron-left"]').trigger('click')

    expect(wrapper.find('select').element.value).toBe('2019')
  })
})
