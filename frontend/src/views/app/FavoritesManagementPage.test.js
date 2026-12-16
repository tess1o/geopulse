import { shallowMount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import FavoritesManagementPage from './FavoritesManagementPage.vue'
import { useFavoritesStore } from '@/stores/favorites'
import { useGeocodingStore } from '@/stores/geocoding'

vi.mock('vue-router', async importOriginal => ({ ...await importOriginal(), useRouter: () => ({ push: vi.fn() }), onBeforeRouteLeave: vi.fn() }))
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: vi.fn() }) }))
const point = { id: 1, historyId: 'h', historyRevision: 1, name: 'Home', type: 'POINT', latitude: 50, longitude: 30,
  validFrom: null, validUntil: '2026-12-01T11:01:00Z', status: 'ACTIVE' }
let wrapper, store, pinia
beforeEach(() => {
  vi.useFakeTimers()
  vi.setSystemTime(new Date('2026-12-01T11:00:00Z'))
  pinia = createPinia(); setActivePinia(pinia)
  store = useFavoritesStore()
  store.setFavoritePlaces({ points: [point] })
  vi.spyOn(store, 'fetchFavoritePlaces').mockResolvedValue()
  vi.spyOn(useGeocodingStore(), 'fetchEnabledProviders').mockResolvedValue([])
})
afterEach(() => { wrapper?.unmount(); vi.useRealTimers() })
const open = async () => {
  wrapper = shallowMount(FavoritesManagementPage, { global: { plugins: [pinia], renderStubDefaultSlot: true,
    stubs: { DataTable: { name: 'DataTable', props: ['value'], template: '<div/>' } },
    directives: { tooltip: () => {} } } })
  await flushPromises()
}

it('uses current dates consistently for filtering, representatives and map tags after a boundary', async () => {
  await open()
  expect(wrapper.findComponent({ name: 'DataTable' }).props('value')[0].status).toBe('ACTIVE')
  vi.setSystemTime(new Date('2026-12-01T11:02:00Z'))
  wrapper.vm.statusFilter = 'past'
  await wrapper.vm.$nextTick()
  expect(wrapper.findComponent({ name: 'DataTable' }).props('value')).toMatchObject([{ id: 1, status: 'PAST', _versions: [{ status: 'PAST' }] }])
  expect(wrapper.vm.mapFavorites).toMatchObject([{ id: 1, status: 'PAST' }])
  wrapper.vm.statusFilter = 'active'
  await wrapper.vm.$nextTick()
  expect(wrapper.findComponent({ name: 'DataTable' }).props('value')).toEqual([])
})

it('closes the management editor before opening periods and edits the selected place', async () => {
  await open()
  wrapper.vm.editFavorite(point)
  await wrapper.vm.$nextTick()
  expect(wrapper.vm.showEditDialog).toBe(true)
  wrapper.vm.openHistory(point)
  await wrapper.vm.$nextTick()
  expect(wrapper.vm.showEditDialog).toBe(false)
  expect(wrapper.vm.selectedFavorite).toBeNull()
  wrapper.vm.editVersionFromHistory({ ...point, id: 2, latitude: 51, longitude: 31 })
  await wrapper.vm.$nextTick()
  expect(wrapper.vm.selectedFavorite).toMatchObject({ id: 2, latitude: 51, longitude: 31 })
})

