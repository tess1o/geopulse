/**
 * Memories (German). See en/memories.js.
 */
export default {
    page: {
        title: 'Erinnerungen',
        headline: 'Diese Woche in deiner Vergangenheit',
        weekOf: 'Woche vom {date}',
        summary: '{count} Erinnerung aus {years} | {count} Erinnerungen aus {years}',
        previousWeek: 'Vorherige Woche',
        nextWeek: 'Nächste Woche',
        chooseWeek: 'Woche wählen',
        chooseWeekTitle: 'Zu einer Woche gehen',
        chooseWeekText: 'Wähle einen beliebigen Tag: Erinnerungen zeigt seine Woche, ab dem Sonntag davor.',
        thisWeek: 'Diese Woche',
        hiddenList: 'Ausgeblendete Erinnerungen',
        getWeekly: 'Jeden Sonntag erhalten',
        loading: 'Rückschau wird erstellt…'
    },
    empty: {
        noHistoryTitle: 'Erinnerungen brauchen aufgezeichnete Daten',
        noHistoryText: 'Importiere deinen Standortverlauf oder starte das Tracking, dann erscheinen hier vergangene Momente.',
        importData: 'Daten importieren',
        setUpTracking: 'Tracking einrichten',
        firstYearTitle: 'Deine ersten Erinnerungen kommen am {date}',
        firstYearText: 'Erinnerungen blicken mindestens ein Jahr zurück. Bis dahin zeigen Zeitachse und Rückblick, was du aufgezeichnet hast.',
        openTimeline: 'Zeitachse öffnen',
        openRewind: 'Rückblick öffnen',
        quietTitle: 'In früheren Jahren wurde in dieser Woche nichts aufgezeichnet',
        quietText: 'Die nächste Ausgabe erscheint am {date}.',
        allHiddenTitle: 'Deine ausgeblendeten Erinnerungen haben diese Woche alles herausgefiltert',
        allHiddenText: 'Du kannst sie jederzeit wieder einblenden.',
        manageHidden: 'Ausgeblendete Erinnerungen verwalten'
    },
    error: {
        title: 'Erinnerungen konnten nicht geladen werden',
        retry: 'Erneut versuchen'
    },
    card: {
        kinds: {
            JOURNEY: 'Reise',
            LONG_TRIP: 'Lange Fahrt',
            CITY_VISIT: 'Stadtbesuch',
            PLACE_VISIT: 'Besuch',
            NOTE: 'Notiz',
            NAMED_TRIP: 'Reiseplan',
            LABEL: 'Label',
            FIRST_COUNTRY: 'Erster aufgezeichneter Besuch',
            FIRST_CITY: 'Erster aufgezeichneter Besuch',
            PLACE: 'Wiederentdecken',
            WEEK: 'Woche'
        },
        onThisDay: 'Heute vor {count} Jahr | Heute vor {count} Jahren',
        thisWeek: 'Diese Woche vor {count} Jahr | Diese Woche vor {count} Jahren',
        yearsAgo: 'vor {count} Jahr | vor {count} Jahren',
        earlier: '{count} Jahr früher | {count} Jahre früher',
        weekAgo: 'Deine Woche vor einem Jahr | Deine Woche vor {count} Jahren',
        weekEarlier: 'Deine Woche ein Jahr früher | Deine Woche {count} Jahre früher',
        story: {
            nightsAway: 'Du warst {count} Nacht unterwegs. | Du warst {count} Nächte unterwegs.',
            atLeastNightsAway: 'Du warst mindestens {count} Nacht unterwegs. | Du warst mindestens {count} Nächte unterwegs.',
            dayOut: 'Ein Tagesausflug, am selben Tag zurück.',
            travel: '{distance} aufgezeichnete Strecke.',
            travelBy: '{distance} aufgezeichnete Strecke, vor allem {mode}.',
            fromHome: '{distance} von zu Hause.',
            hoursHere: 'Du warst {count} Stunde hier. | Du warst {count} Stunden hier.',
            minutesHere: 'Du warst {count} Minute hier. | Du warst {count} Minuten hier.',
            longTrip: 'Eine Fahrt über {distance}.',
            longTripBy: 'Eine Fahrt über {distance}, {mode}.',
            firstCountry: 'Dein erster aufgezeichneter Tag in diesem Land.',
            firstCity: 'Dein erster aufgezeichneter Tag in dieser Stadt.',
            started: 'Begonnen am {date}.',
            rediscover: 'Du warst hier an {count} Tag zwischen {from} und {to}. | Du warst hier an {count} Tagen zwischen {from} und {to}.',
            noVisitSince: 'Seitdem kein Besuch aufgezeichnet.',
            weekPlaces: 'Du warst an {count} Ort. | Du warst an {count} Orten.',
            weekAtHome: 'Außer zu Hause wurde kein Ort aufgezeichnet.',
            weekLongestHours: 'Abseits deiner üblichen Orte am längsten: {place}, {day}, {count} Stunde. | Abseits deiner üblichen Orte am längsten: {place}, {day}, {count} Stunden.',
            weekLongestMinutes: 'Abseits deiner üblichen Orte am längsten: {place}, {day}, {count} Minute. | Abseits deiner üblichen Orte am längsten: {place}, {day}, {count} Minuten.',
            weekFarthest: 'Bis zu {distance} von zu Hause.'
        },
        modes: {
            WALK: 'zu Fuß',
            RUNNING: 'laufend',
            BICYCLE: 'mit dem Fahrrad',
            CAR: 'mit dem Auto',
            MOTORCYCLE: 'mit dem Motorrad',
            PUBLIC_TRANSPORT: 'mit öffentlichen Verkehrsmitteln',
            TRAIN: 'mit dem Zug',
            FLIGHT: 'mit dem Flugzeug',
            BOAT: 'mit dem Boot'
        },
        firstCountry: 'Erster aufgezeichneter Besuch in {name}',
        firstCity: 'Erster aufgezeichneter Besuch in {name}',
        home: 'Zuhause',
        flag: 'Flagge: {country}',
        zone: 'Lokale Daten in {zone}',
        zoneFallback: 'Daten in deiner Profilzeitzone, {zone}; die lokale Zeitzone ist unbekannt',
        actions: {
            openDays: 'Diese Tage öffnen',
            openDay: 'Diesen Tag öffnen',
            openTrip: 'Reise öffnen',
            openLabel: 'Label öffnen',
            viewVisits: 'Besuche ansehen',
            more: 'Weitere Optionen für {headline}'
        },
        photosFailed: 'Fotos konnten nicht geladen werden',
        seeAllPhotos: 'Das Foto ansehen | Alle {count} Fotos ansehen',
        seeManyPhotos: 'Alle Fotos ansehen ({count}+)',
        retryPhotos: 'Erneut versuchen',
        photoAlt: 'Foto aus {headline}'
    },
    hide: {
        memory: 'Diese Erinnerung ausblenden',
        place: 'Keine Erinnerungen aus {label} zeigen',
        dates: 'Erinnerungen aus diesen Tagen ausblenden…',
        hidden: 'Erinnerung ausgeblendet.',
        undo: 'Rückgängig',
        failed: 'Die Erinnerung konnte nicht ausgeblendet werden',
        datesTitle: 'Erinnerungen aus diesen Tagen ausblenden',
        datesText: 'Erinnerungen, die diese Tage berühren, werden nicht angezeigt. Es wird nichts gelöscht.',
        datesConfirm: 'Ausblenden',
        cancel: 'Abbrechen'
    },
    hiddenList: {
        title: 'Ausgeblendete Erinnerungen',
        description: 'Erinnerungen, die zu diesen Regeln passen, werden nicht angezeigt. Wieder einblenden holt sie zurück; nichts wurde gelöscht.',
        empty: 'Du hast keine Erinnerungen ausgeblendet.',
        unhide: 'Einblenden',
        failed: 'Die Regel konnte nicht entfernt werden',
        close: 'Schließen',
        kinds: {
            MEMORY: 'Erinnerung',
            EVENT: 'Erinnerung',
            PLACE: 'Ort',
            CITY: 'Stadt',
            COUNTRY: 'Land',
            DATES: 'Zeitraum'
        }
    }
}
