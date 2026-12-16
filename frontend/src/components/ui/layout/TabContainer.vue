<template>
  <div class="gp-tab-container" :class="containerClasses">
    <!-- Custom Tab Navigation -->
    <div class="p-tabmenu p-component gp-tab-menu" :class="tabMenuClasses" v-if="tabs && tabs.length > 0">
      <div class="p-tabmenu-tablist" role="tablist" :aria-label="$t('ui.tabContainer.navigation')">
        <button
          v-for="(tab, index) in tabs" 
          :key="tab.key || index"
          class="p-tabmenu-item"
          :class="{ 'p-tabmenu-item-active': index === activeIndex }"
          type="button"
          role="tab"
          :id="`${tabId}-${index}`"
          :aria-controls="`${tabId}-panel`"
          :aria-selected="index === activeIndex"
          :tabindex="index === focusedIndex ? 0 : -1"
          @focus="focusedIndex = index"
          @keydown="handleTabKeydown($event, index)"
          @click="handleTabClick(index)"
        >
          <span class="p-tabmenu-item-link">
            <i v-if="tab.icon" :class="['p-tabmenu-item-icon', tab.icon]"></i>
            <span class="p-tabmenu-item-label">{{ tab.label }}</span>
            <Badge v-if="tab.badge" :value="tab.badge" :severity="tab.badgeType || 'info'" class="p-tabmenu-item-badge"></Badge>
          </span>
        </button>
      </div>
    </div>
    <div class="gp-tab-content" :class="contentClasses" role="tabpanel" :id="`${tabId}-panel`" :aria-labelledby="`${tabId}-${activeIndex}`">
      <slot />
    </div>
  </div>
</template>

<script setup>
import { computed, ref, watch, useId } from 'vue'
import Badge from 'primevue/badge'

const props = defineProps({
  tabs: {
    type: Array,
    required: true
  },
  activeIndex: {
    type: Number,
    default: 0
  },
  variant: {
    type: String,
    default: 'default',
    validator: (value) => ['default', 'compact', 'minimal'].includes(value)
  },
  padding: {
    type: String,
    default: 'default',
    validator: (value) => ['none', 'small', 'default', 'large'].includes(value)
  },
  fullHeight: {
    type: Boolean,
    default: false
  },
  equalWidth: {
    type: Boolean,
    default: false
  }
})

const emit = defineEmits(['tab-change'])
const tabId = useId()
const focusedIndex = ref(props.activeIndex)
watch(() => props.activeIndex, index => { focusedIndex.value = index })

const handleTabKeydown = (event, index) => {
  if (event.key === 'Enter' || event.key === ' ') {
    event.preventDefault()
    handleTabClick(index)
    return
  }
  const offsets = { ArrowRight: 1, ArrowLeft: -1, Home: -index, End: props.tabs.length - 1 - index }
  if (!(event.key in offsets)) return
  event.preventDefault()
  focusedIndex.value = (index + offsets[event.key] + props.tabs.length) % props.tabs.length
  event.currentTarget.parentElement.querySelectorAll('[role="tab"]')[focusedIndex.value]?.focus()
}

const containerClasses = computed(() => ({
  [`gp-tab-container--${props.variant}`]: props.variant !== 'default',
  [`gp-tab-container--padding-${props.padding}`]: props.padding !== 'default',
  'gp-tab-container--full-height': props.fullHeight
}))

const tabMenuClasses = computed(() => ({
  [`gp-tab-menu--${props.variant}`]: props.variant !== 'default',
  'gp-tab-menu--equal-width': props.equalWidth,
}))

const contentClasses = computed(() => ({
  [`gp-tab-content--padding-${props.padding}`]: props.padding !== 'default',
  'gp-tab-content--full-height': props.fullHeight
}))

const handleTabClick = (index) => {
  emit('tab-change', { index })
}
</script>

<style scoped>
/* Base Tab Container */
.gp-tab-container {
  display: flex;
  flex-direction: column;
  height: 100%;
  width: 100%;
  box-sizing: border-box;
  min-width: 0;
}

/* Tab Content */
.gp-tab-content {
  flex: 1;
  /* Explicit width prevents any child (e.g. SettingCard) from pushing the container wider */
  width: 100%;
  box-sizing: border-box;
  min-width: 0;
  padding: var(--gp-spacing-xl) 0;
  overflow: visible;
  background: var(--gp-surface-card);
  border: 1px solid var(--gp-border);
  border-top: none;
  border-radius: 0 0 var(--gp-radius-large) var(--gp-radius-large);
}

/* Ensure every direct child (tab card) fills width and can't exceed it */
.gp-tab-content > * {
  width: 100%;
  max-width: 100%;
  box-sizing: border-box;
  min-width: 0;
}

/* Padding Variants */
.gp-tab-content--padding-none {
  padding: 0;
}

.gp-tab-content--padding-small {
  padding: var(--gp-spacing-md);
}

.gp-tab-content--padding-large {
  padding: var(--gp-spacing-xxl, 2rem);
}

/* Full Height */
.gp-tab-container--full-height {
  height: 100vh;
}

.gp-tab-content--full-height {
  height: 100%;
  overflow: hidden;
}

/* Container Variants */
.gp-tab-container--compact .gp-tab-content {
  padding: var(--gp-spacing-lg);
}

.gp-tab-container--minimal .gp-tab-content {
  padding: var(--gp-spacing-md);
}

/* Responsive */
@media (max-width: 768px), (max-height: 520px) and (pointer: coarse) {
  .gp-tab-content {
    padding: var(--gp-spacing-md) 0;
    border-radius: 0;
  }

  .gp-tab-content--padding-large {
    padding: var(--gp-spacing-lg) 0;
  }
}

@media (max-width: 480px) {
  .gp-tab-content {
    padding: var(--gp-spacing-sm) 0;
    border-left: none;
    border-right: none;
  }

  .gp-tab-content--padding-small {
    padding: var(--gp-spacing-xs) 0;
  }
}
</style>

<style>
/* Global Tab Menu Styling */
.gp-tab-menu {
  border: 1px solid var(--gp-border);
  border-bottom: 1px solid var(--gp-border);
  background: var(--gp-surface-card);
  flex-shrink: 0;
  width: 100%;
  max-width: 100%;
  margin: 0;
  padding: 0;
  box-sizing: border-box;
  border-radius: var(--gp-radius-large) var(--gp-radius-large) 0 0;
}

.gp-tab-menu .p-tabmenu-tablist {
  background: transparent;
  border: none;
  padding: 0 var(--gp-spacing-xl);
  display: flex;
  gap: var(--gp-spacing-sm);
  width: 100%;
  max-width: 100%;
  overflow: hidden;
}

.gp-tab-menu .p-tabmenu-item {
  padding: 0;
  border: 0;
  background: transparent;
  font: inherit;
  cursor: pointer;
  margin: 0;
  flex-shrink: 0;
}

.gp-tab-menu .p-tabmenu-item .p-tabmenu-item-link {
  background-color: var(--gp-surface-muted);
  border-radius: var(--gp-radius-medium) var(--gp-radius-medium) 0 0;
  padding: var(--gp-spacing-sm) var(--gp-spacing-lg);
  transition: all 0.2s cubic-bezier(0.25, 0.8, 0.25, 1);
  border: 1px solid var(--gp-border);
  border-bottom: none;
  color: var(--gp-text-secondary);
  font-weight: 500;
  font-size: 0.875rem;
  position: relative;
  top: 1px;
  white-space: nowrap;
  display: flex;
  align-items: center;
  box-sizing: border-box;
}

/* Equal-width variant: tabs fill the full tab bar width evenly */
.gp-tab-menu--equal-width .p-tabmenu-tablist {
  padding: 0;
  gap: 2px;
}

.gp-tab-menu--equal-width .p-tabmenu-item {
  flex: 1;
}

.gp-tab-menu--equal-width .p-tabmenu-item .p-tabmenu-item-link {
  width: 100%;
  justify-content: center;
}

/* Outer corners match container border-radius for equal-width tabs */
.gp-tab-menu--equal-width .p-tabmenu-item:first-child .p-tabmenu-item-link {
  border-top-left-radius: var(--gp-radius-large);
}

.gp-tab-menu--equal-width .p-tabmenu-item:last-child .p-tabmenu-item-link {
  border-top-right-radius: var(--gp-radius-large);
}

.gp-tab-menu .p-tabmenu-item:not(.p-tabmenu-item-active) .p-tabmenu-item-link:hover {
  background-color: var(--gp-surface-card);
  border-color: var(--gp-border-medium);
  color: var(--gp-primary);
}

.gp-tab-menu .p-tabmenu-item.p-tabmenu-item-active .p-tabmenu-item-link {
  background-color: var(--gp-primary);
  color: white;
  font-weight: 600;
  border-color: var(--gp-primary);
  box-shadow: var(--gp-shadow-button);
  z-index: 1;
}

.gp-tab-menu .p-tabmenu-item.p-tabmenu-item-active .p-tabmenu-item-link .p-tabmenu-item-icon {
  color: white;
}

.gp-tab-menu .p-tabmenu-item.p-tabmenu-item-active .p-tabmenu-item-link:hover {
  background-color: var(--gp-primary-dark);
  border-color: var(--gp-primary-dark);
}

.gp-tab-menu .p-tabmenu-item.p-tabmenu-item-active .p-tabmenu-item-link:hover .p-tabmenu-item-icon {
  color: white;
}

.gp-tab-menu .p-tabmenu-item[data-p-disabled="true"] .p-tabmenu-item-link {
  opacity: 0.6;
  background-color: var(--gp-surface-emphasis);
  color: var(--gp-text-muted);
  cursor: not-allowed;
  border-color: var(--gp-border);
}

.gp-tab-menu .p-tabmenu-item-icon {
  margin-right: var(--gp-spacing-sm);
  font-size: 0.875rem;
}

.p-tabmenu-item-badge {
  margin-left: var(--gp-spacing-sm);
}

.p-tabmenu-tablist {
  border-radius: var(--gp-radius-large) var(--gp-radius-large) 0 0;
}

/* Compact Variant */
.gp-tab-menu--compact .p-tabmenu-tablist {
  padding: 0 var(--gp-spacing-lg);
}

.gp-tab-menu--compact .p-tabmenu-item .p-tabmenu-item-link {
  padding: var(--gp-spacing-sm) var(--gp-spacing-md);
  font-size: 0.8rem;
}

.gp-tab-menu--compact .p-tabmenu-item-icon {
  font-size: 0.8rem;
}

/* Minimal Variant */
.gp-tab-menu--minimal {
  border-bottom: 1px solid var(--gp-border-subtle);
}

.gp-tab-menu--minimal .p-tabmenu-tablist {
  padding: 0 var(--gp-spacing-md);
}

.gp-tab-menu--minimal .p-tabmenu-item .p-tabmenu-item-link {
  background: transparent;
  border: none;
  border-radius: 0;
  border-bottom: 2px solid transparent;
  color: var(--gp-text-secondary);
}

.gp-tab-menu--minimal .p-tabmenu-item:not(.p-tabmenu-item-active) .p-tabmenu-item-link:hover {
  background: var(--gp-surface-muted);
  border-bottom-color: var(--gp-primary-light);
}

.gp-tab-menu--minimal .p-tabmenu-item.p-tabmenu-item-active .p-tabmenu-item-link {
  background: transparent;
  color: var(--gp-primary);
  border-bottom-color: var(--gp-primary);
  font-weight: 600;
  box-shadow: none;
}

/* Responsive */
/* Tablet and mobile */
@media (max-width: 1024px) {
  .gp-tab-menu .p-tabmenu-tablist {
    padding: 0 var(--gp-spacing-md);
    flex-wrap: nowrap;
    gap: var(--gp-spacing-xs);
    align-items: center;
    overflow-x: auto;
    -webkit-overflow-scrolling: touch;
    scrollbar-width: none;
  }

  .gp-tab-menu .p-tabmenu-tablist::-webkit-scrollbar {
    display: none;
  }

  .gp-tab-menu .p-tabmenu-item {
    flex-shrink: 0;
    margin-bottom: 0;
  }

  .gp-tab-menu .p-tabmenu-item .p-tabmenu-item-link {
    white-space: nowrap;
    min-width: auto;
    padding: var(--gp-spacing-sm) var(--gp-spacing-md);
  }

  /* Equal-width: no scroll needed, tabs fill evenly */
  .gp-tab-menu--equal-width .p-tabmenu-tablist {
    overflow-x: hidden;
    padding: 0;
    gap: 2px;
  }

  .gp-tab-menu--equal-width .p-tabmenu-item {
    flex: 1;
  }
}

@media (max-width: 768px), (max-height: 520px) and (pointer: coarse) {
  .gp-tab-menu .p-tabmenu-tablist {
    padding: 0 var(--gp-spacing-md);
    gap: 0.25rem;
  }

  .gp-tab-menu--equal-width .p-tabmenu-tablist {
    padding: 0;
    gap: 1px;
  }

  .gp-tab-menu .p-tabmenu-item .p-tabmenu-item-link {
    padding: 0.5rem 0.75rem;
    font-size: 0.8rem;
  }

  .gp-tab-menu .p-tabmenu-item-icon {
    font-size: 0.8rem;
    margin-right: 0.25rem;
  }
}

@media (max-height: 520px) and (pointer: coarse) {
  .gp-tab-menu .p-tabmenu-tablist {
    padding: 0 0.5rem;
    gap: 0.25rem;
    overflow-x: auto;
    -webkit-overflow-scrolling: touch;
    scrollbar-width: none;
  }

  .gp-tab-menu .p-tabmenu-tablist::-webkit-scrollbar {
    display: none;
  }

  .gp-tab-menu .p-tabmenu-item .p-tabmenu-item-link {
    min-height: 36px;
    padding: 0.45rem 0.65rem;
    font-size: 0.76rem;
  }

  .gp-tab-menu .p-tabmenu-item-icon {
    font-size: 0.76rem;
    margin-right: 0.25rem;
  }
}

@media (max-width: 480px) {
  .gp-tab-menu {
    border-radius: 0;
    border-left: none;
    border-right: none;
  }

  .gp-tab-menu .p-tabmenu-tablist {
    padding: 0 0.5rem;
    gap: 0.25rem;
  }

  .gp-tab-menu--equal-width .p-tabmenu-tablist {
    padding: 0;
    gap: 1px;
  }

  /* Equal-width: reset outer corners since container has no border-radius at mobile */
  .gp-tab-menu--equal-width .p-tabmenu-item:first-child .p-tabmenu-item-link {
    border-top-left-radius: var(--gp-radius-medium);
  }

  .gp-tab-menu--equal-width .p-tabmenu-item:last-child .p-tabmenu-item-link {
    border-top-right-radius: var(--gp-radius-medium);
  }

  .gp-tab-menu .p-tabmenu-item .p-tabmenu-item-link {
    padding: 0.5rem 0.625rem;
    font-size: 0.75rem;
    white-space: nowrap;
    min-height: 40px;
    display: flex;
    align-items: center;
  }

  .gp-tab-menu .p-tabmenu-item-icon {
    font-size: 0.75rem;
    margin-right: 0.25rem;
  }

  .gp-tab-menu .p-tabmenu-item-label {
    font-size: 0.75rem;
  }
}

/* Animations */
.gp-tab-menu .p-tabmenu-item .p-tabmenu-item-link {
  transition: all 0.2s cubic-bezier(0.25, 0.8, 0.25, 1);
}

/* Focus states */
.gp-tab-menu .p-tabmenu-item:focus-visible {
  outline: 2px solid var(--gp-primary);
  outline-offset: -3px;
}
@media (max-width: 768px), (max-height: 520px) and (pointer: coarse) {
  .gp-tab-menu .p-tabmenu-item .p-tabmenu-item-link { min-height: 44px; }
}
</style>
