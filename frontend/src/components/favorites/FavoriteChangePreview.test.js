import { mount } from '@vue/test-utils'
import { expect, it } from 'vitest'
import FavoriteChangePreview from './FavoriteChangePreview.vue'

const stubs = { global: { stubs: { Tag: { props: ['value'], template: '<span class="tag">{{ value }}</span>' } } } }

it('says which visits a name no longer covers when it starts later, without coordinates', () => {
  const before = { type: 'AREA', name: 'Station', city: 'Przemyśl', country: 'Poland',
    northEastLat: 49.78, northEastLon: 22.78, southWestLat: 49.77, southWestLon: 22.77, validFrom: null, validUntil: null }
  const after = { ...before, validFrom: '2026-08-01T00:00:00Z' }
  const wrapper = mount(FavoriteChangePreview, { props: { rows: [{ before, after }], message: 'Your whole timeline will be updated in the background.' }, ...stubs })
  expect(wrapper.text()).toContain('Station')
  expect(wrapper.text()).toMatch(/No longer used for visits before .*2026/)
  expect(wrapper.text()).not.toMatch(/49\.78|22\.77/)
  expect(wrapper.find('svg').exists()).toBe(false)
  expect(wrapper.text()).toContain('Your whole timeline will be updated in the background.')
  wrapper.unmount()
})

it('draws a reshaped area over its old shape', () => {
  const before = { type: 'AREA', name: 'Park', geometry: { type: 'Polygon', coordinates: [[[30,50],[31,50],[31,51],[30,50]]] } }
  const after = { ...before, geometry: { type: 'Polygon', coordinates: [[[32,50],[33,50],[32,51],[32,50]]] } }
  const wrapper = mount(FavoriteChangePreview, { props: { rows: [{ before, after }] }, ...stubs })
  expect(wrapper.find('.shape-before').attributes('points')).toBe('30,-50 31,-50 31,-51 30,-50')
  expect(wrapper.find('.shape-after').attributes('points')).toBe('32,-50 33,-50 32,-51 32,-50')
  expect(wrapper.text()).toContain('Area shape changed')
  wrapper.unmount()
})

it('describes a split from a date: the old name ends, the new one is added, a moved point as a distance', () => {
  const old = { type: 'POINT', name: 'Dark Horse', latitude: 49.835, longitude: 24.075, validFrom: null, validUntil: null }
  const rows = [
    { before: old, after: { ...old, validUntil: '2026-11-06T00:00:00Z' } },
    { before: null, after: { ...old, name: 'Vanilla', latitude: 49.836, validFrom: '2026-11-06T00:00:00Z' } }
  ]
  const wrapper = mount(FavoriteChangePreview, { props: { rows }, ...stubs })
  const text = wrapper.text()
  expect(text).toMatch(/Dark Horse.*No longer used for visits from .*2026 on/)
  expect(text).toMatch(/Vanilla.*New.*Applies: From .*2026/)
  wrapper.unmount()

  const moved = mount(FavoriteChangePreview, { props: { rows: [{ before: old, after: { ...old, latitude: 49.836 } }] }, ...stubs })
  expect(moved.text()).toMatch(/Moved by 111 m/)
  moved.unmount()
})

it('describes a removed name that always applied', () => {
  const wrapper = mount(FavoriteChangePreview, { props: { rows: [{ before: { type: 'POINT', name: 'Old', latitude: 1, longitude: 1 }, after: null }] }, ...stubs })
  expect(wrapper.text()).toContain('Removed')
  expect(wrapper.text()).toContain('No longer used for any visits')
  wrapper.unmount()
})
