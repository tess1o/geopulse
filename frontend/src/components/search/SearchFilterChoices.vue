<template>
  <div class="search-choices" :role="multiple ? 'group' : 'radiogroup'" :aria-label="label">
    <label v-for="option in options" :key="option.value" class="search-choice" :class="{ 'search-choice--on': isOn(option.value) }">
      <input :id="`${name}-${option.value}`" v-model="model" :type="multiple ? 'checkbox' : 'radio'" :name="name"
        :value="option.value" class="sr-only" />
      <i v-if="option.icon" :class="option.icon" aria-hidden="true" />{{ option.label }}
    </label>
  </div>
</template>

<script setup>
// The choices of a search filter as compact buttons: one of them, or with `multiple` any number.
const props = defineProps({
  name: { type: String, required: true },
  label: { type: String, required: true },
  options: { type: Array, required: true },
  multiple: Boolean
})
const model = defineModel({ type: [String, Array], required: true })
const isOn = value => (props.multiple ? model.value.includes(value) : model.value === value)
</script>

<style scoped>
.search-choices {
  display: flex;
  flex-wrap: wrap;
  gap: 0.4rem;
}

.search-choice {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
  min-height: 2.25rem;
  padding: 0 0.7rem;
  border: 1px solid var(--gp-border);
  border-radius: var(--gp-radius-medium);
  color: var(--gp-text-primary);
  font-size: 0.875rem;
  white-space: nowrap;
  cursor: pointer;
}

.search-choice:hover { background: var(--gp-surface-hover); }

.search-choice--on, .search-choice--on:hover {
  border-color: var(--gp-primary-soft-border);
  background: var(--gp-primary-soft);
  color: var(--gp-primary-text);
}

.search-choice:has(:focus-visible) { outline: 2px solid var(--gp-primary); outline-offset: 1px; }

@media (max-width: 768px), (pointer: coarse) {
  .search-choice { min-height: 2.75rem; }
}
</style>
