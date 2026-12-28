import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { markRaw, nextTick, watch } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { PrimeVueConfirmSymbol } from 'primevue/useconfirm'
import apiService from '@/utils/apiService'
import { useCoverageStore } from '@/stores/coverage'
import CoverageExplorerPage from './CoverageExplorerPage.vue'

const mocks = vi.hoisted(() => ({ map: null, toastAdd: null, confirmRequire: null }))
vi.mock('@/components/maps', () => ({
  MapContainer: {
    name: 'MapContainer',
    props: ['center', 'zoom'],
    setup: () => ({ map: mocks.map }),
    template: '<div><slot name="overlays" :map="map" :isReady="true" /></div>'
  },
  CoverageLayer: {
    name: 'CoverageLayer',
    props: ['map', 'loadTile', 'detail', 'refreshKey', 'visible'],
    emits: ['state'],
    template: '<div />'
  }
}))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ demoReadOnly: false }) }))
vi.mock('@/stores/location', () => ({ useLocationStore: () => ({ getLastKnownPosition: async () => null }) }))
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: (...args) => mocks.toastAdd(...args) }) }))
vi.mock('@/utils/apiService', () => ({ default: { get: vi.fn(), put: vi.fn() } }))
vi.mock('@/components/ui/layout/AppLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))

const createMap = (zoom = 15, engine = 'RASTER') => {
  const handlers = {}
  return markRaw({
    __gpEngineMode: engine,
    zoom,
    west: 1,
    getZoom() { return this.zoom },
    getBounds() {
      return { getWest: () => this.west, getEast: () => 3, getSouth: () => 2, getNorth: () => 4 }
    },
    on: vi.fn((event, handler) => { handlers[event] = handler }),
    off: vi.fn(),
    move() { handlers.moveend() }
  })
}

describe('coverage map', () => {
  let wrapper
  let currentStatus
  const summaryRequests = () => apiService.get.mock.calls.filter(([url]) => url === '/coverage/summary')
  const statusRequests = () => apiService.get.mock.calls.filter(([url]) => url === '/coverage/status')
  const coverageLayer = () => wrapper.findComponent({ name: 'CoverageLayer' })
  const detailDropdown = () => wrapper.findComponent({ name: 'Dropdown' })

  const openPage = async (zoom = 15, engine = 'RASTER') => {
    mocks.map = createMap(zoom, engine)
    wrapper = shallowMount(CoverageExplorerPage, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          PageContainer: { template: '<div><slot /></div>' },
          MapContainer: false
        },
        directives: { tooltip: () => {} },
        provide: { [PrimeVueConfirmSymbol]: { require: mocks.confirmRequire, close: () => {} } }
      }
    })
    await flushPromises()
    wrapper.findComponent({ name: 'MapContainer' }).vm.$emit('map-ready', mocks.map)
    await flushPromises()
  }

  const emitTilesState = async (state) => {
    coverageLayer().vm.$emit('state', { loading: false, error: false, empty: false, ...state })
    await nextTick()
  }

  beforeEach(() => {
    vi.useFakeTimers()
    vi.resetAllMocks()
    mocks.toastAdd = vi.fn()
    mocks.confirmRequire = vi.fn()
    setActivePinia(createPinia())
    currentStatus = { userEnabled: true, processing: false, hasCells: true, lastProcessed: '2026-11-01T00:00:00Z' }
    apiService.get.mockImplementation(async (url) => {
      if (url === '/coverage/status') return { ...currentStatus }
      if (url === '/coverage/summary') return { areaSquareKm: 1 }
      throw new Error(`Unexpected API request: ${url}`)
    })
  })

  afterEach(() => {
    wrapper?.unmount()
    vi.useRealTimers()
  })

  it('draws coverage tiles from the store at the chosen detail', async () => {
    await openPage()

    expect(coverageLayer().props()).toMatchObject({ map: mocks.map, detail: 'auto', visible: true })
    apiService.get.mockResolvedValueOnce({ gridMeters: 20, cells: [[1, 2, 3]] })
    expect(await coverageLayer().props('loadTile')(15, 1, 2, 20)).toEqual([[1, 2, 3]])
    expect(apiService.get).toHaveBeenLastCalledWith('/coverage/tiles/15/1/2', { grid: 20 })

    expect(detailDropdown().vm.$attrs.options.map(option => option.value)).toEqual(['less', 'auto', 'more'])
    detailDropdown().vm.$emit('update:modelValue', 'more')
    await nextTick()
    expect(coverageLayer().props('detail')).toBe('more')
  })

  it.each([
    ['RASTER', 15, 'auto', '20 m cells'],
    ['VECTOR', 14, 'auto', '20 m cells'],
    ['RASTER', 15, 'less', '50 m cells'],
    ['RASTER', 9, 'auto', '1 km cells'],
    ['RASTER', 9, 'more', '250 m cells']
  ])('names the cell size shown on the %s map at zoom %s with %s detail', async (engine, zoom, detail, text) => {
    await openPage(zoom, engine)
    detailDropdown().vm.$emit('update:modelValue', detail)
    await nextTick()
    expect(wrapper.find('.map-meta').text()).toBe(text)
  })

  it('explains a view without coverage and a tile that failed to load', async () => {
    await openPage()
    await emitTilesState({ empty: true })
    expect(wrapper.text()).toContain('No coverage in current view')

    await emitTilesState({ error: true })
    expect(wrapper.text()).not.toContain('No coverage in current view')
    expect(wrapper.find('.map-meta').text()).toBe('Failed to refresh current view')
  })

  it('covers the map while its first tiles load, then only says it is updating', async () => {
    await openPage()
    await emitTilesState({ loading: true })
    await vi.advanceTimersByTimeAsync(300)
    expect(wrapper.text()).toContain('Loading coverage')

    await emitTilesState({ loading: false })
    expect(wrapper.text()).not.toContain('Loading coverage')
    await emitTilesState({ loading: true })
    await vi.advanceTimersByTimeAsync(300)
    expect(wrapper.text()).not.toContain('Loading coverage')
    expect(wrapper.find('.map-meta').text()).toBe('Updating...')
  })

  it('hides the coverage layer while coverage is off', async () => {
    currentStatus.userEnabled = false
    await openPage()
    expect(coverageLayer().props('visible')).toBe(false)
  })

  it('polls every minute while idle and every five seconds during processing', async () => {
    await openPage()
    expect(statusRequests()).toHaveLength(1)
    await vi.advanceTimersByTimeAsync(59000)
    expect(statusRequests()).toHaveLength(1)
    await vi.advanceTimersByTimeAsync(1000)
    expect(statusRequests()).toHaveLength(2)

    currentStatus.processing = true
    useCoverageStore().status = { ...currentStatus }
    await nextTick()
    await vi.advanceTimersByTimeAsync(4999)
    expect(statusRequests()).toHaveLength(2)
    await vi.advanceTimersByTimeAsync(1)
    expect(statusRequests()).toHaveLength(3)

    currentStatus.processing = false
    useCoverageStore().status = { ...currentStatus }
    await nextTick()
    await vi.advanceTimersByTimeAsync(59999)
    expect(statusRequests()).toHaveLength(3)
    await vi.advanceTimersByTimeAsync(1)
    expect(statusRequests()).toHaveLength(4)
  })

  it('refreshes the map and area when the revision changes or processing ends', async () => {
    currentStatus.revision = 1
    await openPage()
    expect(summaryRequests()).toHaveLength(1)
    expect(coverageLayer().props('refreshKey')).toBe(0)
    await vi.advanceTimersByTimeAsync(60000)
    expect(summaryRequests()).toHaveLength(1)

    currentStatus.revision = 2
    await vi.advanceTimersByTimeAsync(60000)
    expect(summaryRequests()).toHaveLength(2)
    expect(coverageLayer().props('refreshKey')).toBe(1)
    currentStatus.processing = true
    currentStatus.revision = 3
    await vi.advanceTimersByTimeAsync(60000)
    expect(coverageLayer().props('refreshKey')).toBe(1)
    // A rebuild of past months may leave the cursor and the revision as they were.
    currentStatus.processing = false
    await vi.advanceTimersByTimeAsync(5000)
    expect(summaryRequests()).toHaveLength(4)
    expect(coverageLayer().props('refreshKey')).toBe(2)
    await vi.advanceTimersByTimeAsync(60000)
    expect(summaryRequests()).toHaveLength(4)
  })

  it('shows the area as rebuilding without asking for it, and loads it when the rebuild ends', async () => {
    currentStatus.rebuilding = true
    await openPage()
    expect(summaryRequests()).toHaveLength(0)
    expect(wrapper.text()).toContain('Rebuilding')
    expect(coverageLayer().props('visible')).toBe(true)

    currentStatus.rebuilding = false
    await vi.advanceTimersByTimeAsync(60000)
    expect(summaryRequests()).toHaveLength(1)
    expect(wrapper.text()).toContain('1 km')
  })

  it('loads the summary when returning to the page with an already-enabled store', async () => {
    useCoverageStore().status = { ...currentStatus }
    await openPage()
    expect(summaryRequests()).toHaveLength(1)
    expect(wrapper.text()).toContain('1 km')
  })
})

describe('stopping a coverage calculation', () => {
  let wrapper
  let currentStatus
  const statusRequests = () => apiService.get.mock.calls.filter(([url]) => url === '/coverage/status')
  const coverageSwitch = () => wrapper.findComponent({ name: 'InputSwitch' })
  const stopButton = () => wrapper.findAllComponents({ name: 'Button' })
    .find(button => button.classes().includes('coverage-stop-button'))
  const lastConfirmation = () => mocks.confirmRequire.mock.calls.at(-1)[0]
  const resumeButton = () => wrapper.findAllComponents({ name: 'Button' })
    .find(button => button.classes().includes('coverage-resume-button'))

  const openPage = async () => {
    mocks.map = createMap()
    wrapper = shallowMount(CoverageExplorerPage, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          PageContainer: { template: '<div><slot /></div>' },
          MapContainer: false,
          InputSwitch: { name: 'InputSwitch', props: ['modelValue', 'disabled'], template: '<div />' },
          Message: { name: 'Message', props: ['severity'], template: '<div :data-severity="severity"><slot /></div>' }
        },
        directives: { tooltip: () => {} },
        provide: { [PrimeVueConfirmSymbol]: { require: mocks.confirmRequire, close: () => {} } }
      }
    })
    await flushPromises()
  }

  const turnSwitch = async (value) => {
    coverageSwitch().vm.$emit('update:modelValue', value)
    coverageSwitch().vm.$emit('change')
    await flushPromises()
  }

  beforeEach(() => {
    vi.useFakeTimers()
    vi.resetAllMocks()
    mocks.toastAdd = vi.fn()
    mocks.confirmRequire = vi.fn()
    setActivePinia(createPinia())
    currentStatus = { userEnabled: true, processing: true, hasCells: true, lastProcessed: '2026-11-01T00:00:00Z' }
    apiService.get.mockImplementation(async (url) => {
      if (url === '/coverage/status') return { ...currentStatus }
      if (url === '/coverage/summary') return { areaSquareKm: 1 }
      throw new Error(`Unexpected API request: ${url}`)
    })
    apiService.put.mockImplementation(async (url, body) => {
      currentStatus = { ...currentStatus, userEnabled: body.enabled }
      return { ...currentStatus }
    })
  })

  afterEach(() => {
    wrapper?.unmount()
    vi.useRealTimers()
  })

  it('explains while calculating that turning coverage off stops it', async () => {
    await openPage()

    expect(wrapper.text()).toContain('Calculating coverage')
    expect(wrapper.text()).toContain('To stop it, turn coverage off.')
    expect(wrapper.text()).toContain('Enabled · calculating')
    expect(coverageSwitch().props('disabled')).toBe(false)
    expect(stopButton().attributes('label')).toBe('Stop calculation')
    expect(stopButton().attributes('disabled')).toBe('false')
  })

  it('asks before the switch stops a calculation and stays on when the user keeps calculating', async () => {
    await openPage()

    await turnSwitch(false)

    expect(mocks.confirmRequire).toHaveBeenCalledTimes(1)
    expect(lastConfirmation().header).toBe('Stop coverage calculation?')
    expect(lastConfirmation().message).toContain('Turning coverage off stops the calculation.')
    expect(lastConfirmation().acceptProps.label).toBe('Turn off and stop')
    expect(lastConfirmation().rejectProps.label).toBe('Keep calculating')
    expect(coverageSwitch().props('modelValue')).toBe(true)
    expect(apiService.put).not.toHaveBeenCalled()
  })

  it('shows the stopping state until the run ends, then says it stopped and that the work is kept', async () => {
    await openPage()
    stopButton().vm.$emit('click')
    expect(mocks.confirmRequire).toHaveBeenCalledTimes(1)

    await lastConfirmation().accept()
    await flushPromises()

    expect(apiService.put).toHaveBeenCalledWith('/coverage/settings', { enabled: false })
    expect(wrapper.text()).toContain('Stopping coverage calculation')
    expect(wrapper.text()).toContain('Stopping…')
    expect(wrapper.text()).not.toContain('Coverage is off')
    expect(coverageSwitch().props('disabled')).toBe(true)
    expect(mocks.toastAdd).not.toHaveBeenCalled()

    const requestsWhileStopping = statusRequests().length
    currentStatus = { ...currentStatus, processing: false }
    await vi.advanceTimersByTimeAsync(5000)
    await flushPromises()

    expect(statusRequests()).toHaveLength(requestsWhileStopping + 1)
    expect(mocks.toastAdd).toHaveBeenCalledWith(expect.objectContaining({
      severity: 'info',
      summary: 'Coverage calculation stopped'
    }))
    expect(wrapper.text()).toContain('Coverage is off')
    expect(wrapper.text()).toContain('The coverage calculated so far is kept.')
    expect(coverageSwitch().props('disabled')).toBe(false)

    await vi.advanceTimersByTimeAsync(120000)
    expect(statusRequests()).toHaveLength(requestsWhileStopping + 1)
  })

  it('keeps polling when the page opens while a calculation is stopping', async () => {
    currentStatus = { ...currentStatus, userEnabled: false }
    await openPage()

    expect(wrapper.text()).toContain('Stopping coverage calculation')
    await vi.advanceTimersByTimeAsync(5000)
    expect(statusRequests()).toHaveLength(2)
  })

  it('shows the month being built, the months left and the running time', async () => {
    vi.setSystemTime(new Date('2026-12-02T12:05:00Z'))
    currentStatus = {
      ...currentStatus,
      rebuilding: true,
      processingStartedAt: '2026-12-02T00:00:00Z',
      progress: { phase: 'REBUILDING', monthsRemaining: 122, month: '2016-03-01' }
    }
    await openPage()

    expect(wrapper.text()).toContain('Building March 2016 · 122 months remaining')
    expect(wrapper.text()).toContain('Running for 12 h 5 min')
    expect(wrapper.text()).toContain('Coverage is rebuilt month by month')
    expect(stopButton().exists()).toBe(true)
  })

  it('names the planning, map and append phases', async () => {
    currentStatus = { ...currentStatus, progress: { phase: 'PLANNING', monthsRemaining: 0, month: null } }
    await openPage()
    expect(wrapper.text()).toContain('Preparing coverage')
    expect(wrapper.text()).toContain('Finding the months of your GPS history to build.')
    wrapper.unmount()

    currentStatus = { ...currentStatus, progress: { phase: 'UPDATING_MAP', monthsRemaining: 0, month: null } }
    await openPage()
    expect(wrapper.text()).toContain('Updating the map')
    wrapper.unmount()

    currentStatus = { ...currentStatus, progress: { phase: 'APPENDING', monthsRemaining: 0, month: null } }
    await openPage()
    expect(wrapper.text()).toContain('Adding new points')
    expect(wrapper.text()).not.toContain('remaining')
  })

  it('says how many months a stopped calculation has left', async () => {
    currentStatus = {
      ...currentStatus,
      userEnabled: false,
      processing: false,
      progress: { phase: 'REBUILDING', monthsRemaining: 1, month: null }
    }
    await openPage()

    expect(wrapper.text()).toContain('Stopped with 1 month left to build. Enable coverage to continue from there.')
    expect(wrapper.find('.coverage-cost-hint').exists()).toBe(false)
  })

  it('says an unfinished calculation continues by itself while coverage is on', async () => {
    currentStatus = {
      ...currentStatus,
      processing: false,
      progress: { phase: 'REBUILDING', monthsRemaining: 3, month: null }
    }
    await openPage()

    expect(wrapper.text()).toContain('Paused with 3 months left')
    expect(wrapper.text()).toContain('It continues at the next scheduled coverage update')
    expect(resumeButton().attributes('label')).toBe('Continue now')
  })

  it('continues paused work when asked and follows the run it starts', async () => {
    currentStatus = { ...currentStatus, processing: false, progress: { phase: 'REBUILDING', monthsRemaining: 3, month: null } }
    apiService.put.mockImplementation(async () => {
      currentStatus = { ...currentStatus, processing: true }
      return { ...currentStatus }
    })
    await openPage()

    resumeButton().vm.$emit('click')
    await flushPromises()

    expect(apiService.put).toHaveBeenCalledWith('/coverage/settings', { enabled: true })
    expect(wrapper.find('.coverage-resume-message').exists()).toBe(false)
    const requests = statusRequests().length
    await vi.advanceTimersByTimeAsync(5000)
    expect(statusRequests()).toHaveLength(requests + 1)
  })

  it('shows where a failed run stopped, when, and offers to retry it', async () => {
    currentStatus = {
      ...currentStatus,
      processing: false,
      rebuilding: true,
      progress: { phase: 'REBUILDING', monthsRemaining: 2, month: null },
      lastFailure: { failedAt: '2026-12-02T10:31:00Z', phase: 'REBUILDING', month: '2016-03-01' }
    }
    apiService.put.mockImplementation(async () => {
      currentStatus = { ...currentStatus, processing: true, progress: { phase: 'WAITING', monthsRemaining: 2, month: null } }
      return { ...currentStatus }
    })
    await openPage()

    const message = wrapper.find('.coverage-resume-message')
    expect(message.attributes('data-severity')).toBe('error')
    expect(message.text()).toContain('Coverage update failed while building March 2016')
    expect(message.text()).toContain('Coverage calculated before that is kept.')
    expect(message.text()).toContain('check the GeoPulse server logs')
    expect(message.text()).toContain('2 months are left to build.')
    expect(wrapper.text()).toContain('Last update failed')
    expect(wrapper.text()).not.toContain('Paused')
    expect(resumeButton().attributes('label')).toBe('Retry now')

    resumeButton().vm.$emit('click')
    await flushPromises()

    expect(apiService.put).toHaveBeenCalledWith('/coverage/settings', { enabled: true })
    expect(wrapper.find('.coverage-resume-message').exists()).toBe(false)
    expect(wrapper.text()).toContain('Waiting to start')
  })

  it('names the phase of a failed run that was not building a month', async () => {
    currentStatus = {
      ...currentStatus,
      processing: false,
      lastFailure: { failedAt: '2026-12-02T10:31:00Z', phase: 'APPENDING', month: null }
    }
    await openPage()
    expect(wrapper.text()).toContain('Coverage update failed while adding new points')
    wrapper.unmount()

    currentStatus = { ...currentStatus, lastFailure: { failedAt: '2026-12-02T10:31:00Z', phase: 'UPDATING_MAP', month: null } }
    await openPage()
    expect(wrapper.text()).toContain('Coverage update failed while updating the map')
    wrapper.unmount()

    currentStatus = { ...currentStatus, lastFailure: { failedAt: '2026-12-02T10:31:00Z', phase: 'PLANNING', month: null } }
    await openPage()
    expect(wrapper.text()).toContain('Coverage update failed')
  })

  it('hides a past failure while a new run is in progress', async () => {
    currentStatus = {
      ...currentStatus,
      processing: true,
      progress: { phase: 'REBUILDING', monthsRemaining: 2, month: '2016-03-01' },
      lastFailure: { failedAt: '2026-12-02T10:31:00Z', phase: 'REBUILDING', month: '2016-03-01' }
    }
    await openPage()

    expect(wrapper.find('.coverage-resume-message').exists()).toBe(false)
    expect(wrapper.text()).toContain('Building March 2016')
  })

  it('says a run waiting for other accounts has not started yet', async () => {
    vi.setSystemTime(new Date('2026-12-02T12:05:00Z'))
    currentStatus = {
      ...currentStatus,
      processing: true,
      processingStartedAt: '2026-12-02T12:02:00Z',
      progress: { phase: 'WAITING', monthsRemaining: 0, month: null }
    }
    await openPage()

    expect(wrapper.text()).toContain('Waiting to start')
    expect(wrapper.text()).toContain('Coverage of other accounts is being calculated.')
    expect(wrapper.text()).toContain('Waiting for 3 min')
    expect(wrapper.text()).not.toContain('Running for')
  })

  it('keeps trying when the status cannot be loaded and offers to retry', async () => {
    let failing = true
    apiService.get.mockImplementation(async (url) => {
      if (url === '/coverage/status') {
        if (failing) throw new Error('backend restarting')
        return { ...currentStatus }
      }
      if (url === '/coverage/summary') return { areaSquareKm: 1 }
      throw new Error(`Unexpected API request: ${url}`)
    })
    await openPage()

    expect(wrapper.find('.coverage-status-error').text()).toContain('Could not load the coverage status')
    expect(wrapper.text()).not.toContain('Coverage is off')

    failing = false
    await vi.advanceTimersByTimeAsync(10000)
    await flushPromises()

    expect(wrapper.find('.coverage-status-error').exists()).toBe(false)
    expect(coverageSwitch().props('disabled')).toBe(false)
  })

  it('retries loading the status at once from the error overlay', async () => {
    let failing = true
    apiService.get.mockImplementation(async (url) => {
      if (url === '/coverage/status') {
        if (failing) throw new Error('backend restarting')
        return { ...currentStatus }
      }
      if (url === '/coverage/summary') return { areaSquareKm: 1 }
      throw new Error(`Unexpected API request: ${url}`)
    })
    await openPage()

    failing = false
    wrapper.find('.coverage-status-error').findComponent({ name: 'Button' }).vm.$emit('click')
    await flushPromises()

    expect(wrapper.find('.coverage-status-error').exists()).toBe(false)
  })

  it('says when the status could not be refreshed while stopping, and recovers', async () => {
    currentStatus = { ...currentStatus, userEnabled: false, processing: true }
    await openPage()
    let failing = true
    apiService.get.mockImplementation(async (url) => {
      if (url === '/coverage/status') {
        if (failing) throw new Error('network down')
        return { ...currentStatus }
      }
      throw new Error(`Unexpected API request: ${url}`)
    })

    await vi.advanceTimersByTimeAsync(5000)
    await flushPromises()
    expect(wrapper.text()).toContain('Could not refresh the status; retrying…')

    failing = false
    currentStatus = { ...currentStatus, processing: false }
    await vi.advanceTimersByTimeAsync(5000)
    await flushPromises()
    expect(wrapper.text()).not.toContain('Could not refresh the status')
    expect(wrapper.text()).toContain('Coverage is off')
  })

  it('warns about time and disk space before coverage is first enabled', async () => {
    currentStatus = { userEnabled: false, processing: false, hasCells: false, lastProcessed: null }
    await openPage()

    expect(wrapper.find('.coverage-cost-hint').text()).toContain('uses some extra database space')
  })

  it('does not repeat the disk space warning once coverage has been calculated', async () => {
    currentStatus = { userEnabled: false, processing: false, hasCells: true, lastProcessed: '2026-11-01T00:00:00Z' }
    await openPage()

    expect(wrapper.find('.coverage-cost-hint').exists()).toBe(false)
    expect(wrapper.text()).toContain('The coverage calculated so far is kept.')
  })

  it('turns coverage off without asking when nothing is calculating', async () => {
    currentStatus = { ...currentStatus, processing: false }
    await openPage()

    await turnSwitch(false)

    expect(mocks.confirmRequire).not.toHaveBeenCalled()
    expect(apiService.put).toHaveBeenCalledWith('/coverage/settings', { enabled: false })
    expect(mocks.toastAdd).not.toHaveBeenCalled()
  })
})
