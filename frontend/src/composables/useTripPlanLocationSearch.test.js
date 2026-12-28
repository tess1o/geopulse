import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import apiService from '@/utils/apiService'
import { useTripPlanLocationSearch } from './useTripPlanLocationSearch'

vi.mock('@/utils/apiService', () => ({ default: { get: vi.fn() } }))

// What apiService rethrows: an axios error carrying the backend problem document.
const problemError = (status, detail) => Object.assign(new Error(`Request failed with status code ${status}`), {
  status,
  response: { status, data: { type: 'about:blank', status, title: 'Bad Request', detail, code: 'VALIDATION_FAILED' } }
})

describe('useTripPlanLocationSearch failure', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })

  it('shows the server detail', async () => {
    apiService.get.mockRejectedValue(problemError(400, 'Search text is too long'))
    const { search, error } = useTripPlanLocationSearch()

    await search('Lisbon')

    expect(error.value).toBe('Search text is too long')
  })
})
