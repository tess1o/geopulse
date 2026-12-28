import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import apiService from '@/utils/apiService'
import { useFavoritesStore } from '@/stores/favorites'
import { useGeocodingStore } from '@/stores/geocoding'
import BulkEditDialog from './BulkEditDialog.vue'

const toastAdd = vi.fn()
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: toastAdd }) }))
vi.mock('@/utils/apiService', () => ({ default: { get: vi.fn(), patch: vi.fn() } }))

// What apiService rethrows: an axios error carrying the backend problem document.
const problemError = (status, detail) => Object.assign(new Error(`Request failed with status code ${status}`), {
  status,
  response: { status, data: { type: 'about:blank', status, title: 'Bad Request', detail, code: 'VALIDATION_FAILED' } }
})

const stores = {
  favorites: { useStore: useFavoritesStore, bulkUpdateMethod: 'bulkUpdateFavorites' },
  geocoding: { useStore: useGeocodingStore, bulkUpdateMethod: 'bulkUpdateGeocoding' }
}

describe.each(Object.entries(stores))('BulkEditDialog with the %s store', (_name, { useStore, bulkUpdateMethod }) => {
  beforeEach(() => {
    setActivePinia(createPinia())
    toastAdd.mockClear()
    apiService.get.mockResolvedValue({ cities: [], countries: [] })
    apiService.patch.mockRejectedValue(problemError(400, 'City name is too long'))
  })

  it('shows the server detail when the bulk update fails', async () => {
    const wrapper = shallowMount(BulkEditDialog, {
      props: {
        visible: true,
        selectedItems: [{ id: 1 }],
        itemTypeName: 'Places',
        store: useStore(),
        bulkUpdateMethod,
        distinctValuesMethod: 'fetchDistinctValues'
      }
    })
    await flushPromises()
    wrapper.vm.updateCity = true
    wrapper.vm.cityValue = 'Lisbon'

    await wrapper.vm.proceedWithUpdate()

    expect(apiService.patch).toHaveBeenCalled()
    expect(toastAdd).toHaveBeenCalledWith(expect.objectContaining({ severity: 'error', detail: 'City name is too long' }))
  })
})
