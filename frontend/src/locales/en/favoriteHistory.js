export default {
    "preview": {
        "title": "What changes",
        "added": "New",
        "applies": "Applies: {period}",
        "renamed": "Renamed from {name}",
        "placeChanged": "City and country: {before} → {after}",
        "moved": "Moved by {distance}",
        "reshaped": "Area shape changed (dashed outline: before)",
        "shapeLabel": "Area shape before and after the change",
        "nowUsed": "Now used for {visits}",
        "noLongerUsed": "No longer used for {visits}",
        "visitsAll": "any visits",
        "visitsBefore": "visits before {date}",
        "visitsFrom": "visits from {date} on",
        "visitsBetween": "visits from {from} until {until}"
    },
    "period": {
        "always": "No date limits",
        "from": "From {date}",
        "until": "Stops applying {date}",
        "between": "{from} – stops applying {until}"
    },
    "statusName": {
        "ACTIVE": "Currently valid",
        "PAST": "Past",
        "SCHEDULED": "Scheduled"
    },
    "status": {
        "startsOn": "Starts on {date}",
        "since": "Since {date}",
        "replacedBy": "Replaced by {name} on {date}",
        "willBeReplacedBy": "Will be replaced by {name} on {date}",
        "endedOn": "Ended on {date}",
        "endsOn": "Ends on {date}"
    },
    "filter": {
        "label": "Period",
        "active": "Currently valid",
        "all": "All periods",
        "past": "Past",
        "scheduled": "Scheduled",
        "counts": "{places} places · {versions} periods"
    },
    "table": {
        "versions": "{count} periods",
        "historyTooltip": "Manage names over time",
        "versionsLabel": "Periods for {name}"
    },
    "dateInput": {
        "timeLabel": "Time",
        "now": "Now",
        "withTime": "Specify a time",
        "skippedTime": "This time does not exist in {timezone} because the clocks move forward. Choose another time.",
        "atTime": "{when} ({timezone})",
        "atMidnight": "Midnight at the start of this day ({timezone}).",
        "timezone": "Dates and times use {timezone}",
        "stopsOn": "Stops at the start of {date}; visits on {date} use another name."
    },
    "card": {
        "title": "Names over time",
        "manage": "Manage periods",
        "thisVersionNote": "Visits and statistics here are for {name}, {period}.",
        "singleNote": "This place has one saved period."
    },
    "dialog": {
        "reviewChanges": "Reload for review",
        "header": "Periods for {name}",
        "headerLoading": "Names over time",
        "intro": "Each period has its own details. Earlier visits keep the details that applied then.",
        "gap": "No saved name applies between {from} and {until}.",
        "versionsLabel": "Periods in date order",
        "pending": "Pending change",
        "queueNotice": "Pending changes are saved together with Apply all on the Favorites page. Discard all removes them.",
        "queue": "Add to pending changes",
        "queuedSummary": "Change queued",
        "saved": "Place details saved."
    },
    "actions": {
        "edit": "Edit",
        "correct": "Correct the details",
        "split": "Change from a date",
        "period": "Edit dates",
        "resume": "Use again from…",
        "delete": "Remove…"
    },
    "fields": {
        "at": {
            "split": "Change from",
            "resume": "Apply again from"
        },
        "newName": "New name",
        "latitude": "Latitude",
        "longitude": "Longitude",
        "noStart": "No start",
        "noEnd": "No end"
    },
    "submit": {
        "split": "Save change",
        "period": "Save dates",
        "resume": "Use again",
        "delete": "Remove"
    },
    "summary": {
        "split": "{name} applies before {date}; {newName} applies from then.",
        "resume": "{name} applies again from {date}.",
        "period": "{name}: {period}.",
        "delete": "Remove {name} without extending another period.",
        "rebuildFrom": "Your timeline from {date} will be updated in the background.",
        "rebuildAll": "Your whole timeline will be updated in the background.",
        "removalRebuild": "Your timeline will be updated in the background, including visits you assigned to this name yourself."
    },
    "picker": {
        "visitOutsidePeriod": "This saved name does not apply at the time of this visit.",
        "outsidePeriod": "This favorite does not apply at the visit time. Your explicit choice will still be used."
    },
    "errors": {
        "generic": "Could not save the place details.",
        "historyChanged": "This place was changed elsewhere. Your edit is kept. Review the updated preview, then save again.",
        "reasons": {
            "START_NOT_BEFORE_END": "The start must be before the end.",
            "DATE_OUTSIDE_VERSION": "Choose a moment strictly inside the period of {name}.",
            "NO_PREVIOUS_VERSION": "There is no period immediately before this one. Edit the dates instead.",
            "NOT_ENDED": "This name has no end date. Set when it stops applying first.",
            "BEFORE_END": "This name still applies then. Choose a date at or after its end.",
            "LATER_VERSION": "{otherName} applies then or later. Choose an unoccupied gap, or change or remove that period first.",
            "OVERLAP": "{name} and {otherName} would apply at the same time. Adjust their periods."
        },
        "load": "Could not load the saved periods."
    },
    "ux": {
        "preview": "Preview",
        "removed": "Removed",
        "more": "More",
        "back": "Back to Favorites",
        "cancelEdit": "Cancel this edit",
        "removePending": "Remove from pending",
        "editPending": "Edit pending change",
        "question": "What happened?",
        "correct": "There’s a mistake in the details",
        "correctHintAll": "All visits to {name} get the corrected details.",
        "correctHintFrom": "Visits to {name} from {date} on get the corrected details.",
        "correctHintUntil": "Visits to {name} before {date} get the corrected details.",
        "correctHintBetween": "Visits to {name} from {from} until {until} get the corrected details.",
        "changed": "The place itself changed",
        "changedHint": "For example, a new name, owner or location. Visits before the date you choose stay {name}; later visits get the new details.",
        "allVisits": "All visits of {name} — correct the details",
        "visitAtStart": "This visit starts at the period’s start. Correct the existing details for this period instead.",
        "visitOutside": "A change cannot start outside this period. Choose Only this visit, or an allowed date through Manage periods › Change from a date.",
        "chooseDate": "Choose a date between {from} and {until}.",
        "saveFrom": "Save change from {date}",
        "detailsPreview": "Visits already linked to {name} get the corrected details. Custom visit names stay unchanged. Other periods stay the same.",
        "geometryPreview": "Visits in this period will be matched to the new location; your timeline will be updated in the background.",
        "changedPreview": "Your timeline from {date} will be updated in the background.",
        "validFrom": "Starts",
        "validUntil": "Stops applying",
        "endExclusive": "Without a time, this stops at the start of the chosen day; visits that day use another name.",
        "takesOver": "Takes over from {name}",
        "handsOver": "Hands over to {name}",
        "moveEnd": "Move {name}’s end too",
        "moveStart": "Move {name}’s start too",
        "leaveGap": "Leave a gap between them",
        "order": "The start must be before the end.",
        "sharedClear": "{name} shares this date on {date}. Change or remove {name} first.",
        "emptyNeighbor": "{name} would have no remaining period; remove it instead.",
        "datesRebuild": "Your timeline from {date} will be updated in the background.",
        "removeTitle": "Remove {name} ({period})?",
        "removeBody": "Other periods of this place stay as they are. Visits in this period will be matched again using your other favorites or address names. Visits you assigned to {name} manually, even outside these dates, can also be affected.",
        "removeOnly": "Remove only this period",
        "usePrevious": "Use {name} for these dates instead",
        "singleDelete": "Delete {name}? Its visits will be matched again using your other favorites or address names.",
        "structuralPending": "This place already has a pending date or location change. Apply it or remove it before adding another.",
        "pendingRemoval": "This period has a pending removal.",
        "dropUpdate": "Drop the pending details update before removing this period?",
        "invalidTarget": "This period no longer exists. Remove this pending item; it cannot be applied.",
        "reviewRequired": "Reload for review before applying these changes.",
        "discardEdit": "Discard the unsaved changes in this form?",
        "replacing": "Replacing a saved place?",
        "replacingHint": "Edit that favorite and choose ‘The place itself changed’ so it stops applying. Otherwise both may apply and the existing one may still be used.",
        "discardTitle": "Discard this edit?",
        "changedFrom": "Changed from",
        "periodNeedsRecreate": "A date you did not edit changed elsewhere. Remove this pending date edit and create it again using the updated periods.",
        "beforeChange": "Before {date}",
        "beforeChangeAny": "Before the change",
        "newDetails": "From {date}: new details",
        "newDetailsAny": "From the change: new details",
        "enterNewName": "Enter the name to use from {date}.",
        "keepName": "Keep {name}",
        "nothingChanged": "This is the same as {name}. Change the name, city, country or location.",
        "saveNamedFrom": "Save {name} from {date}"
    }
}
