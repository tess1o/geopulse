import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useMemoriesStore } from '@/stores/memories'
import MemoryPhotoStrip from './MemoryPhotoStrip.vue'

vi.mock('@/utils/apiService', () => ({ default: { get: vi.fn() } }))
vi.mock('@/utils/imageService', () => ({
  imageService: {
    loadAuthenticatedImage: vi.fn(async (url) => `blob:${url}`),
    revokeBlobUrl: vi.fn()
  }
}))

const window = { start: '2023-12-14T00:00:00Z', end: '2023-12-18T00:00:00Z' }
const photos = (count) => Array.from({ length: count }, (_, index) => ({
  id: `p${index}`,
  thumbnailUrl: `/integrations/immich/photos/p${index}/thumbnail`
}))

const mountStrip = async (props, preview) => {
  const store = useMemoriesStore()
  vi.spyOn(store, 'fetchPhotos').mockResolvedValue(preview)
  const wrapper = mount(MemoryPhotoStrip, {
    props: { window, headline: 'Lisbon', ...props },
    global: { stubs: { Button: { props: ['label'], emits: ['click'], template: '<button class="see-all" @click="$emit(\'click\')">{{ label }}</button>' } } }
  })
  await flushPromises()
  return { wrapper, store }
}

describe('MemoryPhotoStrip', () => {
  beforeEach(() => setActivePinia(createPinia()))

  it('asks for six photos on the lead and lays them out as a collage', async () => {
    const { wrapper, store } = await mountStrip({ limit: 6 }, { photos: photos(6), found: 42, complete: true })

    expect(store.fetchPhotos).toHaveBeenCalledWith(window, 6)
    expect(wrapper.findAll('.memory-photo')).toHaveLength(6)
    expect(wrapper.find('.memory-photos-row').classes()).toContain('is-collage')
    expect(wrapper.get('.memory-photos-row').attributes('data-count')).toBe('6')
    expect(wrapper.get('.see-all').text()).toBe('See all 42 photos')
  })

  it('lays out the collage for the photos it got, and keeps fewer than four in a row', async () => {
    const five = (await mountStrip({ limit: 6 }, { photos: photos(5), found: 5, complete: true })).wrapper
    expect(five.get('.memory-photos-row').classes()).toContain('is-collage')
    expect(five.get('.memory-photos-row').attributes('data-count')).toBe('5')

    setActivePinia(createPinia())
    const three = (await mountStrip({ limit: 6 }, { photos: photos(3), found: 3, complete: true })).wrapper
    expect(three.get('.memory-photos-row').classes()).not.toContain('is-collage')
    expect(three.get('.see-all').text()).toBe('See all 3 photos')
  })

  it('shows three in a row on other cards, and says when Immich has more than the preview counted', async () => {
    const { wrapper } = await mountStrip({ limit: 3 }, { photos: photos(3), found: 50, complete: false })

    expect(wrapper.findAll('.memory-photo')).toHaveLength(3)
    expect(wrapper.find('.memory-photos-row').classes()).not.toContain('is-collage')
    expect(wrapper.get('.see-all').text()).toBe('See all photos (50+)')
  })

  it('opens one photo, or asks for all of them', async () => {
    const { wrapper } = await mountStrip({ limit: 3 }, { photos: photos(2), found: 2, complete: true })

    await wrapper.findAll('.memory-photo')[1].trigger('click')
    await wrapper.get('.see-all').trigger('click')

    expect(wrapper.emitted('open')[0][0]).toMatchObject({ index: 1 })
    expect(wrapper.emitted('open-all')).toEqual([[window]])
  })

  it('shows nothing without photos', async () => {
    const { wrapper } = await mountStrip({ limit: 3 }, { photos: [], found: 0, complete: true })

    expect(wrapper.classes()).toContain('is-empty')
    expect(wrapper.find('.see-all').exists()).toBe(false)
  })
})
