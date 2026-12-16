import { useFavoritesStore } from '@/stores/favorites'
import { createPinia } from 'pinia'
import { mount } from '@vue/test-utils'
import { reactive } from 'vue'
import { describe, expect, it } from 'vitest'
import EditFavoriteDialog from './EditFavoriteDialog.vue'
import { useTimezone } from '@/composables/useTimezone'
import FavoriteDateTimeInput from '@/components/favorites/FavoriteDateTimeInput.vue'

const point = { id: 1, type: 'POINT', name: 'Old place', latitude: 50, longitude: 30,
  historyId: 'history', historyRevision: 2, validFrom: null, validUntil: '2027-01-01T00:00:00Z' }
const dialog = { props: ['visible'], template: '<section><slot/><slot name="footer"/></section>' }
const mountEditor = (favorite, props = {}, stubs = {}) => mount(EditFavoriteDialog, { props: { visible: true, favoriteLocation: favorite, ...props },
  global: { plugins: [createPinia()], stubs: { Dialog: dialog, Button: true, InputText: true, InputNumber: true, RadioButton: true,
    FavoriteDateTimeInput: true, Checkbox: true, MapContainer: true, ...stubs } } })

describe('favorite definition editor', () => {
  it('blocks a pending creation with a skipped or incomplete time until explicitly choosing No start', async () => {
    const timezone = useTimezone(), previousZone = timezone.getTimezone()
    timezone.setTimezone('America/New_York')
    const wrapper = mountEditor({ name: 'Pending', type: 'POINT', tempId: 'draft', latitude: 50, longitude: 30,
      validFrom: '2026-03-08T06:30:00Z' }, {}, { FavoriteDateTimeInput: false, DatePicker: true, Checkbox: true })
    try {
      const input = wrapper.findComponent(FavoriteDateTimeInput)
      input.vm.onTime('02:30')
      await wrapper.vm.$nextTick()
      expect(wrapper.vm.canSave).toBe(false)
      expect(input.emitted('update:invalid').at(-1)).toEqual([true])
      input.vm.onTime('')
      await wrapper.vm.$nextTick()
      expect(wrapper.vm.canSave).toBe(false)
      wrapper.vm.pendingFromOpen = true
      await wrapper.vm.$nextTick()
      expect(wrapper.vm.canSave).toBe(true)
      wrapper.vm.onEditButton()
      expect(wrapper.emitted('edit-favorite')[0][0].validFrom).toBeNull()
    } finally { wrapper.unmount(); timezone.setTimezone(previousZone) }
  })
  it('requires an end date or explicit No end for a pending creation', async () => {
    const wrapper = mountEditor({ name: 'Pending', type: 'POINT', tempId: 'draft', latitude: 50, longitude: 30,
      validUntil: '2026-06-01T12:30:00Z' }, {}, { FavoriteDateTimeInput: false, DatePicker: true })
    const input = wrapper.findComponent(FavoriteDateTimeInput)
    input.vm.onTime('')
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.canSave).toBe(false)
    wrapper.vm.onEditButton()
    expect(wrapper.emitted('edit-favorite')).toBeUndefined()
    wrapper.vm.pendingUntilOpen = true
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.canSave).toBe(true)
    wrapper.unmount()
  })
  it('resets position, original details, scope and dates when switching targets while visible', async () => {
    const wrapper = mountEditor({ ...point, initialScope: 'from' })
    wrapper.vm.position.latitude = 49
    wrapper.vm.effectiveFrom = '2026-06-01T00:00:00Z'
    await wrapper.setProps({ favoriteLocation: { ...point, id: 2, name: 'Next place', latitude: 51, longitude: 31,
      validFrom: '2027-01-01T00:00:00Z', validUntil: null } })
    expect(wrapper.vm.position).toEqual({ latitude: 51, longitude: 31 })
    expect(wrapper.vm.originalName).toBe('Next place')
    expect(wrapper.vm.scope).toBe('version')
    expect(wrapper.vm.pendingFrom).toBe('2027-01-01T00:00:00Z')
    expect(wrapper.vm.pendingUntil).toBeNull()
    wrapper.vm.onEditButton()
    expect(wrapper.emitted('edit-favorite')[0][0].position).toBeUndefined()
    wrapper.unmount()
  })
  it('asks for the new name of a change from a date and restores the saved name for a correction', async () => {
    const favorite = reactive({ ...point, initialScope: 'from' })
    const wrapper = mountEditor(favorite)
    expect(favorite.name).toBe('')
    expect(wrapper.vm.draftSnapshot()).toBe(wrapper.vm.initialDraft)
    expect(wrapper.find('#name').attributes('placeholder')).toBe('Old place')
    expect(wrapper.text()).toContain('New name')
    expect(wrapper.text()).not.toContain('Manage periods')
    wrapper.vm.scope = 'version'
    await wrapper.vm.$nextTick()
    expect(favorite.name).toBe('Old place')
    expect(wrapper.text()).not.toContain('New name')
    favorite.name = 'Typed'
    wrapper.vm.scope = 'from'
    await wrapper.vm.$nextTick()
    expect(favorite.name).toBe('Typed')
    wrapper.unmount()
  })
  it('names the new place in the summary and Save, and refuses a change that keeps every detail', async () => {
    const favorite = reactive({ ...point, city: 'Kyiv', country: 'Ukraine', initialScope: 'from' })
    const wrapper = mountEditor(favorite)
    wrapper.vm.effectiveFrom = '2026-06-01T12:00:00Z'
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.canSave).toBe(false)
    expect(wrapper.text()).toContain('Old place · Kyiv, Ukraine')
    expect(wrapper.text()).toContain('Enter the name to use from')
    wrapper.vm.keepName()
    await wrapper.vm.$nextTick()
    expect(favorite.name).toBe('Old place')
    expect(wrapper.vm.canSave).toBe(false)
    expect(wrapper.text()).toContain('This is the same as Old place')
    wrapper.vm.position.latitude = 49
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.canSave).toBe(true)
    favorite.name = 'New place'
    await wrapper.vm.$nextTick()
    expect(wrapper.text()).toContain('Old place applies before')
    expect(wrapper.vm.saveLabel).toMatch(/^Save New place from /)
    wrapper.unmount()
  })
  it.each([
    [null, null, /^All visits to Old place get the corrected details\.$/],
    ['2026-01-01T00:00:00Z', null, /^Visits to Old place from .+ on get the corrected details\.$/],
    [null, '2027-01-01T00:00:00Z', /^Visits to Old place before .+ get the corrected details\.$/],
    ['2026-01-01T00:00:00Z', '2027-01-01T00:00:00Z', /^Visits to Old place from .+ until .+ get the corrected details\.$/]
  ])('asks what happened and explains a correction of a period from %s until %s in a sentence', (validFrom, validUntil, hint) => {
    const wrapper = mountEditor({ ...point, validFrom, validUntil })
    expect(wrapper.find('legend').text()).toBe('What happened?')
    const [correct, changed] = wrapper.vm.scopeOptions
    expect(correct).toMatchObject({ label: 'There’s a mistake in the details' })
    expect(correct.hint).toMatch(hint)
    expect(changed).toMatchObject({ label: 'The place itself changed' })
    expect(changed.hint).toContain('Visits before the date you choose stay Old place; later visits get the new details.')
    wrapper.unmount()
  })
  it('asks for the new name when a visit changes the place from then on', async () => {
    const favorite = { ...point }
    const wrapper = mountEditor(favorite, { visit: { start: '2026-06-01T12:00:00Z' } })
    expect(favorite.name).toBe('Old place')
    wrapper.vm.scope = 'fromVisit'
    await wrapper.vm.$nextTick()
    expect(favorite.name).toBe('')
    wrapper.unmount()
  })
  it('opens the full split definition and keeps the original name in its scope explanation', async () => {
    const favorite = reactive({ ...point, initialScope: 'from' })
    const wrapper = mountEditor(favorite)
    expect(wrapper.vm.scope).toBe('from')
    wrapper.vm.effectiveFrom = '2026-06-01T12:00:00Z'
    favorite.name = 'New place'
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.scopeSummary).toContain('Earlier visits keep Old place')
    expect(wrapper.vm.canSave).toBe(true)
    wrapper.vm.position.latitude = null
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.canSave).toBe(false)
    wrapper.unmount()
  })
  it('edits the pending definition with explicit bounds without creating a persisted history target', async () => {
    const wrapper = mountEditor({ name: 'Pending', type: 'POINT', tempId: 'point-draft', latitude: 50, longitude: 30 })
    expect(wrapper.vm.scopeOptions).toEqual([])
    wrapper.vm.pendingFrom = '2026-01-01T00:00:00Z'
    wrapper.vm.pendingUntil = '2025-01-01T00:00:00Z'
    wrapper.vm.pendingFromOpen = false
    wrapper.vm.pendingUntilOpen = false
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.canSave).toBe(false)
    wrapper.vm.pendingUntil = null
    wrapper.vm.pendingUntilOpen = true
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.canSave).toBe(true)
    wrapper.unmount()
  })
  it('offers exactly three visit scopes and refuses a split at the start boundary', async () => {
    const wrapper = mountEditor({ ...point, validFrom: '2026-11-01T00:00:00Z' }, { visit: { start: '2026-11-01T00:00:00Z' } })
    expect(wrapper.vm.scopeOptions.map(option => option.value)).toEqual(['visit', 'fromVisit', 'version'])
    expect(wrapper.vm.scopeOptions[1].disabled).toBe(true)
    expect(wrapper.vm.scopeOptions[1].hint).toContain('Correct the existing details')
    expect(wrapper.vm.scope).toBe('visit')
    wrapper.unmount()
  })
  it('leaves Changed from empty for a past period and preserves the draft after a refreshed definition', async () => {
    const favorite = { ...point, validFrom: '2025-01-01T00:00:00Z', validUntil: '2025-02-01T00:00:00Z', initialScope: 'from' }
    const wrapper = mountEditor(favorite)
    expect(wrapper.vm.effectiveFrom).toBeNull()
    expect(wrapper.vm.canSave).toBe(false)
    wrapper.vm.effectiveFrom = '2025-01-15T12:00:00Z'
    favorite.name = 'My draft'
    await wrapper.setProps({ favoriteLocation: { ...favorite, originalDefinition: { ...favorite, name: 'Fresh name' } } })
    expect(wrapper.vm.originalName).toBe('Fresh name')
    expect(wrapper.vm.previewRows[0].before.name).toBe('Fresh name')
    expect(wrapper.vm.previewRows[1].after.name).toBe('My draft')
    wrapper.unmount()
  })
  it('edits its own pending geometry correction without consuming a second structural slot', async () => {
    const favorite = { ...point, tempId: 'update-1', pendingGeometry: true, originalDefinition: point }
    const wrapper = mountEditor(favorite, { queueMode: true })
    const store = useFavoritesStore()
    store.setFavoritePlaces({ points: [point], areas: [] })
    store.queueUpdate({ ...point, position: { latitude: 51, longitude: 31 } })
    wrapper.vm.position.latitude = 52
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.structuralPending).toBeNull()
    expect(wrapper.vm.canSave).toBe(true)
    wrapper.unmount()
  })
  it('keeps pending split bounds inside the original period and previews both definitions', async () => {
    const original = { ...point, validFrom: '2026-01-01T00:00:00Z' }
    const wrapper = mountEditor({ ...original, name: 'Draft split', tempId: 'operation-split', pendingSplit: true,
      validFrom: '2026-06-01T00:00:00Z', originalDefinition: original })
    expect(wrapper.vm.scopeOptions).toEqual([])
    expect(wrapper.vm.previewRows).toHaveLength(2)
    wrapper.vm.pendingFrom = original.validFrom
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.canSave).toBe(false)
    wrapper.unmount()
  })

  it('adopts a refreshed position for a details-only draft and preserves an explicitly moved position', async () => {
    const favorite = { ...point, name: 'My draft' }
    const wrapper = mountEditor(favorite)
    await wrapper.setProps({ favoriteLocation: { ...favorite, originalDefinition: { ...point, latitude: 51, longitude: 31 } } })
    expect(wrapper.vm.position).toEqual({ latitude: 51, longitude: 31 })
    expect(wrapper.vm.geometryChanged).toBe(false)
    wrapper.vm.position.latitude = 52
    await wrapper.setProps({ favoriteLocation: { ...favorite, originalDefinition: { ...point, latitude: 53, longitude: 33 } } })
    expect(wrapper.vm.position.latitude).toBe(52)
    expect(wrapper.vm.geometryChanged).toBe(true)
    expect(wrapper.props('favoriteLocation').name).toBe('My draft')
    wrapper.unmount()
  })

})
