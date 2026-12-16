import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { PrimeVueConfirmSymbol } from 'primevue/useconfirm'
import PrimeVue from 'primevue/config'
import ConfirmDialog from 'primevue/confirmdialog'
import ConfirmationEventBus from 'primevue/confirmationeventbus'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import FavoriteHistoryDialog from './FavoriteHistoryDialog.vue'
import { useFavoritesStore } from '@/stores/favorites'
import apiService from '@/utils/apiService'
vi.mock('@/utils/apiService', () => ({ default: { get: vi.fn(), post: vi.fn(), delete: vi.fn() } }))
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: vi.fn() }) }))
vi.mock('@/composables/useTimelineRegeneration', () => ({ useTimelineRegeneration: () => ({ trackExistingTimelineJob: vi.fn() }) }))
const at = day => `2026-11-${String(day).padStart(2, '0')}T00:00:00Z`
const rows = [
  { id: 1, type: 'POINT', name: 'Dark Horse', latitude: 50, longitude: 30, validFrom: null, validUntil: at(10), status: 'PAST' },
  { id: 2, type: 'POINT', name: 'Vanilla', latitude: 50, longitude: 30, validFrom: at(10), validUntil: at(12), status: 'PAST' },
  { id: 3, type: 'POINT', name: 'Next', latitude: 50, longitude: 30, validFrom: at(12), validUntil: null, status: 'ACTIVE' }
]
const button = { props: ['label', 'disabled'], template: '<button :disabled="disabled"><slot/>{{ label }}</button>' }
let store, confirm, pinia
beforeEach(() => {
  vi.resetAllMocks()
  pinia = createPinia(); setActivePinia(pinia); store = useFavoritesStore()
  confirm = vi.fn()
  apiService.get.mockResolvedValue({ id: 'h', revision: 2, versions: structuredClone(rows) })
})
const open = async (queueMode = false) => {
  const wrapper = mount(FavoriteHistoryDialog, { props: { visible: true, historyId: 'h', focusVersionId: 2, queueMode },
    global: { plugins: [pinia], provide: { [PrimeVueConfirmSymbol]: { require: confirm } },
      stubs: { Dialog: { template: '<section><slot/><slot name="footer"/></section>' }, Button: button, Tag: true, Message: { template: '<p><slot/></p>' },
        Checkbox: true, RadioButton: true, FavoriteDateTimeInput: true, TimelineRegenerationModal: true } } })
  await flushPromises()
  return wrapper
}
describe('shared favorite history workflows', () => {
  it('keeps an unchanged history read local without replacing the favorites arrays', async () => {
    store.setFavoritePlaces({ points: rows.map(row => ({ ...row, historyId: 'h', historyRevision: 2 })) })
    const points = store.favoritePlaces.points
    const wrapper = await open()
    expect(wrapper.vm.history.versions).toHaveLength(3)
    expect(store.favoritePlaces.points).toBe(points)
    wrapper.unmount()
  })
  it.each(['revision', 'content'])('refreshes cached favorites when the fetched %s differs', async change => {
    store.setFavoritePlaces({ points: rows.map(row => ({ ...row, historyId: 'h', historyRevision: 2 })) })
    apiService.get.mockResolvedValue({ id: 'h', revision: change === 'revision' ? 3 : 2,
      versions: rows.map(row => ({ ...row, name: change === 'content' ? 'Updated ' + row.name : row.name })) })
    const wrapper = await open()
    expect(store.getFavoriteById(1)).toMatchObject(change === 'revision'
      ? { historyRevision: 3 } : { name: 'Updated Dark Horse' })
    wrapper.unmount()
  })
  it('keeps a second confirmation visible after discarding a dirty form before single-period removal', async () => {
    apiService.get.mockResolvedValue({ id: 'h', revision: 2, versions: [rows[0]] })
    const wrapper = mount({ components: { FavoriteHistoryDialog, ConfirmDialog },
      template: '<FavoriteHistoryDialog visible history-id="h"/><ConfirmDialog/>' }, {
      global: { plugins: [pinia, PrimeVue],
        provide: { [PrimeVueConfirmSymbol]: { require: options => ConfirmationEventBus.emit('confirm', options) } },
        stubs: { FavoriteDateTimeInput: true, TimelineRegenerationModal: true } }
    })
    await flushPromises()
    const history = wrapper.findComponent(FavoriteHistoryDialog)
    history.vm.start('period', rows[0])
    history.vm.form.validUntil = at(9)
    history.vm.start('delete', rows[0])
    await flushPromises()
    const confirmation = wrapper.findComponent(ConfirmDialog)
    expect(confirmation.vm.confirmation.message).toContain('Discard the unsaved')
    confirmation.vm.accept()
    await flushPromises()
    expect(confirmation.vm.visible).toBe(true)
    expect(confirmation.vm.confirmation.message).toContain('Delete Dark Horse?')
    wrapper.unmount()
  })
  it('offers a change from a date and a correction per period, both in the same persisted editor', async () => {
    const wrapper = await open()
    const labels = wrapper.findAll('button').map(button => button.text())
    expect(labels.filter(text => text === 'Change from a date')).toHaveLength(3)
    expect(labels.filter(text => text === 'Correct the details')).toHaveLength(3)
    expect(wrapper.text()).not.toMatch(/Link an existing|Move change date|Undo change|End without/)
    wrapper.vm.start('edit', rows[1])
    expect(wrapper.emitted('edit')[0][0]).toMatchObject({ id: 2, historyId: 'h', historyRevision: 2 })
    expect(wrapper.emitted('edit')[0][0].initialScope).toBeUndefined()
    wrapper.vm.start('split', rows[1])
    expect(wrapper.emitted('edit')[1][0]).toMatchObject({ id: 2, historyId: 'h', historyRevision: 2, initialScope: 'from' })
    wrapper.unmount()
  })
  it('explains the start-of-day end only while an end date is set', async () => {
    const wrapper = await open()
    wrapper.vm.start('period', rows[2])
    await wrapper.vm.$nextTick()
    expect(wrapper.text()).not.toContain('Without a time, this stops')
    wrapper.vm.form.untilOpen = false
    await wrapper.vm.$nextTick()
    expect(wrapper.text()).toContain('Without a time, this stops')
    wrapper.unmount()
  })
  it('queues a two-bound move as one logical preview and three final-state PERIODs', async () => {
    const wrapper = await open(true)
    wrapper.vm.start('period', rows[1])
    wrapper.vm.form.validFrom = at(13); wrapper.vm.form.validUntil = at(14)
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.canSubmit).toBe(true)
    expect(wrapper.vm.previewRows).toHaveLength(3)
    await wrapper.vm.submit()
    expect(store.pendingOperations).toHaveLength(1)
    expect(store.pendingOperations[0].operations).toHaveLength(3)
    expect(store.pendingOperations[0].preview).toHaveLength(3)
    expect(wrapper.text()).toContain('Remove from pending')
    expect(wrapper.findAll('button').filter(button => button.text() === 'Edit dates').every(button => button.attributes('disabled') !== undefined)).toBe(true)
    wrapper.unmount()
  })
  it('keeps a dirty dates form and queued work when close is declined', async () => {
    const wrapper = await open(true)
    wrapper.vm.start('period', rows[1]); wrapper.vm.form.validFrom = at(11)
    wrapper.vm.close()
    expect(confirm).toHaveBeenCalledOnce()
    expect(wrapper.emitted('close')).toBeUndefined()
    expect(wrapper.vm.form.validFrom).toBe(at(11))
    confirm.mock.calls[0][0].accept()
    await flushPromises()
    expect(wrapper.emitted('close')).toHaveLength(1)
    wrapper.unmount()
  })
  it('uses final-state batch results without refreshing after commit', async () => {
    const wrapper = await open()
    wrapper.vm.start('period', rows[1]); wrapper.vm.form.validFrom = at(11)
    apiService.post.mockResolvedValue({ queued: true, histories: [{ id: 'h', revision: 3, versions: rows.map(row =>
      row.id === 1 ? { ...row, validUntil: at(11) } : row.id === 2 ? { ...row, validFrom: at(11) } : row) }] })
    await wrapper.vm.submit()
    expect(apiService.post).toHaveBeenCalledWith('/favorites/bulk-apply', expect.objectContaining({ historyRevisions: { h: 2 } }))
    expect(apiService.get).toHaveBeenCalledTimes(1)
    expect(store.getFavoriteById(2).validFrom).toBe(at(11))
    expect(wrapper.vm.form).toBeNull()
    wrapper.vm.start('edit', wrapper.vm.history.versions[1])
    expect(wrapper.emitted('edit')[0][0].historyRevision).toBe(3)
    wrapper.unmount()
  })
  it('preserves a conflicted draft and rebuilds its preview from the refreshed history', async () => {
    const wrapper = await open()
    wrapper.vm.start('period', rows[1]); wrapper.vm.form.validFrom = at(11)
    apiService.post.mockRejectedValue({ isApiError: true, code: 'FAVORITE_HISTORY_CHANGED', parameters: { historyId: 'h' } })
    apiService.get.mockResolvedValue({ id: 'h', revision: 4, versions: rows.map(row => ({ ...row, name: 'Refreshed ' + row.name })) })
    await wrapper.vm.submit()
    expect(wrapper.vm.form.validFrom).toBe(at(11))
    expect(wrapper.vm.history.revision).toBe(4)
    expect(wrapper.vm.previewRows[0].before.name).toBe('Refreshed Vanilla')
    expect(wrapper.vm.actionError).toContain('Your edit is kept')
    wrapper.unmount()
  })
  it('defaults removal to this period and requires explicit consent to drop its pending details', async () => {
    const wrapper = await open(true)
    store.queueUpdate({ ...store.getFavoriteById(2), name: 'Typo correction' })
    wrapper.vm.start('delete', rows[1])
    expect(wrapper.vm.form).toBeNull()
    expect(confirm.mock.calls[0][0].message).toContain('Drop the pending')
    confirm.mock.calls[0][0].accept()
    await flushPromises()
    expect(wrapper.vm.form.extend).toBe(false)
    await wrapper.vm.$nextTick()
    expect(wrapper.text()).toContain('even outside these dates')
    await wrapper.vm.submit()
    expect(store.pendingUpdates[2]).toBeUndefined()
    expect(store.pendingDeletes[2]).toBeDefined()
    expect(() => store.queueUpdate({ ...rows[1], name: 'Changed' })).toThrow('pending removal')
    wrapper.unmount()
  })
  it('puts an overlap error under the end when the selected row overlaps a later period', async () => {
    const wrapper = await open()
    wrapper.vm.start('period', rows[1])
    wrapper.vm.form.validFrom = at(11); wrapper.vm.form.validUntil = at(13)
    apiService.post.mockRejectedValue({ isApiError: true, code: 'FAVORITE_PERIOD_CONFLICT',
      parameters: { reason: 'OVERLAP', favoriteId: 2, otherFavoriteId: 4, name: 'Vanilla', otherName: 'Later' } })
    await wrapper.vm.submit()
    expect(wrapper.vm.serverField).toBe('validUntil')
    expect(wrapper.vm.fieldError('validUntil')).toContain('would apply at the same time')
    wrapper.unmount()
  })

  it.each(['validFrom', 'validUntil'])('keeps an incomplete %s distinct from an explicit open bound', async field => {
    const wrapper = await open()
    wrapper.vm.start('period', rows[1])
    wrapper.vm.form[field] = null
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.sharedInPreview(field)).toBe(false)
    expect(wrapper.vm.plan.errors).toEqual({})
    expect(wrapper.vm.previewRows).toEqual([])
    expect(wrapper.vm.canSubmit).toBe(false)
    expect(wrapper.text()).not.toContain('shares this date')
    wrapper.vm.form[field === 'validFrom' ? 'fromOpen' : 'untilOpen'] = true
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.plan.errors[field].key).toBe('sharedClear')
    wrapper.unmount()
  })
  it('offers resume after a bounded future period when time is unoccupied', async () => {
    const wrapper = await open()
    const scheduled = { ...rows[2], validUntil: '2099-02-01T00:00:00Z' }
    wrapper.vm.history = { id: 'h', revision: 2, versions: [scheduled] }
    expect(wrapper.vm.canResume(scheduled)).toBe(true)
    wrapper.vm.history.versions.push({ ...rows[0], id: 4, validFrom: scheduled.validUntil, validUntil: null })
    expect(wrapper.vm.canResume(scheduled)).toBe(false)
    wrapper.unmount()
  })

})
