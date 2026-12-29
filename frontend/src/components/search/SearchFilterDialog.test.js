import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import PrimeVue from 'primevue/config'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useAuthStore } from '@/stores/auth'
import SearchFilterDialog from './SearchFilterDialog.vue'

const Dialog = { props: ['visible'], template: '<div><slot /></div>' }

const show = vi.fn()
const Popover = { emits: ['show', 'hide'], setup: (_, { expose }) => { expose({ show }) }, template: '<div class="popover"><slot /></div>' }

function open(kind, fields, props) {
  return mount(SearchFilterDialog, {
    props: { kind, fields, title: 'Filter', labelOptions: [], placeLabel: place => place.name, ...props },
    global: { plugins: [PrimeVue], stubs: { Dialog, Popover } }
  })
}

const inputs = wrapper => Object.fromEntries(wrapper.findAll('label[for]')
  .map(label => [label.text(), wrapper.find(`#${label.attributes('for')}`).element.value]))

describe('search filter dialog units', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })

  it('edits trips in miles and minutes and applies meters and seconds', async () => {
    useAuthStore().user = { distanceUnit: 'MILES' }
    const wrapper = open('trip', { trip: { types: ['WALK'], minDistanceMeters: 16093, minDurationSeconds: 1800 } })
    expect(inputs(wrapper)).toMatchObject({ 'Minimum distance (mi)': '10', 'Minimum trip duration (minutes)': '30' })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.emitted('apply')[0][0]).toEqual({ trip: { types: ['WALK'], minDistanceMeters: 16093, minDurationSeconds: 1800 } })
  })

  it('edits temperatures in Fahrenheit and applies Celsius', async () => {
    useAuthStore().user = { temperatureUnit: 'FAHRENHEIT' }
    const wrapper = open('weather', { weather: { conditions: ['RAIN'], minTempC: 10 } })
    expect(inputs(wrapper)).toMatchObject({ 'Minimum temperature (°F)': '50' })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.emitted('apply')[0][0]).toEqual({ weather: { conditions: ['RAIN'], minTempC: 10 } })
  })

  it('picks any of the weather conditions', async () => {
    const wrapper = open('weather', { weather: { conditions: ['RAIN'] } })
    expect(wrapper.text()).toContain('Any selected condition can match.')
    await wrapper.get('#search-weather-SUNNY').setValue(true)
    await wrapper.get('#search-weather-RAIN').setValue(false)
    await wrapper.get('#search-weather-CLOUDY').setValue(true)
    await wrapper.get('form').trigger('submit')
    expect(wrapper.emitted('apply')[0][0]).toEqual({ weather: { conditions: ['SUNNY', 'CLOUDY'] } })
  })

  it('will not apply a place that was typed but not chosen, and drops stale suggestions', async () => {
    const wrapper = open('place', {})
    expect(wrapper.text()).toContain('Choose a place, city, or country')
    const place = wrapper.findComponent({ name: 'AutoComplete' })
    await place.vm.$emit('update:modelValue', 'Cambridge')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.emitted('apply')).toBeUndefined()
    expect(wrapper.text()).toContain('Choose one of the suggestions or clear the place field.')

    await place.vm.$emit('update:modelValue', '')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.emitted('apply')[0][0]).toEqual({})
  })

  it('keeps the temperature dialog open when the bounds are reversed', async () => {
    const wrapper = open('weather', { weather: { minTempC: 20, maxTempC: 5 } })
    await wrapper.get('form').trigger('submit')
    expect(wrapper.emitted('apply')).toBeUndefined()
    expect(wrapper.text()).toContain('The minimum temperature must not be above the maximum.')
  })

  it('edits the minimum stay in minutes', async () => {
    const wrapper = open('place', { places: [{ type: 'CITY', name: 'Lviv' }], stay: { minDurationSeconds: 600 } })
    expect(inputs(wrapper)).toMatchObject({ 'Minimum stay (minutes)': '10' })
    await wrapper.get('form').trigger('submit')
    expect(wrapper.emitted('apply')[0][0]).toEqual({ places: [{ type: 'CITY', name: 'Lviv' }], stay: { minDurationSeconds: 600 } })
  })

  it('opens next to its button and offers to clear an active filter', async () => {
    const anchor = document.createElement('button')
    show.mockClear()
    const wrapper = open('weather', { weather: { conditions: ['RAIN'] } }, { anchor })
    await flushPromises()
    expect(show).toHaveBeenCalledWith({ currentTarget: anchor }, anchor)
    expect(wrapper.find('.popover').exists()).toBe(true)
    await wrapper.findAll('button').find(button => button.text() === 'Clear').trigger('click')
    expect(wrapper.emitted('apply')).toEqual([[{}]])
    expect(open('weather', {}, { anchor }).findAll('button').some(button => button.text() === 'Clear')).toBe(false)
  })

  it('closes on Escape and returns to its button, unless a list inside is open', async () => {
    const anchor = document.body.appendChild(document.createElement('button'))
    const wrapper = open('place', {}, { anchor })
    const input = wrapper.get('#search-visited-place')
    input.element.setAttribute('aria-expanded', 'true')
    await input.trigger('keydown', { key: 'Escape' })
    expect(wrapper.emitted('close')).toBeUndefined()
    input.element.setAttribute('aria-expanded', 'false')
    await input.trigger('keydown', { key: 'Escape' })
    expect(wrapper.emitted('close')).toHaveLength(1)
    expect(document.activeElement).toBe(anchor)
    anchor.remove()
  })

  it.each([[{}, 'present'], [{ hasNote: false }, 'absent']])('edits having a note %j', async (fields, value) => {
    const wrapper = open('note', fields)
    expect(wrapper.get(`#search-note-${value}`).element.checked).toBe(true)
    await wrapper.get('#search-note-absent').setValue(true)
    await wrapper.get('form').trigger('submit')
    expect(wrapper.emitted('apply')[0][0]).toEqual({ hasNote: false })
  })

  describe('photos', () => {
    const submit = async wrapper => {
      await wrapper.get('form').trigger('submit')
      return wrapper.emitted('apply')[0][0]
    }
    const choose = (wrapper, label) => wrapper.findAll('.search-choice').find(choice => choice.text() === label).get('input').setValue(true)
    const chosen = wrapper => wrapper.findAll('.search-choice').filter(choice => choice.get('input').element.checked).map(choice => choice.text()).join()

    it('filters nothing until with or without photos is chosen', async () => {
      const wrapper = open('photos', {})
      expect(chosen(wrapper)).toBe('All days')
      expect(wrapper.find('#search-photo-text').exists()).toBe(false)
      expect(await submit(wrapper)).toEqual({})
    })

    it('finds days with photos, and optionally by what is in them', async () => {
      const any = open('photos', {})
      await choose(any, 'With photos')
      expect(await submit(any)).toEqual({ photos: { hasPhotos: true } })
      const text = open('photos', {})
      await choose(text, 'With photos')
      await text.get('#search-photo-text').setValue(' beach ')
      expect(await submit(text)).toEqual({ photos: { text: 'beach' } })
    })

    it('finds days without photos, which have nothing in them to search for', async () => {
      const wrapper = open('photos', { photos: { hasPhotos: true, text: 'beach' } })
      expect(chosen(wrapper)).toBe('With photos')
      expect(wrapper.get('#search-photo-text').element.value).toBe('beach')
      await choose(wrapper, 'Without photos')
      expect(wrapper.find('#search-photo-text').exists()).toBe(false)
      expect(await submit(wrapper)).toEqual({ photos: { hasPhotos: false } })
    })

    it('reopens on the active choice and goes back to all days', async () => {
      const wrapper = open('photos', { photos: { hasPhotos: false } })
      expect(chosen(wrapper)).toBe('Without photos')
      await choose(wrapper, 'All days')
      expect(await submit(wrapper)).toEqual({})
    })

    it('says what Immich cannot do instead of offering it', async () => {
      const none = open('photos', {}, { photosAvailable: false, photoTextAvailable: false, photoProblem: 'Connect Immich' })
      expect(none.text()).toContain('Connect Immich')
      expect(none.find('button[type="submit"]').exists()).toBe(false)
      const plain = open('photos', {}, { photoTextAvailable: false, photoProblem: 'No smart search' })
      expect(plain.text()).not.toContain('No smart search')
      await choose(plain, 'With photos')
      expect(plain.text()).toContain('No smart search')
      expect(plain.find('#search-photo-text').exists()).toBe(false)
    })
  })
})
