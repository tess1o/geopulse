import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import PrimeVue from 'primevue/config'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { useLocationAnalyticsStore } from '@/stores/locationAnalytics'
import CityDetailsPage from './CityDetailsPage.vue'
import CountryDetailsPage from './CountryDetailsPage.vue'

const route = vi.hoisted(() => ({ params: {}, query: {} }))
vi.mock('vue-router', () => ({ useRoute: () => route, useRouter: () => ({ push: vi.fn() }) }))
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: vi.fn() }) }))
vi.mock('@/components/ui/layout/AppLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))
// The map components import the Panoramax viewer, which only resolves through the Vite build alias.
vi.mock('@/components/maps/dialogs/PanoramaxViewerDialog.vue', () => ({ default: { template: '<div />' } }))
vi.mock('@/composables/useImmichPhotoMapBridge', () => ({
  useImmichPhotoMapBridge: () => ({ photosForMap: ref([]), markerGroupsForMap: ref([]), resetPhotosForMap: vi.fn() })
}))

const stubs = {
  RouterLink: RouterLinkStub,
  PlaceMap: true,
  PlaceVisitsTable: true,
  PlaceStatsCard: true,
  ImmichLatestPhotosSection: true
}
const statistics = { totalVisits: 2259 }

function findDaysTarget(wrapper) {
  return wrapper.findAllComponents(RouterLinkStub).find(link => link.text().includes('Find days here')).props('to')
}

describe('Find days here links', () => {
  let store

  beforeEach(() => {
    setActivePinia(createPinia())
    store = useLocationAnalyticsStore()
    vi.spyOn(store, 'fetchCityVisits').mockResolvedValue()
    vi.spyOn(store, 'fetchCountryVisits').mockResolvedValue()
  })

  // The city page aggregates visits by city name across countries, so the link must not narrow by country.
  it('opens the day search for the city the page shows, in every country', async () => {
    route.params = { name: 'Тернопіль' }
    vi.spyOn(store, 'fetchCityDetails').mockImplementation(async () => {
      store.cityDetails = { cityName: 'Тернопіль', country: 'Україна', statistics, topPlaces: [] }
    })
    const wrapper = mount(CityDetailsPage, { global: { plugins: [PrimeVue], stubs } })
    await flushPromises()
    expect(JSON.parse(findDaysTarget(wrapper).query.q)).toEqual({
      version: 1, places: [{ type: 'CITY', name: 'Тернопіль' }]
    })
  })

  it('opens the day search for the country', async () => {
    route.params = { name: 'Україна' }
    vi.spyOn(store, 'fetchCountryDetails').mockImplementation(async () => {
      store.countryDetails = { countryName: 'Україна', cities: [], statistics, topPlaces: [] }
    })
    const wrapper = mount(CountryDetailsPage, { global: { plugins: [PrimeVue], stubs } })
    await flushPromises()
    expect(JSON.parse(findDaysTarget(wrapper).query.q)).toEqual({ version: 1, places: [{ type: 'COUNTRY', name: 'Україна' }] })
  })
})
