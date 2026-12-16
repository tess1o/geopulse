import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { ref } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useExportImportStore } from '@/stores/exportImport'
import DataImportTab from './DataImportTab.vue'

vi.mock('vue-router', () => ({ useRouter: () => ({ push: vi.fn() }) }))
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: vi.fn() }) }))
vi.mock('@/composables/useTimelineJobProgress', () => ({
  useTimelineJobProgress: () => ({ jobProgress: ref(null), startPolling: vi.fn(), stopPolling: vi.fn() })
}))
vi.mock('@/utils/apiService', () => ({ default: { get: vi.fn(async () => ({ jobs: [] })) } }))

describe('coverage note after an import', () => {
  let wrapper

  const openTab = async (job) => {
    const store = useExportImportStore()
    store.fetchImportJobs = vi.fn(async () => {})
    wrapper = shallowMount(DataImportTab, {
      global: {
        stubs: {
          Card: { template: '<div><slot name="title" /><slot name="content" /></div>' },
          'router-link': { template: '<a><slot /></a>' }
        },
        directives: { tooltip: () => {} }
      }
    })
    await flushPromises()
    store.currentImportJob = job
    await flushPromises()
  }

  const note = () => wrapper.find('.coverage-update-note')

  beforeEach(() => {
    setActivePinia(createPinia())
  })

  afterEach(() => {
    wrapper?.unmount()
  })

  it('says coverage is updating after a completed import and links to the Coverage page', async () => {
    await openTab({ importJobId: 'a', status: 'completed', coverageUpdate: 'updating' })

    expect(note().text()).toContain('Coverage is updating in the background.')
    expect(note().text()).toContain('Open Coverage')
  })

  it('says coverage catches up later when it is off', async () => {
    await openTab({ importJobId: 'a', status: 'completed', coverageUpdate: 'off' })

    expect(note().text()).toContain('Coverage is off; it catches up with this import when you turn it on.')
  })

  it('says the points a failed import saved are still added to coverage', async () => {
    await openTab({ importJobId: 'a', status: 'failed', coverageUpdate: 'updating', error: 'timeline failed' })

    expect(note().text()).toContain('The GPS points this import saved are being added to coverage in the background.')
    expect(wrapper.find('.job-error-box').exists()).toBe(true)
  })

  it('says nothing about coverage while the import runs or when it changed no GPS points', async () => {
    await openTab({ importJobId: 'a', status: 'processing', coverageUpdate: null })
    expect(note().exists()).toBe(false)
    wrapper.unmount()

    await openTab({ importJobId: 'b', status: 'completed', coverageUpdate: null })
    expect(note().exists()).toBe(false)
  })
})
