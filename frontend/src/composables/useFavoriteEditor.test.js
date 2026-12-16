import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useFavoriteEditor } from './useFavoriteEditor'
import { useFavoritesStore } from '@/stores/favorites'

vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: vi.fn() }) }))
vi.mock('@/composables/useTimelineRegeneration', () => ({
  useTimelineRegeneration: () => ({ withTimelineRegeneration: async (action, { onSuccess }) => { await action(); onSuccess?.() } })
}))

const mountEditor = () => {
  let editor
  mount({ setup: () => { editor = useFavoriteEditor(); return () => null } })
  return editor
}

describe('favorite editor saves', () => {
  let store
  beforeEach(() => {
    setActivePinia(createPinia())
    store = useFavoritesStore()
    store.splitFavorite = vi.fn().mockResolvedValue({})
  })

  it('clears city and country of the new period instead of inheriting them when they are emptied', async () => {
    const editor = mountEditor()
    editor.openEditor({ id: 1, type: 'POINT', name: 'Old', city: 'Kyiv', country: 'Ukraine', latitude: 50, longitude: 30 })
    await editor.handleSave({ id: 1, type: 'POINT', scope: 'from', effectiveFrom: '2026-06-01T00:00:00Z',
      name: 'New', city: '', country: '', historyRevision: 2 })
    expect(store.splitFavorite).toHaveBeenCalledWith(1, expect.objectContaining({ name: 'New', city: '', country: '' }))
  })
})
