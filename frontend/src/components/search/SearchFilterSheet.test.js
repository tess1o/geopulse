import { flushPromises, mount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import { afterEach, describe, expect, it } from 'vitest'
import SearchFilterSheet from './SearchFilterSheet.vue'

describe('search filter sheet', () => {
  let wrapper
  const open = async (value) => {
    wrapper = mount(SearchFilterSheet, {
      props: { visible: true, filters: [{ kind: 'dates', icon: 'pi pi-calendar', name: 'Dates' }, { kind: 'weather', icon: 'pi pi-cloud', name: 'Weather', value }] },
      global: { plugins: [PrimeVue] }, attachTo: document.body
    })
    await flushPromises()
  }
  const button = text => [...document.querySelectorAll('.p-drawer button')].find(item => item.textContent.includes(text))
  afterEach(() => wrapper.unmount())

  it('lists the filters with their values and opens the one that is tapped', async () => {
    await open('Rain')
    expect(button('Weather').textContent).toContain('Rain')
    button('Dates').click()
    expect(wrapper.emitted('edit')).toEqual([['dates']])
    button('Clear filters').click()
    expect(wrapper.emitted('clear')).toHaveLength(1)
    button('Show days').click()
    expect(wrapper.emitted('update:visible')).toEqual([[false]])
  })

  it('has nothing to clear without active filters', async () => {
    await open(undefined)
    expect(button('Clear filters')).toBeUndefined()
  })
})
