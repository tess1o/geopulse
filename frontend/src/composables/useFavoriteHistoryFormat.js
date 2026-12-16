import { useI18n } from 'vue-i18n'
import { useTimezone } from '@/composables/useTimezone'
import { zonedParts } from '@/utils/zonedDateTime'
import { historyErrorMessage, periodLabel, statusLabel } from '@/utils/favoriteHistory'

/**
 * Words for favorite histories in the user's timezone and date format: a bound shows its time only when it is not
 * midnight, so a day picked as a date reads as that day.
 */
export function useFavoriteHistoryFormat() {
  const { t } = useI18n()
  const { getTimezone, formatDateDisplay, formatDateTimeDisplay } = useTimezone()

  const formatBound = (instant) => {
    if (!instant) return ''
    return zonedParts(instant, getTimezone()).midnight ? formatDateDisplay(instant) : formatDateTimeDisplay(instant, { withSeconds: true })
  }

  return {
    formatBound,
    periodText: (version) => periodLabel(version, t, formatBound),
    statusText: (version, versions, now) => statusLabel(version, versions, t, formatBound, now),
    errorText: (error) => historyErrorMessage(error, t, formatBound)
  }
}
