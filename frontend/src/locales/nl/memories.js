/**
 * Memories (Dutch). See en/memories.js.
 */
export default {
    page: {
        title: 'Herinneringen',
        headline: 'Deze week in je verleden',
        weekOf: 'Week van {date}',
        summary: '{count} herinnering uit {years} | {count} herinneringen uit {years}',
        previousWeek: 'Vorige week',
        nextWeek: 'Volgende week',
        chooseWeek: 'Kies een week',
        chooseWeekTitle: 'Naar een week gaan',
        chooseWeekText: 'Kies een dag: Herinneringen toont zijn week, vanaf de zondag ervoor.',
        thisWeek: 'Deze week',
        hiddenList: 'Verborgen herinneringen',
        getWeekly: 'Elke zondag ontvangen',
        loading: 'Terugblikken…'
    },
    empty: {
        noHistoryTitle: 'Herinneringen hebben vastgelegde geschiedenis nodig',
        noHistoryText: 'Importeer je locatiegeschiedenis of begin met volgen, dan verschijnen hier momenten uit het verleden.',
        importData: 'Gegevens importeren',
        setUpTracking: 'Volgen instellen',
        firstYearTitle: 'Je eerste herinneringen komen op {date}',
        firstYearText: 'Herinneringen kijken minstens een jaar terug. Tot die tijd tonen Tijdlijn en Terugspoelen wat je hebt vastgelegd.',
        openTimeline: 'Tijdlijn openen',
        openRewind: 'Terugspoelen openen',
        quietTitle: 'In eerdere jaren is deze week niets vastgelegd',
        quietText: 'De volgende editie verschijnt op {date}.',
        allHiddenTitle: 'Je verborgen herinneringen hebben deze week alles weggefilterd',
        allHiddenText: 'Je kunt ze altijd weer zichtbaar maken.',
        manageHidden: 'Verborgen herinneringen beheren'
    },
    error: {
        title: 'Herinneringen konden niet worden geladen',
        retry: 'Opnieuw proberen'
    },
    card: {
        kinds: {
            JOURNEY: 'Reis',
            LONG_TRIP: 'Lange rit',
            CITY_VISIT: 'Stadsbezoek',
            PLACE_VISIT: 'Bezoek',
            NOTE: 'Notitie',
            NAMED_TRIP: 'Reisplan',
            LABEL: 'Label',
            FIRST_COUNTRY: 'Eerste vastgelegde bezoek',
            FIRST_CITY: 'Eerste vastgelegde bezoek',
            PLACE: 'Herontdekken',
            WEEK: 'Week'
        },
        onThisDay: 'Vandaag {count} jaar geleden | Vandaag {count} jaar geleden',
        thisWeek: 'Deze week, {count} jaar geleden | Deze week, {count} jaar geleden',
        yearsAgo: '{count} jaar geleden | {count} jaar geleden',
        earlier: '{count} jaar eerder | {count} jaar eerder',
        weekAgo: 'Je week een jaar geleden | Je week {count} jaar geleden',
        weekEarlier: 'Je week een jaar eerder | Je week {count} jaar eerder',
        story: {
            nightsAway: 'Je was {count} nacht weg. | Je was {count} nachten weg.',
            atLeastNightsAway: 'Je was minstens {count} nacht weg. | Je was minstens {count} nachten weg.',
            dayOut: 'Een dagje uit, dezelfde dag weer thuis.',
            travel: '{distance} onderweg vastgelegd.',
            travelBy: '{distance} onderweg vastgelegd, vooral {mode}.',
            fromHome: '{distance} van huis.',
            hoursHere: 'Je was hier {count} uur. | Je was hier {count} uur.',
            minutesHere: 'Je was hier {count} minuut. | Je was hier {count} minuten.',
            longTrip: 'Eén rit van {distance}.',
            longTripBy: 'Eén rit van {distance}, {mode}.',
            firstCountry: 'Je eerste vastgelegde dag in dit land.',
            firstCity: 'Je eerste vastgelegde dag in deze stad.',
            started: 'Begonnen op {date}.',
            rediscover: 'Je was hier op {count} dag tussen {from} en {to}. | Je was hier op {count} dagen tussen {from} en {to}.',
            noVisitSince: 'Sindsdien geen bezoek vastgelegd.',
            weekPlaces: 'Je bezocht {count} plek. | Je bezocht {count} plekken.',
            weekAtHome: 'Buiten thuis is geen plek vastgelegd.',
            weekLongestHours: 'Buiten je vaste plekken was je het langst hier: {place}, {day}, {count} uur. | Buiten je vaste plekken was je het langst hier: {place}, {day}, {count} uur.',
            weekLongestMinutes: 'Buiten je vaste plekken was je het langst hier: {place}, {day}, {count} minuut. | Buiten je vaste plekken was je het langst hier: {place}, {day}, {count} minuten.',
            weekFarthest: 'Tot {distance} van huis.'
        },
        modes: {
            WALK: 'te voet',
            RUNNING: 'hardlopend',
            BICYCLE: 'per fiets',
            CAR: 'met de auto',
            MOTORCYCLE: 'met de motor',
            PUBLIC_TRANSPORT: 'met het openbaar vervoer',
            TRAIN: 'met de trein',
            FLIGHT: 'met het vliegtuig',
            BOAT: 'met de boot'
        },
        firstCountry: 'Eerste vastgelegde bezoek aan {name}',
        firstCity: 'Eerste vastgelegde bezoek aan {name}',
        home: 'Thuis',
        flag: 'Vlag van {country}',
        zone: 'Lokale datums in {zone}',
        zoneFallback: 'Datums in je profieltijdzone, {zone}; de lokale tijdzone is onbekend',
        actions: {
            openDays: 'Die dagen openen',
            openDay: 'Die dag openen',
            openTrip: 'Reis openen',
            openLabel: 'Label openen',
            viewVisits: 'Bezoeken bekijken',
            more: 'Meer opties voor {headline}'
        },
        photosFailed: 'Foto’s konden niet worden geladen',
        seeAllPhotos: 'De foto bekijken | Alle {count} foto’s bekijken',
        seeManyPhotos: 'Alle foto’s bekijken ({count}+)',
        retryPhotos: 'Opnieuw',
        photoAlt: 'Foto uit {headline}'
    },
    hide: {
        memory: 'Deze herinnering verbergen',
        place: 'Geen herinneringen uit {label} tonen',
        dates: 'Herinneringen uit deze datums verbergen…',
        hidden: 'Herinnering verborgen.',
        undo: 'Ongedaan maken',
        failed: 'De herinnering kon niet worden verborgen',
        datesTitle: 'Herinneringen uit deze datums verbergen',
        datesText: 'Herinneringen die deze datums raken worden niet getoond. Er wordt niets verwijderd.',
        datesConfirm: 'Verbergen',
        cancel: 'Annuleren'
    },
    hiddenList: {
        title: 'Verborgen herinneringen',
        description: 'Herinneringen die bij deze regels passen worden niet getoond. Zichtbaar maken brengt ze terug; er is niets verwijderd.',
        empty: 'Je hebt geen herinneringen verborgen.',
        unhide: 'Zichtbaar maken',
        failed: 'De regel kon niet worden verwijderd',
        close: 'Sluiten',
        kinds: {
            MEMORY: 'Herinnering',
            EVENT: 'Herinnering',
            PLACE: 'Plek',
            CITY: 'Stad',
            COUNTRY: 'Land',
            DATES: 'Datums'
        }
    }
}
