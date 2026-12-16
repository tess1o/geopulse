<template>
  <Dialog :visible="visible" :header="header" modal class="gp-dialog-lg" @update:visible="close">
    <div class="history-content">
      <p>{{ t('favoriteHistory.dialog.intro') }}</p>
      <Message v-if="queueMode" severity="info" :closable="false">{{ t('favoriteHistory.dialog.queueNotice') }}</Message>
      <Message v-if="form && !version" severity="error" :closable="false">{{ t('favoriteHistory.ux.invalidTarget') }}</Message>
      <Message v-if="loadError" severity="error" :closable="false">{{ loadError }}</Message>
      <section v-if="pending" ref="pendingCard" tabindex="-1" class="pending-card">
        <strong>{{ t('favoriteHistory.dialog.pending') }}</strong>
        <FavoriteChangePreview :rows="pending.preview" :message="pending.label"/>
        <p v-if="pending.invalid" role="alert">{{ t(pending.invalidReason || 'favoriteHistory.ux.invalidTarget') }}</p>
        <Button :label="t('favoriteHistory.ux.removePending')" text @click="store.removeFromPending(pending.tempId)"/>
        <Button v-if="pending.type === 'SPLIT' || (pending.operation === 'update' && pending.structural)"
                :label="t('favoriteHistory.ux.editPending')" text @click="emit('edit-pending', pending.tempId)"/>
      </section>
      <ol v-if="history" ref="historyList" class="history-list" :aria-label="t('favoriteHistory.dialog.versionsLabel')">
        <template v-for="entry in entries" :key="entry.key">
          <li v-if="entry.gap" class="history-gap">{{ t('favoriteHistory.dialog.gap', { from: formatBound(entry.gap.from), until: formatBound(entry.gap.until) }) }}</li>
          <li v-else class="history-version" :class="{ focused: entry.version.id === focusedId }">
            <div class="version-header"><strong>{{ entry.version.name }}</strong> · {{ periodText(entry.version) }}
              <Tag :value="t(`favoriteHistory.statusName.${entry.version.status}`)" :severity="statusSeverity(entry.version.status)"/>
            </div>
            <div class="version-actions">
              <Button :label="t('favoriteHistory.actions.split')" icon="pi pi-calendar-plus" size="small"
                      :disabled="Boolean(pending) || (queueMode && store.removalPending(entry.version.id))" @click="start('split', entry.version)"/>
              <Button :label="t('favoriteHistory.actions.correct')" icon="pi pi-pencil" outlined size="small"
                      :disabled="queueMode && store.removalPending(entry.version.id)" @click="start('edit', entry.version)"/>
              <Button :label="t('favoriteHistory.actions.period')" icon="pi pi-calendar" outlined size="small"
                      :disabled="Boolean(pending)" @click="start('period', entry.version)"/>
              <Button :label="t('favoriteHistory.ux.more')" icon="pi pi-ellipsis-h" text size="small" :aria-expanded="moreId === entry.version.id"
                      @click="moreId = moreId === entry.version.id ? null : entry.version.id"/>
            </div>
            <div v-if="moreId === entry.version.id" class="version-actions">
              <Button v-if="canResume(entry.version)" :label="t('favoriteHistory.actions.resume')" text :disabled="Boolean(pending)" @click="start('resume', entry.version)"/>
              <Button :label="t('favoriteHistory.actions.delete')" text severity="danger" :disabled="Boolean(pending)" @click="start('delete', entry.version)"/>
            </div>
            <div v-if="form?.versionId === entry.version.id" class="action-panel">
              <h4>{{ form.action === 'delete' ? t('favoriteHistory.ux.removeTitle', { name: entry.version.name, period: periodText(entry.version) }) : t(`favoriteHistory.actions.${form.action}`) }}</h4>
              <template v-if="form.action === 'period'">
                <template v-for="side in sides" :key="side.field">
                  <label class="field-label" :for="'history-' + side.field">{{ t(`favoriteHistory.ux.${side.field}`) }}</label>
                  <div class="bound-row"><Checkbox :inputId="'open-' + side.field" v-model="form[side.open]" binary/>
                    <label :for="'open-' + side.field">{{ t(`favoriteHistory.fields.${side.open === 'fromOpen' ? 'noStart' : 'noEnd'}`) }}</label></div>
                  <FavoriteDateTimeInput v-if="!form[side.open]" :id="'history-' + side.field" v-model="form[side.field]" :end="side.field === 'validUntil'" allowNow :invalid="Boolean(fieldError(side.field))"/>
                  <small v-if="side.field === 'validUntil' && !form.untilOpen">{{ t('favoriteHistory.ux.endExclusive') }}</small>
                  <small v-if="sharedInPreview(side.field)">{{ t(`favoriteHistory.ux.${side.field === 'validFrom' ? 'takesOver' : 'handsOver'}`, { name: neighbor(side.field).name }) }}</small>
                  <fieldset v-if="shrinks(side.field)">
                    <div v-for="move in [true, false]" :key="String(move)" class="bound-row">
                      <RadioButton :inputId="side.field + '-' + move" v-model="form[side.move]" :name="side.field" :value="move"/>
                      <label :for="side.field + '-' + move">{{ move ? t(`favoriteHistory.ux.${side.field === 'validFrom' ? 'moveEnd' : 'moveStart'}`, { name: neighbor(side.field).name }) : t('favoriteHistory.ux.leaveGap') }}</label>
                    </div>
                  </fieldset>
                  <small v-if="fieldError(side.field)" class="field-error" role="alert">{{ fieldError(side.field) }}</small>
                </template>
              </template>
              <template v-else-if="form.action === 'resume'">
                <label for="history-resume">{{ t('favoriteHistory.fields.at.resume') }}</label>
                <FavoriteDateTimeInput id="history-resume" v-model="form.at" :min="entry.version.validUntil" allowNow/>
              </template>
              <template v-else>
                <p>{{ t('favoriteHistory.ux.removeBody', { name: entry.version.name }) }}</p>
                <fieldset v-if="previous">
                  <div v-for="extend in [false, true]" :key="String(extend)" class="bound-row">
                    <RadioButton :inputId="'remove-' + extend" v-model="form.extend" name="remove-period" :value="extend"/>
                    <label :for="'remove-' + extend">{{ extend ? t('favoriteHistory.ux.usePrevious', { name: previous.name }) : t('favoriteHistory.ux.removeOnly') }}</label>
                  </div>
                </fieldset>
              </template>
              <FavoriteChangePreview :rows="previewRows" :message="previewMessage"/>
              <Message v-if="actionError" severity="error" :closable="false">{{ actionError }}</Message>
              <div class="action-buttons">
                <Button :label="t(queueMode ? 'favoriteHistory.ux.cancelEdit' : 'common.cancel')" outlined @click="cancel"/>
                <Button :label="t(queueMode ? 'favoriteHistory.dialog.queue' : 'favoriteHistory.submit.' + form.action)" :disabled="!canSubmit" :loading="saving" @click="submit"/>
              </div>
            </div>
          </li>
        </template>
      </ol>
    </div>
    <template #footer><Button :label="t('favoriteHistory.ux.back')" outlined @click="close"/></template>
  </Dialog>
  <TimelineRegenerationModal v-model:visible="timelineRegenerationVisible" :type="timelineRegenerationType" :job-id="currentJobId" :job-progress="jobProgress"/>
</template>
<script setup>
import { computed, ref, watch, nextTick } from 'vue'
import { useI18n } from 'vue-i18n'
import { useToast } from 'primevue/usetoast'
import { useConfirm } from 'primevue/useconfirm'
import Button from 'primevue/button'
import Checkbox from 'primevue/checkbox'
import Dialog from 'primevue/dialog'
import Message from 'primevue/message'
import RadioButton from 'primevue/radiobutton'
import Tag from 'primevue/tag'
import FavoriteDateTimeInput from './FavoriteDateTimeInput.vue'
import FavoriteChangePreview from './FavoriteChangePreview.vue'
import TimelineRegenerationModal from '@/components/dialogs/TimelineRegenerationModal.vue'
import { useFavoritesStore } from '@/stores/favorites'
import { useTimelineRegeneration } from '@/composables/useTimelineRegeneration'
import { useFavoriteHistoryFormat } from '@/composables/useFavoriteHistoryFormat'
import { compareInstants, gapsOf, predecessorOf, successorOf, statusSeverity } from '@/utils/favoriteHistory'
import { planPeriodEdit } from '@/utils/favoritePeriodEdit'
const props = defineProps({ visible: Boolean, historyId: String, focusVersionId: Number, initialAction: String, queueMode: Boolean })
const emit = defineEmits(['close', 'edit', 'edit-pending', 'changed'])
const { t } = useI18n()
const toast = useToast()
const confirm = useConfirm()
const store = useFavoritesStore()
const { formatBound, periodText, errorText } = useFavoriteHistoryFormat()
const { timelineRegenerationVisible, timelineRegenerationType, currentJobId, jobProgress, trackExistingTimelineJob } = useTimelineRegeneration()
const history = ref(null), form = ref(null), originalForm = ref(''), loadError = ref(null), actionError = ref(null), serverField = ref(null)
const saving = ref(false), focusedId = ref(null), moreId = ref(null), historyList = ref(null), pendingCard = ref(null)
const pending = computed(() => props.queueMode ? store.structuralPending(props.historyId) : null)
const header = computed(() => t('favoriteHistory.dialog.header', { name: history.value?.versions.at(-1)?.name || '' }))
const version = computed(() => history.value?.versions.find(row => row.id === form.value?.versionId))
const previous = computed(() => version.value ? predecessorOf(version.value, history.value.versions) : null)
const sides = [{ field: 'validFrom', open: 'fromOpen', move: 'movePrevious' }, { field: 'validUntil', open: 'untilOpen', move: 'moveNext' }]
const entries = computed(() => {
  const versions = history.value?.versions || [], gaps = gapsOf(versions)
  return versions.flatMap(row => [{ key: row.id, version: row }, ...gaps.filter(gap => gap.from === row.validUntil).map(gap => ({ key: 'gap-' + gap.from, gap }))])
})
const load = async () => {
  loadError.value = null
  try {
    history.value = await store.fetchHistory(props.historyId)
    const cached = new Map([...store.favoritePlaces.points, ...store.favoritePlaces.areas]
      .filter(row => row.historyId === props.historyId).map(row => [row.id, row]))
    const unchanged = cached.size === history.value.versions.length && history.value.versions.every(row => {
      const current = cached.get(row.id)
      return current?.historyRevision === history.value.revision
        && Object.entries(row).every(([key, value]) => JSON.stringify(current[key]) === JSON.stringify(value))
    })
    if (!unchanged) await store.acceptMutation({ histories: [history.value] })
  }
  catch (error) { loadError.value = errorText(error) }
}
watch(() => props.visible, async visible => {
  if (!visible) return
  form.value = null; actionError.value = null; focusedId.value = props.focusVersionId
  await load(); await nextTick()
  historyList.value?.querySelector('.focused button')?.focus()
  const row = history.value?.versions.find(row => row.id === props.focusVersionId)
  if (props.initialAction && row) start(props.initialAction, row)
}, { immediate: true })
const dirty = () => form.value && JSON.stringify(form.value) !== originalForm.value
const discard = action => dirty() ? confirm.require({ message: t('favoriteHistory.ux.discardEdit'), header: t('favoriteHistory.ux.discardTitle'), accept: () => nextTick(action) }) : action()
const close = () => discard(() => emit('close'))
const cancel = () => discard(() => { form.value = null; actionError.value = null })
const canResume = row => Boolean(row.validUntil) && !successorOf(row, history.value.versions)
const start = (action, row) => discard(() => {
  if (action !== 'edit' && pending.value) { pendingCard.value?.focus(); return }
  // Both open the place's editor: a correction of this period, or new details from a date inside it
  if (action === 'edit' || action === 'split') {
    emit('edit', { ...row, historyId: props.historyId, historyRevision: history.value.revision, ...(action === 'split' ? { initialScope: 'from' } : {}) })
    return
  }
  const open = () => {
    focusedId.value = row.id; actionError.value = null; serverField.value = null
    form.value = { action, versionId: row.id, validFrom: row.validFrom, validUntil: row.validUntil,
      fromOpen: !row.validFrom, untilOpen: !row.validUntil, movePrevious: true, moveNext: true, at: null, extend: false }
    originalForm.value = JSON.stringify(form.value)
    if (action === 'delete' && history.value.versions.length === 1) {
      confirm.require({ message: t('favoriteHistory.ux.singleDelete', { name: row.name }), header: t('favoriteHistory.actions.delete'),
        accept: submit, reject: () => { form.value = null } })
    }
    nextTick(() => historyList.value?.querySelector('.focused .action-panel input, .focused .action-panel button')?.focus())
  }
  if (props.queueMode && action === 'delete' && store.pendingUpdates[row.id]) {
    confirm.require({ message: t('favoriteHistory.ux.dropUpdate'), header: t('favoriteHistory.ux.discardTitle'), accept: () => { store.removeFromPending('update-' + row.id); nextTick(open) } })
  } else open()
})
const plan = computed(() => version.value && form.value?.action === 'period' ? planPeriodEdit(version.value, history.value.versions, {
  ...form.value, validFrom: form.value.fromOpen ? null : form.value.validFrom, validUntil: form.value.untilOpen ? null : form.value.validUntil
}) : null)
const neighbor = field => field === 'validFrom' ? plan.value?.previous : plan.value?.next
const sharedInPreview = field => {
  const other = neighbor(field)
  if (!other || !form.value[field] || form.value[field === 'validFrom' ? 'fromOpen' : 'untilOpen']) return false
  const changed = plan.value.rows.find(row => row.after.id === other.id)?.after || other
  const bound = field === 'validFrom' ? changed.validUntil : changed.validFrom
  return bound && compareInstants(form.value[field], bound) === 0
}
const shrinks = field => neighbor(field) && form.value[field] && !form.value[field === 'validFrom' ? 'fromOpen' : 'untilOpen']
  && (field === 'validFrom' ? Date.parse(form.value[field]) > Date.parse(version.value[field]) : Date.parse(form.value[field]) < Date.parse(version.value[field]))
const fieldError = field => {
  const error = plan.value?.errors[field]
  return error ? t(`favoriteHistory.ux.${error.key}`, { name: error.neighbor?.name, date: formatBound(field === 'validFrom' ? error.neighbor?.validUntil : error.neighbor?.validFrom) })
    : serverField.value === field ? actionError.value : null
}
const canSubmit = computed(() => {
  if (!version.value || saving.value) return false
  if (form.value.action === 'period') return !Object.keys(plan.value.errors).length && plan.value.operations.length > 0
    && (form.value.fromOpen || Boolean(form.value.validFrom)) && (form.value.untilOpen || Boolean(form.value.validUntil))
  if (form.value.action === 'resume') return form.value.at && Date.parse(form.value.at) >= Date.parse(version.value.validUntil)
  return true
})
const previewRows = computed(() => {
  if (!version.value) return []
  if (plan.value) return plan.value.rows
  if (form.value.action === 'delete') return [{ before: version.value, after: null }, ...(form.value.extend && previous.value
    ? [{ before: previous.value, after: { ...previous.value, validUntil: version.value.validUntil } }] : [])]
  return form.value.at ? [{ before: null, after: { ...version.value, validFrom: form.value.at,
    validUntil: history.value.versions.find(row => row.validFrom && Date.parse(row.validFrom) > Date.parse(form.value.at))?.validFrom ?? null } }] : []
})
const previewMessage = computed(() => {
  if (!version.value || !previewRows.value.length) return ''
  if (form.value.action === 'delete') return t('favoriteHistory.summary.removalRebuild')
  const dates = previewRows.value.flatMap(row => {
    if (!row.before) return [row.after?.validFrom]
    return ['validFrom', 'validUntil'].flatMap(field => row.before[field] !== row.after?.[field]
      ? field === 'validFrom' ? [row.before[field] ?? null, row.after?.[field] ?? null] : [row.before[field], row.after?.[field]].filter(Boolean) : [])
  })
  const earliest = dates.includes(null) || dates.includes(undefined) ? null : dates.sort((a, b) => Date.parse(a) - Date.parse(b))[0]
  return earliest ? t('favoriteHistory.ux.datesRebuild', { date: formatBound(earliest) }) : t('favoriteHistory.summary.rebuildAll')
})
const submit = async () => {
  if (!canSubmit.value) return
  const value = form.value, row = version.value
  const operation = value.action === 'period' ? { type: 'PERIOD', operations: plan.value.operations }
    : value.action === 'resume' ? { type: 'RESUME', at: value.at } : { type: 'UNDO_CHANGE' }
  actionError.value = null; serverField.value = null
  saving.value = true
  try {
    if (props.queueMode) {
      if (value.action === 'delete' && !value.extend) store.queueDelete(row)
      else store.queueHistoryOperation({ ...operation, favoriteId: row.id, versionName: row.name, label: previewMessage.value })
      form.value = null
      return
    }
    const result = value.action === 'period' ? await store.applyPeriodChanges(plan.value.operations, props.historyId, history.value.revision)
      : value.action === 'resume' ? await store.resumeFavorite(row.id, value.at, history.value.revision)
        : value.extend ? await store.undoChange(row.id, history.value.revision) : await store.deleteFavorite(row.id, history.value.revision)
    form.value = null
    const updated = result.histories?.find(item => item.id === props.historyId)
    if (updated) history.value = updated
    emit('changed', result)
    if (result.jobId) trackExistingTimelineJob(result.jobId, { modalType: 'favorite' })
    else toast.add({ severity: result.queued ? 'info' : 'success', summary: t('common.success'), detail: t(result.queued ? 'timelineJobs.regeneration.queuedDetail' : 'favoriteHistory.dialog.saved'), life: 5000 })
    if (updated && !updated.versions.length) emit('close')
  } catch (error) {
    actionError.value = errorText(error)
    if (error.code === 'FAVORITE_HISTORY_CHANGED') await load()
    else if (value.action === 'period') {
      const parameters = error.parameters || {}
      serverField.value = parameters.reason === 'OVERLAP' && [parameters.favoriteId, parameters.otherFavoriteId].includes(row.id)
        ? parameters.favoriteId === row.id ? 'validUntil' : 'validFrom'
        : value.validFrom !== row.validFrom || value.fromOpen !== !row.validFrom ? 'validFrom' : 'validUntil'
    }
  } finally { saving.value = false }
}
</script>
<style scoped>
.history-content, .history-list, .action-panel { display: flex; flex-direction: column; gap: .75rem; }
.history-list { list-style: none; padding: 0; }
.history-version, .pending-card { border: 1px solid var(--gp-border); border-radius: 8px; padding: .75rem; }
.history-version.focused { border-color: var(--gp-primary); }
.history-gap { color: var(--gp-text-secondary); border-left: 2px dashed var(--gp-border); padding: .5rem; }
.version-header, .version-actions, .bound-row, .action-buttons { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem; }
.version-actions { margin-top: .5rem; }
.action-panel { margin-top: .75rem; border-top: 1px solid var(--gp-border); padding-top: .75rem; }
.field-error { color: var(--p-red-500); }
.action-buttons { justify-content: flex-end; }
fieldset { border: 0; padding: 0; margin: 0; }
h4, p { margin: 0; }
</style>
