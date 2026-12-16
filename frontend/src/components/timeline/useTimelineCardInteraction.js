import { computed } from 'vue'
import { useHighlightStore } from '@/stores/highlight'

export const isNestedCardControl = event => {
  const control = event?.target?.closest?.('button, a, input, textarea, select, [role="button"], [role="menuitem"]')
  return !!control && control !== event.currentTarget
}

export function useTimelineCardInteraction(item, select) {
  const highlightStore = useHighlightStore()
  const isSelected = computed(() => highlightStore.isItemHighlighted(item.value))
  const handleCardKeydown = event => {
    if (event.target !== event.currentTarget || !['Enter', ' '].includes(event.key)) return
    event.preventDefault()
    select(event)
  }
  return { isSelected, handleCardKeydown }
}
