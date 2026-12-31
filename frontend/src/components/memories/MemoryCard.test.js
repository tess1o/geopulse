import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import MemoryCard from './MemoryCard.vue'

const push = vi.fn()
vi.mock('vue-router', () => ({ useRouter: () => ({ push }) }))
vi.mock('@/composables/useUnits', () => ({ useUnits: () => ({ getDistanceUnit: () => 'KILOMETERS' }) }))

const card = {
  key: 'city:Portugal:Lisbon@2023-12-14/2023-12-17',
  type: 'PAST_WEEK',
  subject: 'JOURNEY',
  yearsAgo: 3,
  startsInWeek: true,
  lead: true,
  localStart: '2023-12-14',
  localEnd: '2023-12-17',
  timezone: 'Europe/Lisbon',
  timezoneFallback: false,
  headline: 'Lisbon',
  facts: { nights: 4, nightsAtLeast: false, distanceKm: 7000, distanceFromHomeKm: 3456, movementType: 'FLIGHT', places: ['Hotel Lisbon', 'LX Factory'] },
  note: { id: 55, snippet: 'best pastel de nata' },
  badges: [{ type: 'FIRST_COUNTRY', name: 'Portugal' }],
  action: { type: 'TIMELINE', start: '2023-12-14', end: '2023-12-17' },
  hideTargets: [
    { kind: 'EVENT', subjectKey: 'city:Portugal:Lisbon@2023-12-14/2023-12-17', label: 'Lisbon', dateFrom: '2023-12-14', dateTo: '2023-12-17' },
    { kind: 'CITY', subjectKey: 'city:Portugal:Lisbon', label: 'Lisbon' },
    { kind: 'DATES', subjectKey: 'dates:2023-12-14/2023-12-17', label: '14–17 Dec 2023', dateFrom: '2023-12-14', dateTo: '2023-12-17' }
  ]
}

const mountCard = (props = {}) => mount(MemoryCard, {
  props: { card, current: true, today: '2026-12-15', ...props },
  global: {
    stubs: {
      MemoryPhotoStrip: true,
      Menu: { name: 'Menu', props: ['model'], template: '<ul class="menu"><li v-for="item in model" :key="item.label">{{ item.label }}</li></ul>' },
      Button: { props: ['label', 'ariaLabel'], emits: ['click'], template: '<button :aria-label="ariaLabel" @click="$emit(\'click\', $event)">{{ label }}</button>' }
    }
  }
})

describe('MemoryCard', () => {
  it('tells the story: kind, when, what happened, the note, its places and the first visit', () => {
    const wrapper = mountCard({ lead: true })

    expect(wrapper.classes()).toEqual(expect.arrayContaining(['memory-card', 'tone-journey', 'is-lead']))
    expect(wrapper.get('.memory-kind').text()).toBe('Journey')
    expect(wrapper.get('.memory-when').text()).toBe('On this day, 3 years ago')
    expect(wrapper.get('h3').text()).toBe('Lisbon')
    expect(wrapper.get('.memory-story').text())
      .toBe('You spent 4 nights away. 7,000 km of travel recorded, mostly by plane. 3,456 km from home.')
    expect(wrapper.text()).toContain('“best pastel de nata”')
    expect(wrapper.findAll('.memory-places li').map(item => item.text())).toEqual(['Hotel Lisbon', 'LX Factory'])
    expect(wrapper.get('.memory-badges').text()).toContain('First recorded visit to Portugal')
    expect(wrapper.get('.memory-badges .flag').classes()).toContain('flag-pt')
    expect(wrapper.get('time').attributes('title')).toBe('Local dates in Europe/Lisbon')
    expect(wrapper.get('.memory-media').attributes('aria-hidden')).toBe('true')
    expect(wrapper.find('.memory-media-route').exists()).toBe(true)
  })

  it('names a week by how long ago it was and draws no route to one place', () => {
    const wrapper = mountCard({
      lead: true,
      card: { ...card, key: 'week:2025-12-14', subject: 'WEEK', yearsAgo: 1, headline: undefined, note: null, badges: [], facts: { placeCount: 2, distanceFromHomeKm: 4 } }
    })

    expect(wrapper.get('h3').text()).toBe('Your week a year ago')
    expect(wrapper.find('.memory-when').exists()).toBe(false)
    expect(wrapper.find('.memory-media').exists()).toBe(false)
    expect(wrapper.get('.memory-kind i').classes()).toContain('pi-calendar')
    expect(wrapper.find('[aria-label="More options for Your week a year ago"]').exists()).toBe(true)
  })

  it('stays compact unless it leads, with its icon and an address line under a geocoded name', () => {
    const wrapper = mountCard({
      lead: false,
      card: { ...card, subject: 'PLACE', type: 'REDISCOVER', headline: 'Офісний центр', addressLine: 'вулиця Богдана Хмельницького 23', note: null, badges: [], facts: { visitDays: 8, firstVisit: '2025-03-02', lastVisit: '2025-06-20' }, action: { type: 'PLACE', placeType: 'favorite', placeId: 4 } }
    })

    expect(wrapper.find('.memory-media').exists()).toBe(false)
    expect(wrapper.classes()).toContain('tone-rediscover')
    expect(wrapper.find('.memory-icon i').classes()).toContain('pi-compass')
    expect(wrapper.find('.memory-when').exists()).toBe(false)
    expect(wrapper.get('.memory-address').text()).toBe('вулиця Богдана Хмельницького 23')
    expect(wrapper.get('.memory-story').text()).toContain('You came here on 8 days')
  })

  it('shows the country flag of a first visit', () => {
    const wrapper = mountCard({ lead: false, card: { ...card, subject: 'FIRST_COUNTRY', type: 'FIRST_VISIT', headline: 'Japan', badges: [], facts: {} } })

    expect(wrapper.get('.memory-flag').classes()).toContain('flag-jp')
    expect(wrapper.get('.memory-flag').attributes('aria-label')).toBe('Flag of Japan')
  })

  it('offers each hide choice by what it hides and sends dates to be confirmed', () => {
    const wrapper = mountCard()
    const items = wrapper.findComponent({ name: 'Menu' }).props('model')

    expect(items.map(item => item.label)).toEqual(['Hide this memory', 'Don’t show memories from Lisbon', 'Hide memories from these dates…'])
    items[1].command()
    items[2].command()
    expect(wrapper.emitted('hide')).toEqual([[card.hideTargets[1]]])
    expect(wrapper.emitted('hide-dates')).toEqual([[card.hideTargets[2]]])
    expect(wrapper.get('[aria-label="More options for Lisbon"]').exists()).toBe(true)
  })

  it('opens those days on the Timeline', async () => {
    const wrapper = mountCard()

    await wrapper.findAll('button').find(button => button.text() === 'Open those days').trigger('click')

    expect(push).toHaveBeenCalledWith({ path: '/app/timeline', query: { start: '2023-12-14', end: '2023-12-17' } })
  })
})
