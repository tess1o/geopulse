import { mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import TimelineLocationEditDialogs from './TimelineLocationEditDialogs.vue'

vi.mock('@/components/dialogs/EditFavoriteDialog.vue', () => ({ default: { name: 'EditFavoriteDialog', template: '<div/>' } }))
vi.mock('@/components/dialogs/GeocodingEditDialog.vue', () => ({ default: { name: 'GeocodingEditDialog', template: '<div/>' } }))
vi.mock('@/components/dialogs/TimelineRegenerationModal.vue', () => ({ default: { name: 'TimelineRegenerationModal', template: '<div/>' } }))
vi.mock('@/components/favorites/FavoriteHistoryDialog.vue', () => ({ default: {
  name: 'FavoriteHistoryDialog', props: ['visible', 'historyId', 'focusVersionId', 'initialAction'], template: '<div/>'
} }))

const mountDialogs = () => mount(TimelineLocationEditDialogs, { global: { stubs: {
  EditFavoriteDialog: true, FavoriteHistoryDialog: true, GeocodingEditDialog: true, TimelineRegenerationModal: true
} } })
it('opens map removal on the selected period with the shared history removal workflow', async () => {
  const wrapper = mountDialogs()
  wrapper.vm.openHistory({ id: 7, historyId: 'place' }, 'delete')
  await wrapper.vm.$nextTick()
  expect(wrapper.findComponent({ name: 'FavoriteHistoryDialog' }).props()).toMatchObject({
    visible: true, historyId: 'place', focusVersionId: 7, initialAction: 'delete'
  })
  expect(wrapper.emitted('close-favorite')).toHaveLength(1)
  wrapper.unmount()
})
it('clears the deletion action when history is opened normally afterwards', async () => {
  const wrapper = mountDialogs()
  wrapper.vm.openHistory({ id: 7, historyId: 'place' }, 'delete')
  wrapper.vm.openHistory({ id: 8, historyId: 'place' })
  await wrapper.vm.$nextTick()
  expect(wrapper.findComponent({ name: 'FavoriteHistoryDialog' }).props('initialAction')).toBeNull()
  wrapper.unmount()
})
