import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useDateRangeStore } from '@/stores/dateRange'
import { useStatisticsStore } from '@/stores/statistics'
import { useTimezone } from '@/composables/useTimezone'
import DashboardPage from './DashboardPage.vue'

vi.mock('@/utils/apiService', () => ({ default: {} }))
vi.mock('@/components/dashboard/cards/TopPlacesContent.vue', () => ({ default: { template: '<div />' } }))
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: vi.fn() }) }))

describe('Dashboard statistics fetching', () => {
  let wrapper
  let dates
  let statistics

  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-10T12:00:00Z'))
    useTimezone().setTimezone('America/New_York')
    const pinia = createPinia()
    setActivePinia(pinia)
    dates = useDateRangeStore()
    dates.setDateRange(['2026-12-01T00:00:00Z', '2026-12-02T23:59:59Z'])
    statistics = useStatisticsStore()
    for (const action of ['fetchSelectedRangeStatistics', 'fetchWeeklyStatistics', 'fetchMonthlyStatistics']) {
      vi.spyOn(statistics, action).mockResolvedValue()
    }
    wrapper = shallowMount(DashboardPage, { global: { plugins: [pinia] } })
  })

  afterEach(() => {
    wrapper.unmount()
    vi.useRealTimers()
    useTimezone().setTimezone('UTC')
  })

  it('fetches fixed periods once and only refreshes selected statistics when the range changes', async () => {
    await flushPromises()
    dates.setDateRange(['2026-12-03T00:00:00Z', '2026-12-04T23:59:59Z'])
    await flushPromises()

    expect(statistics.fetchSelectedRangeStatistics).toHaveBeenCalledTimes(2)
    expect(statistics.fetchWeeklyStatistics).toHaveBeenCalledTimes(1)
    expect(statistics.fetchMonthlyStatistics).toHaveBeenCalledTimes(1)
  })

  it('refreshes fixed periods when the user timezone reaches a new day', async () => {
    await flushPromises()
    await vi.advanceTimersByTimeAsync(12 * 60 * 60 * 1000)
    expect(statistics.fetchWeeklyStatistics).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(5 * 60 * 60 * 1000)
    expect(statistics.fetchWeeklyStatistics).toHaveBeenCalledTimes(2)
    expect(statistics.fetchMonthlyStatistics).toHaveBeenCalledTimes(2)
  })

  it('stops fetching after leaving the page', async () => {
    await flushPromises()
    wrapper.unmount()
    dates.setDateRange(['2026-12-05T00:00:00Z', '2026-12-06T23:59:59Z'])
    await vi.advanceTimersByTimeAsync(24 * 60 * 60 * 1000)
    await flushPromises()
    expect(statistics.fetchSelectedRangeStatistics).toHaveBeenCalledTimes(1)
    expect(statistics.fetchWeeklyStatistics).toHaveBeenCalledTimes(1)
  })
})
