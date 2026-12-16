export default {
    "preview": {
        "title": "Was sich ändert",
        "added": "Neu",
        "applies": "Gilt: {period}",
        "renamed": "Umbenannt von {name}",
        "placeChanged": "Stadt und Land: {before} → {after}",
        "moved": "Um {distance} verschoben",
        "reshaped": "Form des Bereichs geändert (gestrichelt: vorher)",
        "shapeLabel": "Form des Bereichs vor und nach der Änderung",
        "nowUsed": "Jetzt verwendet für {visits}",
        "noLongerUsed": "Nicht mehr verwendet für {visits}",
        "visitsAll": "alle Besuche",
        "visitsBefore": "Besuche vor dem {date}",
        "visitsFrom": "Besuche ab dem {date}",
        "visitsBetween": "Besuche vom {from} bis zum {until}"
    },
    "period": {
        "always": "Ohne Datumsgrenzen",
        "from": "Ab {date}",
        "until": "Gilt nicht mehr ab {date}",
        "between": "{from} – gilt nicht mehr ab {until}"
    },
    "statusName": {
        "ACTIVE": "Derzeit gültig",
        "PAST": "Vergangen",
        "SCHEDULED": "Geplant"
    },
    "status": {
        "startsOn": "Beginnt am {date}",
        "since": "Seit {date}",
        "replacedBy": "Am {date} durch {name} ersetzt",
        "willBeReplacedBy": "Wird am {date} durch {name} ersetzt",
        "endedOn": "Endete am {date}",
        "endsOn": "Endet am {date}"
    },
    "filter": {
        "label": "Zeitraum",
        "active": "Derzeit gültig",
        "all": "Alle Zeiträume",
        "past": "Vergangen",
        "scheduled": "Geplant",
        "counts": "{places} Orte · {versions} Zeiträume"
    },
    "table": {
        "versions": "{count} Zeiträume",
        "historyTooltip": "Namen nach Zeitraum verwalten",
        "versionsLabel": "Zeiträume für {name}"
    },
    "dateInput": {
        "timeLabel": "Uhrzeit",
        "now": "Jetzt",
        "withTime": "Uhrzeit angeben",
        "skippedTime": "Diese Uhrzeit existiert in {timezone} wegen der Zeitumstellung nicht. Bitte eine andere wählen.",
        "atTime": "{when} ({timezone})",
        "atMidnight": "Mitternacht zu Beginn dieses Tages ({timezone}).",
        "timezone": "Datum und Uhrzeit verwenden {timezone}",
        "stopsOn": "Gilt ab Tagesbeginn am {date} nicht mehr; Besuche am {date} verwenden einen anderen Namen."
    },
    "card": {
        "title": "Namen nach Zeitraum",
        "manage": "Zeiträume verwalten",
        "thisVersionNote": "Besuche und Statistiken hier beziehen sich auf {name}, {period}.",
        "singleNote": "Für diesen Ort ist ein Zeitraum gespeichert."
    },
    "dialog": {
        "reviewChanges": "Zur Prüfung neu laden",
        "header": "Zeiträume für {name}",
        "headerLoading": "Namen nach Zeitraum",
        "intro": "Jeder Zeitraum hat eigene Angaben. Frühere Besuche behalten die damals gültigen Angaben.",
        "gap": "Zwischen {from} und {until} gilt kein gespeicherter Name.",
        "versionsLabel": "Zeiträume nach Datum",
        "pending": "Ausstehende Änderung",
        "queueNotice": "Ausstehende Änderungen werden gemeinsam mit Alle anwenden auf der Favoritenseite gespeichert. Alle verwerfen entfernt sie.",
        "queue": "Zu ausstehenden Änderungen hinzufügen",
        "queuedSummary": "Änderung vorgemerkt",
        "saved": "Ortsangaben gespeichert."
    },
    "actions": {
        "edit": "Bearbeiten",
        "correct": "Angaben korrigieren",
        "split": "Ab einem Datum ändern",
        "period": "Daten bearbeiten",
        "resume": "Erneut verwenden ab…",
        "delete": "Entfernen…"
    },
    "fields": {
        "at": {
            "split": "Ändern ab",
            "resume": "Erneut anwenden ab"
        },
        "newName": "Neuer Name",
        "latitude": "Breitengrad",
        "longitude": "Längengrad",
        "noStart": "Kein Beginn",
        "noEnd": "Kein Ende"
    },
    "submit": {
        "split": "Änderung speichern",
        "period": "Daten speichern",
        "resume": "Erneut verwenden",
        "delete": "Entfernen"
    },
    "summary": {
        "split": "{name} gilt vor {date}; danach gilt {newName}.",
        "resume": "{name} gilt erneut ab {date}.",
        "period": "{name}: {period}.",
        "delete": "{name} entfernen, ohne einen anderen Zeitraum zu verlängern.",
        "rebuildFrom": "Deine Zeitleiste ab dem {date} wird im Hintergrund aktualisiert.",
        "rebuildAll": "Deine gesamte Zeitleiste wird im Hintergrund aktualisiert.",
        "removalRebuild": "Deine Zeitleiste wird im Hintergrund aktualisiert, auch Besuche, denen du diesen Namen selbst zugewiesen hast."
    },
    "picker": {
        "visitOutsidePeriod": "Dieser gespeicherte Name gilt nicht zum Zeitpunkt dieses Besuchs.",
        "outsidePeriod": "Dieser Favorit gilt nicht zur Besuchszeit. Deine ausdrückliche Auswahl wird dennoch verwendet."
    },
    "errors": {
        "generic": "Die Ortsangaben konnten nicht gespeichert werden.",
        "historyChanged": "Dieser Ort wurde anderswo geändert. Deine Bearbeitung bleibt erhalten. Prüfe die aktualisierte Vorschau und speichere erneut.",
        "reasons": {
            "START_NOT_BEFORE_END": "Der Beginn muss vor dem Ende liegen.",
            "DATE_OUTSIDE_VERSION": "Wähle einen Zeitpunkt innerhalb des Zeitraums von {name}.",
            "NO_PREVIOUS_VERSION": "Es gibt keinen direkt vorhergehenden Zeitraum. Bearbeite stattdessen die Daten.",
            "NOT_ENDED": "Dieser Name hat kein Enddatum. Lege zuerst fest, ab wann er nicht mehr gilt.",
            "BEFORE_END": "Dieser Name gilt dann noch. Wähle ein Datum ab seinem Ende.",
            "LATER_VERSION": "{otherName} gilt dann oder später. Wähle eine freie Lücke oder ändere oder entferne zuerst diesen Zeitraum.",
            "OVERLAP": "{name} und {otherName} würden gleichzeitig gelten. Passe ihre Zeiträume an."
        },
        "load": "Die gespeicherten Zeiträume konnten nicht geladen werden."
    },
    "ux": {
        "preview": "Vorschau",
        "removed": "Entfernt",
        "more": "Mehr",
        "back": "Zurück zu Favoriten",
        "cancelEdit": "Diese Bearbeitung abbrechen",
        "removePending": "Aus ausstehenden Änderungen entfernen",
        "editPending": "Ausstehende Änderung bearbeiten",
        "question": "Was ist passiert?",
        "correct": "Die Angaben enthalten einen Fehler",
        "correctHintAll": "Alle Besuche von {name} erhalten die korrigierten Angaben.",
        "correctHintFrom": "Besuche von {name} ab {date} erhalten die korrigierten Angaben.",
        "correctHintUntil": "Besuche von {name} vor {date} erhalten die korrigierten Angaben.",
        "correctHintBetween": "Besuche von {name} von {from} bis {until} erhalten die korrigierten Angaben.",
        "changed": "Der Ort selbst hat sich geändert",
        "changedHint": "Zum Beispiel ein neuer Name, Inhaber oder Standort. Besuche vor dem gewählten Datum bleiben {name}; spätere Besuche erhalten die neuen Angaben.",
        "allVisits": "Alle Besuche von {name} — Angaben korrigieren",
        "visitAtStart": "Dieser Besuch beginnt am Anfang des Zeitraums. Korrigieren Sie stattdessen die Angaben für diesen Zeitraum.",
        "visitOutside": "Eine Änderung kann nicht außerhalb dieses Zeitraums beginnen. Wähle Nur diesen Besuch oder ein zulässiges Datum unter Zeiträume verwalten › Ab einem Datum ändern.",
        "chooseDate": "Wählen Sie ein Datum zwischen {from} und {until}.",
        "saveFrom": "Änderung ab {date} speichern",
        "detailsPreview": "Mit {name} verknüpfte Besuche erhalten die korrigierten Angaben. Eigene Besuchsnamen bleiben unverändert. Andere Zeiträume bleiben gleich.",
        "geometryPreview": "Besuche in diesem Zeitraum werden dem neuen Ort zugeordnet; deine Zeitleiste wird im Hintergrund aktualisiert.",
        "changedPreview": "Deine Zeitleiste ab dem {date} wird im Hintergrund aktualisiert.",
        "validFrom": "Beginn",
        "validUntil": "Gilt nicht mehr ab",
        "endExclusive": "Ohne Uhrzeit gilt der Name ab Beginn des gewählten Tages nicht mehr; Besuche an diesem Tag verwenden einen anderen Namen.",
        "takesOver": "Übernimmt von {name}",
        "handsOver": "Übergibt an {name}",
        "moveEnd": "Ende von {name} ebenfalls verschieben",
        "moveStart": "Beginn von {name} ebenfalls verschieben",
        "leaveGap": "Eine Lücke dazwischen lassen",
        "order": "Der Beginn muss vor dem Ende liegen.",
        "sharedClear": "{name} teilt dieses Datum am {date}. Ändern oder entfernen Sie zuerst {name}.",
        "emptyNeighbor": "Für {name} bliebe kein Zeitraum übrig; entfernen Sie ihn stattdessen.",
        "datesRebuild": "Deine Zeitleiste ab dem {date} wird im Hintergrund aktualisiert.",
        "removeTitle": "{name} ({period}) entfernen?",
        "removeBody": "Andere Zeiträume dieses Orts bleiben unverändert. Besuche in diesem Zeitraum werden anhand anderer Favoriten oder Adressnamen neu zugeordnet. Auch manuell {name} zugewiesene Besuche außerhalb dieser Daten können betroffen sein.",
        "removeOnly": "Nur diesen Zeitraum entfernen",
        "usePrevious": "Stattdessen {name} für diese Daten verwenden",
        "singleDelete": "{name} löschen? Die Besuche werden anhand anderer Favoriten oder Adressnamen neu zugeordnet.",
        "structuralPending": "Für diesen Ort steht bereits eine Datums- oder Ortsänderung aus. Wende sie an oder entferne sie, bevor du eine weitere hinzufügst.",
        "pendingRemoval": "Für diesen Zeitraum ist eine Entfernung vorgemerkt.",
        "dropUpdate": "Die ausstehende Angabenänderung vor dem Entfernen dieses Zeitraums verwerfen?",
        "invalidTarget": "Dieser Zeitraum existiert nicht mehr. Entfernen Sie diesen ausstehenden Eintrag; er kann nicht angewendet werden.",
        "reviewRequired": "Vor dem Anwenden zur Prüfung neu laden.",
        "discardEdit": "Ungespeicherte Änderungen in diesem Formular verwerfen?",
        "replacing": "Einen gespeicherten Ort ersetzen?",
        "replacingHint": "Bearbeiten Sie diesen Favoriten und wählen Sie „Der Ort selbst hat sich geändert“, damit er nicht weiter gilt. Sonst können beide gelten und der vorhandene wird möglicherweise weiter verwendet.",
        "discardTitle": "Diese Bearbeitung verwerfen?",
        "changedFrom": "Geändert ab",
        "periodNeedsRecreate": "Ein nicht bearbeitetes Datum wurde anderswo geändert. Entferne diese vorgemerkte Datumsänderung und erstelle sie anhand der aktualisierten Zeiträume erneut.",
        "beforeChange": "Vor {date}",
        "beforeChangeAny": "Vor der Änderung",
        "newDetails": "Ab {date}: neue Angaben",
        "newDetailsAny": "Ab der Änderung: neue Angaben",
        "enterNewName": "Gib den Namen ein, der ab {date} gilt.",
        "keepName": "{name} beibehalten",
        "nothingChanged": "Das entspricht {name}. Ändere Name, Stadt, Land oder Ort.",
        "saveNamedFrom": "{name} ab {date} speichern"
    }
}
