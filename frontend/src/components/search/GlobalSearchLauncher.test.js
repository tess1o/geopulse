import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import PrimeVue from 'primevue/config'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useAuthStore } from '@/stores/auth'
import GlobalSearchLauncher from './GlobalSearchLauncher.vue'

const route = vi.hoisted(() => ({ path: '/app/trips' }))
vi.mock('vue-router', () => ({ useRoute: () => route }))
vi.mock('./LocationSearchBar.vue', () => ({
  default: { name: 'LocationSearchBar', props: { inline: Boolean, autofocus: Boolean }, emits: ['select'], template: '<input class="location-search" />' }
}))

const Dialog = { props: ['visible', 'header'], emits: ['update:visible'], template: '<div v-if="visible" role="dialog" :aria-label="header"><slot /></div>' }

function mountLauncher() {
  return mount(GlobalSearchLauncher, { global: { plugins: [PrimeVue], stubs: { Dialog } } })
}

describe('global search launcher button', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    useAuthStore().isAuthenticated = true
    route.path = '/app/trips'
  })

  it('opens the launcher in a dialog on any app page and closes it after a choice', async () => {
    const wrapper = mountLauncher()
    const button = wrapper.get('button[aria-label="Search"]')
    expect(button.text()).toContain('Search')
    await button.trigger('click')
    const bar = wrapper.getComponent({ name: 'LocationSearchBar' })
    expect(bar.props()).toMatchObject({ inline: true, autofocus: true })
    bar.vm.$emit('select')
    await flushPromises()
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  })

  it('stays out of the way on the search page and for signed-out visitors', () => {
    route.path = '/app/search'
    expect(mountLauncher().find('button').exists()).toBe(false)
    route.path = '/app/trips'
    useAuthStore().isAuthenticated = false
    expect(mountLauncher().find('button').exists()).toBe(false)
  })
})
