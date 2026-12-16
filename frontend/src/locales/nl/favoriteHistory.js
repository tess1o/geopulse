export default {
    "preview": {
        "title": "Wat er verandert",
        "added": "Nieuw",
        "applies": "Geldt: {period}",
        "renamed": "Hernoemd van {name}",
        "placeChanged": "Stad en land: {before} → {after}",
        "moved": "{distance} verplaatst",
        "reshaped": "Vorm van het gebied gewijzigd (stippellijn: voorheen)",
        "shapeLabel": "Vorm van het gebied voor en na de wijziging",
        "nowUsed": "Nu gebruikt voor {visits}",
        "noLongerUsed": "Niet meer gebruikt voor {visits}",
        "visitsAll": "alle bezoeken",
        "visitsBefore": "bezoeken vóór {date}",
        "visitsFrom": "bezoeken vanaf {date}",
        "visitsBetween": "bezoeken van {from} tot {until}"
    },
    "period": {
        "always": "Geen datumgrenzen",
        "from": "Vanaf {date}",
        "until": "Geldt niet meer vanaf {date}",
        "between": "{from} – geldt niet meer vanaf {until}"
    },
    "statusName": {
        "ACTIVE": "Momenteel geldig",
        "PAST": "Verleden",
        "SCHEDULED": "Gepland"
    },
    "status": {
        "startsOn": "Begint op {date}",
        "since": "Sinds {date}",
        "replacedBy": "Op {date} vervangen door {name}",
        "willBeReplacedBy": "Wordt op {date} vervangen door {name}",
        "endedOn": "Geëindigd op {date}",
        "endsOn": "Eindigt op {date}"
    },
    "filter": {
        "label": "Periode",
        "active": "Momenteel geldig",
        "all": "Alle periodes",
        "past": "Verleden",
        "scheduled": "Gepland",
        "counts": "{places} plaatsen · {versions} periodes"
    },
    "table": {
        "versions": "{count} periodes",
        "historyTooltip": "Namen per periode beheren",
        "versionsLabel": "Periodes voor {name}"
    },
    "dateInput": {
        "timeLabel": "Tijd",
        "now": "Nu",
        "withTime": "Tijd opgeven",
        "skippedTime": "Deze tijd bestaat niet in {timezone} door de zomertijd. Kies een andere tijd.",
        "atTime": "{when} ({timezone})",
        "atMidnight": "Middernacht aan het begin van deze dag ({timezone}).",
        "timezone": "Datums en tijden gebruiken {timezone}",
        "stopsOn": "Stopt aan het begin van {date}; bezoeken op {date} gebruiken een andere naam."
    },
    "card": {
        "title": "Namen per periode",
        "manage": "Periodes beheren",
        "thisVersionNote": "Bezoeken en statistieken hier gaan over {name}, {period}.",
        "singleNote": "Deze plaats heeft één opgeslagen periode."
    },
    "dialog": {
        "reviewChanges": "Opnieuw laden ter controle",
        "header": "Periodes voor {name}",
        "headerLoading": "Namen per periode",
        "intro": "Elke periode heeft eigen gegevens. Eerdere bezoeken behouden de gegevens die toen golden.",
        "gap": "Tussen {from} en {until} geldt geen opgeslagen naam.",
        "versionsLabel": "Periodes op datum",
        "pending": "Wijziging in wachtrij",
        "queueNotice": "Wachtende wijzigingen worden samen opgeslagen met Alles toepassen op de Favorietenpagina. Alles weggooien verwijdert ze.",
        "queue": "Aan wachtende wijzigingen toevoegen",
        "queuedSummary": "Wijziging klaargezet",
        "saved": "Plaatsgegevens opgeslagen."
    },
    "actions": {
        "edit": "Bewerken",
        "correct": "Gegevens corrigeren",
        "split": "Wijzigen vanaf een datum",
        "period": "Datums bewerken",
        "resume": "Opnieuw gebruiken vanaf…",
        "delete": "Verwijderen…"
    },
    "fields": {
        "at": {
            "split": "Wijzigen vanaf",
            "resume": "Opnieuw toepassen vanaf"
        },
        "newName": "Nieuwe naam",
        "latitude": "Breedtegraad",
        "longitude": "Lengtegraad",
        "noStart": "Geen begin",
        "noEnd": "Geen einde"
    },
    "submit": {
        "split": "Wijziging opslaan",
        "period": "Datums opslaan",
        "resume": "Opnieuw gebruiken",
        "delete": "Verwijderen"
    },
    "summary": {
        "split": "{name} geldt vóór {date}; daarna geldt {newName}.",
        "resume": "{name} geldt opnieuw vanaf {date}.",
        "period": "{name}: {period}.",
        "delete": "Verwijder {name} zonder een andere periode te verlengen.",
        "rebuildFrom": "Uw tijdlijn vanaf {date} wordt op de achtergrond bijgewerkt.",
        "rebuildAll": "Uw hele tijdlijn wordt op de achtergrond bijgewerkt.",
        "removalRebuild": "Uw tijdlijn wordt op de achtergrond bijgewerkt, ook bezoeken waaraan u deze naam zelf hebt gegeven."
    },
    "picker": {
        "visitOutsidePeriod": "Deze opgeslagen naam geldt niet op het tijdstip van dit bezoek.",
        "outsidePeriod": "Deze favoriet geldt niet op het bezoektijdstip. Je expliciete keuze wordt toch gebruikt."
    },
    "errors": {
        "generic": "De plaatsgegevens konden niet worden opgeslagen.",
        "historyChanged": "Deze plaats is elders gewijzigd. Je bewerking is bewaard. Controleer het bijgewerkte voorbeeld en sla opnieuw op.",
        "reasons": {
            "START_NOT_BEFORE_END": "Het begin moet vóór het einde liggen.",
            "DATE_OUTSIDE_VERSION": "Kies een moment strikt binnen de periode van {name}.",
            "NO_PREVIOUS_VERSION": "Er is geen direct voorafgaande periode. Bewerk in plaats daarvan de datums.",
            "NOT_ENDED": "Deze naam heeft geen einddatum. Stel eerst in wanneer deze niet meer geldt.",
            "BEFORE_END": "Deze naam geldt dan nog. Kies een datum op of na het einde.",
            "LATER_VERSION": "{otherName} geldt dan of later. Kies een vrije periode of wijzig of verwijder eerst die periode.",
            "OVERLAP": "{name} en {otherName} zouden tegelijk gelden. Pas hun periodes aan."
        },
        "load": "De opgeslagen periodes konden niet worden geladen."
    },
    "ux": {
        "preview": "Voorbeeld",
        "removed": "Verwijderd",
        "more": "Meer",
        "back": "Terug naar Favorieten",
        "cancelEdit": "Deze bewerking annuleren",
        "removePending": "Uit wachtende wijzigingen verwijderen",
        "editPending": "Wachtende wijziging bewerken",
        "question": "Wat is er gebeurd?",
        "correct": "Er staat een fout in de gegevens",
        "correctHintAll": "Alle bezoeken aan {name} krijgen de gecorrigeerde gegevens.",
        "correctHintFrom": "Bezoeken aan {name} vanaf {date} krijgen de gecorrigeerde gegevens.",
        "correctHintUntil": "Bezoeken aan {name} vóór {date} krijgen de gecorrigeerde gegevens.",
        "correctHintBetween": "Bezoeken aan {name} van {from} tot {until} krijgen de gecorrigeerde gegevens.",
        "changed": "De plaats zelf is veranderd",
        "changedHint": "Bijvoorbeeld een nieuwe naam, eigenaar of locatie. Bezoeken vóór de gekozen datum blijven {name}; latere bezoeken krijgen de nieuwe gegevens.",
        "allVisits": "Alle bezoeken aan {name} — gegevens corrigeren",
        "visitAtStart": "Dit bezoek begint bij het begin van de periode. Corrigeer de bestaande gegevens voor deze periode.",
        "visitOutside": "Een wijziging kan niet buiten deze periode beginnen. Kies Alleen dit bezoek of een toegestane datum via Periodes beheren › Wijzigen vanaf een datum.",
        "chooseDate": "Kies een datum tussen {from} en {until}.",
        "saveFrom": "Wijziging vanaf {date} opslaan",
        "detailsPreview": "Bezoeken die aan {name} zijn gekoppeld krijgen de gecorrigeerde gegevens. Aangepaste bezoeknamen blijven behouden. Andere periodes blijven gelijk.",
        "geometryPreview": "Bezoeken in deze periode worden aan de nieuwe locatie gekoppeld; uw tijdlijn wordt op de achtergrond bijgewerkt.",
        "changedPreview": "Uw tijdlijn vanaf {date} wordt op de achtergrond bijgewerkt.",
        "validFrom": "Begint",
        "validUntil": "Geldt niet meer vanaf",
        "endExclusive": "Zonder tijd stopt dit aan het begin van de gekozen dag; bezoeken op die dag gebruiken een andere naam.",
        "takesOver": "Neemt over van {name}",
        "handsOver": "Draagt over aan {name}",
        "moveEnd": "Het einde van {name} ook verplaatsen",
        "moveStart": "Het begin van {name} ook verplaatsen",
        "leaveGap": "Een gat ertussen laten",
        "order": "Het begin moet vóór het einde liggen.",
        "sharedClear": "{name} deelt deze datum op {date}. Wijzig of verwijder eerst {name}.",
        "emptyNeighbor": "{name} zou geen periode overhouden; verwijder deze in plaats daarvan.",
        "datesRebuild": "Uw tijdlijn vanaf {date} wordt op de achtergrond bijgewerkt.",
        "removeTitle": "{name} ({period}) verwijderen?",
        "removeBody": "Andere periodes van deze plaats blijven gelijk. Bezoeken in deze periode worden opnieuw gekoppeld aan andere favorieten of adresnamen. Ook bezoeken die u handmatig aan {name} toekende buiten deze datums kunnen worden beïnvloed.",
        "removeOnly": "Alleen deze periode verwijderen",
        "usePrevious": "In plaats daarvan {name} gebruiken voor deze datums",
        "singleDelete": "{name} verwijderen? De bezoeken worden opnieuw gekoppeld aan andere favorieten of adresnamen.",
        "structuralPending": "Deze plaats heeft al een wachtende datum- of locatiewijziging. Pas die toe of verwijder die voordat je er nog een toevoegt.",
        "pendingRemoval": "Deze periode staat klaar om te worden verwijderd.",
        "dropUpdate": "De wachtende gegevenswijziging verwijderen voordat u deze periode verwijdert?",
        "invalidTarget": "Deze periode bestaat niet meer. Verwijder dit wachtende item; het kan niet worden toegepast.",
        "reviewRequired": "Laad opnieuw ter controle voordat u de wijzigingen toepast.",
        "discardEdit": "Niet-opgeslagen wijzigingen in dit formulier weggooien?",
        "replacing": "Een opgeslagen plaats vervangen?",
        "replacingHint": "Bewerk die favoriet en kies ‘De plaats zelf is veranderd’ zodat deze stopt met gelden. Anders kunnen beide gelden en kan de bestaande nog worden gebruikt.",
        "discardTitle": "Deze bewerking weggooien?",
        "changedFrom": "Gewijzigd vanaf",
        "periodNeedsRecreate": "Een datum die je niet bewerkte is elders gewijzigd. Verwijder deze wachtende datumwijziging en maak deze opnieuw met de bijgewerkte periodes.",
        "beforeChange": "Vóór {date}",
        "beforeChangeAny": "Vóór de wijziging",
        "newDetails": "Vanaf {date}: nieuwe gegevens",
        "newDetailsAny": "Vanaf de wijziging: nieuwe gegevens",
        "enterNewName": "Voer de naam in die vanaf {date} geldt.",
        "keepName": "{name} behouden",
        "nothingChanged": "Dit is hetzelfde als {name}. Wijzig de naam, stad, land of locatie.",
        "saveNamedFrom": "{name} opslaan vanaf {date}"
    }
}
