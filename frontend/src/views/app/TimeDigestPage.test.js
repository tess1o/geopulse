import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useDigestStore } from '@/stores/digest'
import TimeDigestPage from './TimeDigestPage.vue'

const { route } = vi.hoisted(() => ({ route: { query: {} } }))
vi.mock('vue-router', () => ({ useRoute: () => route, useRouter: () => ({ push: vi.fn() }) }))
vi.mock('@/router', () => ({ default: { push: vi.fn() } }))
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: vi.fn() }) }))
vi.mock('@/utils/apiService', () => ({ default: { get: vi.fn() } }))
vi.mock('@/composables/useErrorHandler', () => ({ useErrorHandler: () => ({ handleError: vi.fn() }) }))
vi.mock('@/composables/useTimezone', async () => {
  const { default: dayjs } = await import('dayjs')
  return { useTimezone: () => ({ now: () => dayjs('2026-03-01'), create: dayjs }) }
})

const mountPage = async ({ viewMode, digest }) => {
  route.query = { viewMode, year: '2026', month: '3' }
  const store = useDigestStore()
  store.currentDigest = digest
  vi.spyOn(store, 'fetchMonthlyDigest').mockResolvedValue(digest)
  vi.spyOn(store, 'fetchYearlyDigest').mockResolvedValue(digest)
  const wrapper = shallowMount(TimeDigestPage, {
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        PageContainer: { template: '<div><slot name="actions" /><slot /></div>' },
        Button: { props: ['label', 'icon'], emits: ['click'], template: '<button :data-icon="icon" @click="$emit(\'click\')">{{ label }}</button>' }
      }
    }
  })
  await flushPromises()
  return wrapper
}

describe('Rewind playback', () => {
  beforeEach(() => setActivePinia(createPinia()))

  it.each([
    ['monthly', 3],
    ['yearly', null]
  ])('offers the %s film next to the export and opens it for that period', async (viewMode, month) => {
    const wrapper = await mountPage({ viewMode, digest: { metrics: { tripCount: 2 }, topPlaces: [] } })
    const dialog = () => wrapper.findComponent({ name: 'CinematicRewindDialog' })

    expect(wrapper.find('[data-icon="pi pi-file-pdf"]').exists()).toBe(true)
    expect(wrapper.findComponent({ name: 'DigestMetrics' }).exists()).toBe(true)
    expect(dialog().props('visible')).toBe(false)

    await wrapper.find('[data-icon="pi pi-play-circle"]').trigger('click')

    expect(dialog().props()).toMatchObject({ visible: true, year: 2026, month })
    wrapper.unmount()
  })

  it('offers no film for a period without trips or places to show', async () => {
    const wrapper = await mountPage({ viewMode: 'monthly', digest: { metrics: { tripCount: 0 }, topPlaces: [] } })

    expect(wrapper.find('[data-icon="pi pi-play-circle"]').exists()).toBe(false)
    expect(wrapper.find('[data-icon="pi pi-file-pdf"]').exists()).toBe(true)
    wrapper.unmount()
  })
})
