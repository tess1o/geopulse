import { mount } from '@vue/test-utils'
import { expect, it } from 'vitest'
import AddFavoriteDialog from './AddFavoriteDialog.vue'

it('creates a historical favorite with an unbounded start and exclusive end', async () => {
  const wrapper = mount(AddFavoriteDialog, { props: { visible: true, initialName: 'Old cafe' }, global: { stubs: {
    Dialog: { template: '<section><slot/><slot name="footer"/></section>' }, InputText: true,
    Button: true, RadioButton: true, FavoriteDateTimeInput: true
  } } })
  wrapper.vm.applies = 'until'
  await wrapper.vm.$nextTick()
  expect(wrapper.vm.canSave).toBe(false)
  wrapper.vm.validUntil = '2026-06-01T00:00:00Z'
  await wrapper.vm.$nextTick()
  expect(wrapper.vm.canSave).toBe(true)
  wrapper.vm.onSaveButton()
  expect(wrapper.emitted('add-to-favorites')).toEqual([['Old cafe', {
    validFrom: null, validUntil: '2026-06-01T00:00:00Z'
  }]])
  wrapper.unmount()
})
