<template>
  <div class="handoff-page">
    <main class="handoff-card">
      <h1>{{ title }}</h1>
      <slot />
    </main>
  </div>
</template>

<script setup>
/** Frame of the two standalone pages that hand over to the phone app. */
defineProps({
  title: { type: String, required: true }
})
</script>

<style scoped>
.handoff-page {
  min-height: 100vh;
  min-height: 100dvh;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: var(--gp-spacing-lg);
  background: var(--gp-surface-muted);
}

.handoff-card {
  display: flex;
  flex-direction: column;
  gap: 1rem;
  width: 100%;
  max-width: 420px;
  padding: var(--gp-spacing-xxl);
  border-radius: var(--gp-radius-large);
  border: 1px solid var(--gp-border);
  background: var(--gp-surface-card);
  box-shadow: var(--gp-shadow-card);
  text-align: center;
  color: var(--gp-text-secondary);
}

.handoff-card h1 {
  margin: 0;
  color: var(--gp-text-primary);
  font-size: 1.5rem;
}

.handoff-card :slotted(p) {
  margin: 0;
  line-height: 1.5;
  overflow-wrap: anywhere;
}

.handoff-card :slotted(a.p-button) {
  justify-content: center;
  text-decoration: none;
}

.handoff-card :slotted(small a) {
  color: var(--gp-primary);
  font-weight: 600;
}
</style>
