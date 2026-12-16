import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, defineStore, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { defineComponent, inject, onUnmounted, ref, watch } from 'vue'
import { describe, expect, it, vi } from 'vitest'
import { useDateRangeStore } from '@/stores/dateRange'
import MainAppPage from './MainAppPage.vue'

vi.mock('@/stores/auth', () => ({
  useAuthStore: defineStore('auth', { state: () => ({ defaultDateRangePreset: 'today' }) })
}))
vi.mock('@/components/ui/layout/AppLayout.vue', () => ({
  default: { template: '<div><slot name="navbar" /><main class="gp-app-main"><slot /></main></div>' }
}))
vi.mock('@/components/ui/layout/AppNavbarWithDatePicker.vue', () => ({
  default: { template: '<nav><slot name="end-before" /></nav>' }
}))
vi.mock('@/components/search/LocationSearchBar.vue', () => ({
  default: { name: 'LocationSearchBar', emits: ['select'], template: '<input class="location-search" />' }
}))

const Button = { template: '<button><slot /></button>' }
const Dialog = { props: ['visible'], template: '<div v-if="visible" role="dialog"><slot /></div>' }

const mountShell = async () => {
  const pinia = createPinia()
  setActivePinia(pinia)
  const reportFetch = vi.fn()
  const dashboardFetch = vi.fn()
  const reportUnmount = vi.fn()
  const makePage = (fetch, unmount = () => {}) => defineComponent({
    setup() {
      watch(() => useDateRangeStore().dateRange, fetch, { immediate: true })
      onUnmounted(unmount)
    },
    template: '<div />'
  })
  const Timeline = defineComponent({
    name: 'TimelinePage',
    setup() {
      return {
        count: ref(0),
        share: inject('shareDialogVisible'),
        reconstruction: inject('timelineReconstructionRequestToken')
      }
    },
    template: '<button class="timeline-state" @click="count++">{{ count }} {{ share }} {{ reconstruction }}</button>'
  })
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{
      path: '/app', component: MainAppPage,
      children: [
        { path: 'timeline', component: Timeline },
        { path: 'timeline-reports', component: makePage(reportFetch, reportUnmount) },
        { path: 'dashboard', component: makePage(dashboardFetch) }
      ]
    }]
  })
  await router.push('/app/timeline?start=2026-12-01&end=2026-12-10')
  await router.isReady()
  const wrapper = mount({ template: '<router-view />' }, {
    global: { plugins: [pinia, router], stubs: { Button, Dialog }, directives: { tooltip: () => {} } }
  })
  await flushPromises()
  return { wrapper, router, dates: useDateRangeStore(), reportFetch, dashboardFetch, reportUnmount }
}

describe('Main app shell', () => {
  it('renders routes without tabs and keeps only Timeline alive', async () => {
    const { wrapper, router, dates, reportFetch, reportUnmount, dashboardFetch } = await mountShell()
    expect(wrapper.find('[role="tablist"]').exists()).toBe(false)
    expect(wrapper.findComponent({ name: 'TabContainer' }).exists()).toBe(false)
    await wrapper.get('.timeline-state').trigger('click')
    await router.push({ path: '/app/timeline-reports', query: router.currentRoute.value.query })
    await flushPromises()
    await router.push({ path: '/app/dashboard', query: router.currentRoute.value.query })
    await flushPromises()
    expect(reportUnmount).toHaveBeenCalledOnce()
    const reportCalls = reportFetch.mock.calls.length
    await router.push({ path: '/app/timeline', query: router.currentRoute.value.query })
    await flushPromises()
    expect(wrapper.get('.timeline-state').text()).toBe('1 false 0')
    const dashboardCalls = dashboardFetch.mock.calls.length
    dates.setDateRange(['2026-12-02T00:00:00.000Z', '2026-12-03T23:59:59.999Z'])
    await flushPromises()
    expect(reportFetch).toHaveBeenCalledTimes(reportCalls)
    expect(dashboardFetch).toHaveBeenCalledTimes(dashboardCalls)
    expect(router.currentRoute.value.query).toEqual({ start: '2026-12-02', end: '2026-12-03' })
    wrapper.unmount()
  })

  it('retains date query synchronization on Reports and Dashboard', async () => {
    const { wrapper, router, dates } = await mountShell()
    for (const path of ['/app/timeline-reports', '/app/dashboard']) {
      await router.push(`${path}?start=2026-11-01&end=2026-11-05`)
      await flushPromises()
      expect(dates.dateRange.map(value => value.slice(0, 10))).toEqual(['2026-11-01', '2026-11-05'])
      dates.setDateRange(['2026-11-02T00:00:00.000Z', '2026-11-03T23:59:59.999Z'])
      await flushPromises()
      expect(router.currentRoute.value.query).toEqual({ start: '2026-11-02', end: '2026-11-03' })
    }
    wrapper.unmount()
  })

  it('opens the existing search in a dialog and closes it after selection', async () => {
    const { wrapper } = await mountShell()
    await wrapper.get('button[aria-label="Search locations and pages"]').trigger('click')
    expect(wrapper.find('[role="dialog"] .location-search').exists()).toBe(true)
    wrapper.findAllComponents({ name: 'LocationSearchBar' }).at(-1).vm.$emit('select')
    await flushPromises()
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    await wrapper.get('button[aria-label="Share timeline"]').trigger('click')
    await wrapper.get('button[aria-label="Add missing timeline data"]').trigger('click')
    expect(wrapper.get('.timeline-state').text()).toBe('0 true 1')
    wrapper.unmount()
  })
})
