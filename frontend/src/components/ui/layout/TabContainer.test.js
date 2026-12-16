import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import TabContainer from './TabContainer.vue'

describe('TabContainer keyboard navigation', () => {
  it('uses roving focus, arrows, Home/End, and explicit activation', async () => {
    const wrapper = mount(TabContainer, { attachTo: document.body, props: {
      tabs: [{ key: 'stays', label: 'Stays' }, { key: 'trips', label: 'Trips' }, { key: 'gaps', label: 'Gaps' }]
    } })
    const tabs = wrapper.findAll('[role="tab"]')
    expect(tabs).toHaveLength(3)
    expect(tabs[0].attributes('aria-selected')).toBe('true')
    expect(tabs[1].attributes('tabindex')).toBe('-1')
    await tabs[0].trigger('keydown', { key: 'ArrowRight' })
    expect(document.activeElement).toBe(tabs[1].element)
    await tabs[1].trigger('keydown', { key: 'Enter' })
    expect(wrapper.emitted('tab-change').at(-1)).toEqual([{ index: 1 }])
    await tabs[1].trigger('keydown', { key: 'End' })
    expect(document.activeElement).toBe(tabs[2].element)
    await tabs[2].trigger('keydown', { key: ' ' })
    expect(wrapper.emitted('tab-change').at(-1)).toEqual([{ index: 2 }])
    await tabs[2].trigger('keydown', { key: 'ArrowRight' })
    expect(document.activeElement).toBe(tabs[0].element)
    wrapper.unmount()
  })
})
