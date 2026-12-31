import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useMemoriesStore } from '@/stores/memories'
import MemoriesPage from './MemoriesPage.vue'

const { route, push, toastAdd, preferences } = vi.hoisted(() => ({
  route: { query: {} },
  push: vi.fn(),
  toastAdd: vi.fn(),
  preferences: { value: { memoriesEnabled: false } }
}))
vi.mock('vue-router', () => ({ useRoute: () => route, useRouter: () => ({ push }) }))
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: toastAdd }) }))
vi.mock('@/utils/apiService', () => ({ default: { get: vi.fn(), post: vi.fn(), delete: vi.fn() } }))
vi.mock('@/composables/useTimezone', () => ({ useTimezone: () => ({ getTimezone: () => 'Europe/Kyiv' }) }))
vi.mock('@/stores/notifications', () => ({
  useNotificationsStore: () => ({ fetchPreferences: vi.fn(async () => preferences.value) })
}))

const card = (key, headline) => ({
  key,
  type: 'PAST_WEEK',
  subject: 'JOURNEY',
  yearsAgo: 3,
  headline,
  localStart: '2023-12-14',
  localEnd: '2023-12-17',
  hideTargets: [{ kind: 'EVENT', subjectKey: `${key}`, label: headline, dateFrom: '2023-12-14', dateTo: '2023-12-17' }]
})

const edition = (overrides = {}) => ({
  editionDate: '2026-12-13',
  current: true,
  nextEditionDate: '2026-12-20',
  historyStart: '2019-03-02',
  hiddenCount: 0,
  cards: [card('city:Portugal:Lisbon@2023-12-14/2023-12-17', 'Lisbon'), card('note:5', 'First snow')],
  ...overrides
})

const mountPage = async (value) => {
  const store = useMemoriesStore()
  vi.spyOn(store, 'fetchEdition').mockImplementation(async () => {
    store.edition = value
    return value
  })
  const wrapper = shallowMount(MemoriesPage, {
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        PageContainer: { template: '<div><slot name="actions" /><slot /></div>' },
        BaseCard: { template: '<section class="state"><slot /></section>' },
        Dialog: { template: '<div class="dialog"><slot /><slot name="footer" /></div>' },
        DatePicker: { name: 'DatePicker', props: ['modelValue', 'minDate', 'maxDate', 'selectionMode'], emits: ['update:model-value'], template: '<div class="date-picker" />' },
        RouterLink: { props: ['to'], template: '<a class="link"><slot /></a>' },
        Button: { props: ['label'], emits: ['click'], template: '<button @click="$emit(\'click\')">{{ label }}</button>' },
        MemoryCard: { name: 'MemoryCard', props: ['card', 'current', 'today', 'lead'], emits: ['hide', 'hide-dates', 'open-photos'], template: '<article class="card">{{ card.headline }}</article>' }
      }
    }
  })
  await flushPromises()
  return { wrapper, store }
}

describe('MemoriesPage', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    route.query = {}
    push.mockReset()
    toastAdd.mockReset()
    preferences.value = { memoriesEnabled: false }
  })

  it('shows the edition cards in order and offers weekly delivery when it is off', async () => {
    const { wrapper } = await mountPage(edition())

    expect(wrapper.findAll('.card').map(item => item.text())).toEqual(['Lisbon', 'First snow'])
    expect(wrapper.text()).toContain('Get these every Sunday')
    expect(wrapper.text()).toContain('Previous week')
    expect(wrapper.findAll('button').map(button => button.text())).not.toContain('This week')
  })

  it('heads the current edition as this week and an older one by its date', async () => {
    const { wrapper } = await mountPage(edition())
    expect(wrapper.get('h1').text()).toBe('This week in your past')
    expect(wrapper.get('.memories-kicker').text()).toBe('Memories · Week of December 13')
    expect(wrapper.get('.memories-summary').text()).toBe('2 memories from 2023')

    setActivePinia(createPinia())
    const older = await mountPage(edition({ current: false, editionDate: '2025-10-05' }))
    expect(older.wrapper.get('h1').text()).toBe('Week of October 5, 2025')
  })

  it('shows the first memory large only when it has a story, and a grid only for three or more', async () => {
    const leading = (await mountPage(edition({ cards: [
      { ...card('a', 'Lisbon'), lead: true }, card('b', 'Bucha'), card('c', 'Cafe'), card('d', 'Porto')
    ] }))).wrapper
    const cards = leading.findAllComponents({ name: 'MemoryCard' })
    expect(cards.map(item => item.props('lead'))).toEqual([true, false, false, false])
    expect(leading.find('.memories-lead').exists()).toBe(true)
    expect(leading.get('.memories-list').classes()).toContain('is-grid')

    setActivePinia(createPinia())
    const sparse = (await mountPage(edition({ cards: [card('x', 'Office centre'), card('y', 'Ternopil')] }))).wrapper
    expect(sparse.findAllComponents({ name: 'MemoryCard' }).map(item => item.props('lead'))).toEqual([false, false])
    expect(sparse.find('.memories-lead').exists()).toBe(false)
    expect(sparse.get('.memories-list').classes()).not.toContain('is-grid')
  })

  it('does not offer weekly delivery once it is on', async () => {
    preferences.value = { memoriesEnabled: true }
    const { wrapper } = await mountPage(edition())

    expect(wrapper.text()).not.toContain('Get these every Sunday')
  })

  it('hides a card with an undo, and brings it back', async () => {
    const { wrapper, store } = await mountPage(edition())
    vi.spyOn(store, 'hide').mockResolvedValue({ id: 9 })
    vi.spyOn(store, 'unhide').mockResolvedValue()

    wrapper.findAllComponents({ name: 'MemoryCard' })[0].vm.$emit('hide', edition().cards[0].hideTargets[0])
    await flushPromises()

    expect(store.hide).toHaveBeenCalledWith(edition().cards[0].hideTargets[0])
    expect(wrapper.findAll('.card').map(item => item.text())).toEqual(['First snow'])
    expect(wrapper.text()).toContain('Memory hidden.')

    await wrapper.findAll('button').find(button => button.text() === 'Undo').trigger('click')
    await flushPromises()

    expect(store.unhide).toHaveBeenCalledWith(9)
    expect(wrapper.findAll('.card').map(item => item.text())).toEqual(['Lisbon', 'First snow'])
  })

  it('opens every photo of a memory in the viewer when asked', async () => {
    const { wrapper, store } = await mountPage(edition())
    const all = [{ id: 'a' }, { id: 'b' }]
    vi.spyOn(store, 'fetchAllPhotos').mockResolvedValue(all)
    const photoWindow = { start: '2023-12-14T00:00:00Z', end: '2023-12-18T00:00:00Z' }

    wrapper.findAllComponents({ name: 'MemoryCard' })[0].vm.$emit('open-all-photos', photoWindow)
    await flushPromises()

    expect(store.fetchAllPhotos).toHaveBeenCalledWith(photoWindow)
    const viewer = wrapper.findComponent({ name: 'PhotoViewerDialog' })
    expect(viewer.props('visible')).toBe(true)
    expect(viewer.props('photos')).toEqual(all)
  })

  it('brings the card back with an error when hiding fails', async () => {
    const { wrapper, store } = await mountPage(edition())
    vi.spyOn(store, 'hide').mockRejectedValue(new Error('offline'))

    wrapper.findAllComponents({ name: 'MemoryCard' })[1].vm.$emit('hide', { kind: 'MEMORY', subjectKey: 'note:5' })
    await flushPromises()

    expect(wrapper.findAll('.card')).toHaveLength(2)
    expect(toastAdd).toHaveBeenCalledWith(expect.objectContaining({ severity: 'error' }))
  })

  it.each([
    ['without any history', { historyStart: null, cards: [] }, 'Memories need recorded history'],
    ['in the first year', { historyStart: '2026-06-01', cards: [] }, 'Your first memories arrive on'],
    ['when everything was hidden', { hiddenCount: 2, cards: [] }, 'Your hidden memories filtered out this week'],
    ['on a quiet week', { cards: [] }, 'Nothing was recorded this week in earlier years']
  ])('explains an empty edition %s', async (_, overrides, text) => {
    const { wrapper } = await mountPage(edition(overrides))

    expect(wrapper.text()).toContain(text)
  })

  it('reports a failure instead of an empty week, and moves between weeks', async () => {
    const store = useMemoriesStore()
    vi.spyOn(store, 'fetchEdition').mockImplementation(async () => {
      store.error = { status: 500 }
      return null
    })
    const failed = shallowMount(MemoriesPage, {
      global: { stubs: { AppLayout: { template: '<div><slot /></div>' }, PageContainer: { template: '<div><slot /></div>' }, BaseCard: { template: '<section><slot /></section>' } } }
    })
    await flushPromises()
    expect(failed.text()).toContain('Memories could not be loaded')
    expect(failed.text()).not.toContain('Nothing was recorded')

  })

  describe('moving between weeks', () => {
    // Thursday 17 Dec 2026 in Kyiv: the current edition is Sunday 13 December.
    beforeEach(() => {
      vi.useFakeTimers({ toFake: ['Date'] })
      vi.setSystemTime(new Date('2026-12-17T10:00:00Z'))
    })
    afterEach(() => vi.useRealTimers())

    const buttons = (wrapper) => wrapper.findAll('.memories-weeks button')
    const click = (wrapper, label) => buttons(wrapper).find(button => button.text() === label).trigger('click')

    it('offers only the previous week from the current one', async () => {
      const { wrapper } = await mountPage(edition())

      expect(buttons(wrapper).map(button => button.text())).toEqual(['Previous week'])
      await click(wrapper, 'Previous week')
      expect(push).toHaveBeenCalledWith({ path: '/app/memories', query: { edition: '2026-12-06' } })
    })

    it('steps back and forward a week at a time, and jumps to this week from further back', async () => {
      const { wrapper } = await mountPage(edition({ current: false, editionDate: '2026-11-22', nextEditionDate: '2026-11-29' }))

      expect(buttons(wrapper).map(button => button.text())).toEqual(['Previous week', 'Next week', 'This week'])
      await click(wrapper, 'Previous week')
      expect(push).toHaveBeenLastCalledWith({ path: '/app/memories', query: { edition: '2026-11-15' } })
      await click(wrapper, 'Next week')
      expect(push).toHaveBeenLastCalledWith({ path: '/app/memories', query: { edition: '2026-11-29' } })
      await click(wrapper, 'This week')
      expect(push).toHaveBeenLastCalledWith({ path: '/app/memories', query: {} })
    })

    it('goes to the week of any day picked, and to this week when the day is in it', async () => {
      const { wrapper } = await mountPage(edition({ current: false, editionDate: '2026-11-22', nextEditionDate: '2026-11-29' }))
      await wrapper.findAll('button').find(button => button.text() === 'Choose a week').trigger('click')
      const weekPicker = wrapper.findAllComponents({ name: 'DatePicker' }).find(item => item.props('maxDate'))

      expect(weekPicker.props('minDate')).toEqual(new Date(2020, 2, 2))
      expect(weekPicker.props('maxDate')).toEqual(new Date(2026, 11, 17))
      weekPicker.vm.$emit('update:model-value', new Date(2023, 6, 19))
      expect(push).toHaveBeenLastCalledWith({ path: '/app/memories', query: { edition: '2023-07-16' } })
      weekPicker.vm.$emit('update:model-value', new Date(2026, 11, 15))
      expect(push).toHaveBeenLastCalledWith({ path: '/app/memories', query: {} })
    })

    it('makes next week this week when it is, without a second button for it', async () => {
      const { wrapper } = await mountPage(edition({ current: false, editionDate: '2026-12-06', nextEditionDate: '2026-12-13' }))

      expect(buttons(wrapper).map(button => button.text())).toEqual(['Previous week', 'Next week'])
      await click(wrapper, 'Next week')
      expect(push).toHaveBeenLastCalledWith({ path: '/app/memories', query: {} })
    })
  })
})
