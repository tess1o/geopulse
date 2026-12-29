export default {
    page: {
        title: 'Memories',
        headline: 'This week in your past',
        weekOf: 'Week of {date}',
        summary: '{count} memory from {years} | {count} memories from {years}',
        previousWeek: 'Previous week',
        nextWeek: 'Next week',
        chooseWeek: 'Choose a week',
        chooseWeekTitle: 'Go to a week',
        chooseWeekText: 'Pick any day: Memories shows its week, from the Sunday before it.',
        thisWeek: 'This week',
        hiddenList: 'Hidden memories',
        getWeekly: 'Get these every Sunday',
        loading: 'Looking back…'
    },
    empty: {
        noHistoryTitle: 'Memories need recorded history',
        noHistoryText: 'Import your location history or start tracking, and past moments will show up here.',
        importData: 'Import data',
        setUpTracking: 'Set up tracking',
        firstYearTitle: 'Your first memories arrive on {date}',
        firstYearText: 'Memories look back at least one year. Until then, Timeline and Rewind show what you have recorded.',
        openTimeline: 'Open Timeline',
        openRewind: 'Open Rewind',
        quietTitle: 'Nothing to look back on this week',
        quietText: 'The next edition arrives on {date}.',
        allHiddenTitle: 'Your hidden memories filtered out this week',
        allHiddenText: 'You can unhide them at any time.',
        manageHidden: 'Manage hidden memories'
    },
    error: {
        title: 'Memories could not be loaded',
        retry: 'Try again'
    },
    card: {
        kinds: {
            JOURNEY: 'Journey',
            LONG_TRIP: 'Long trip',
            CITY_VISIT: 'City visit',
            NOTE: 'Note',
            NAMED_TRIP: 'Trip',
            LABEL: 'Label',
            FIRST_COUNTRY: 'First recorded visit',
            FIRST_CITY: 'First recorded visit',
            PLACE: 'Rediscover'
        },
        onThisDay: 'On this day, {count} year ago | On this day, {count} years ago',
        thisWeek: 'This week, {count} year ago | This week, {count} years ago',
        yearsAgo: '{count} year ago | {count} years ago',
        earlier: '{count} year earlier | {count} years earlier',
        story: {
            nightsAway: 'You spent {count} night away. | You spent {count} nights away.',
            atLeastNightsAway: 'You spent at least {count} night away. | You spent at least {count} nights away.',
            dayOut: 'A day out, back home the same day.',
            travel: '{distance} of travel recorded.',
            travelBy: '{distance} of travel recorded, mostly {mode}.',
            fromHome: '{distance} from home.',
            hoursHere: 'You spent {count} hour here. | You spent {count} hours here.',
            minutesHere: 'You spent {count} minute here. | You spent {count} minutes here.',
            longTrip: 'One trip of {distance}.',
            longTripBy: 'One trip of {distance}, {mode}.',
            firstCountry: 'Your first recorded day in this country.',
            firstCity: 'Your first recorded day in this city.',
            started: 'It started on {date}.',
            rediscover: 'You came here on {count} day between {from} and {to}. | You came here on {count} days between {from} and {to}.',
            noVisitSince: 'No visit recorded since then.'
        },
        modes: {
            WALK: 'on foot',
            RUNNING: 'running',
            BICYCLE: 'by bicycle',
            CAR: 'by car',
            MOTORCYCLE: 'by motorcycle',
            PUBLIC_TRANSPORT: 'by public transport',
            TRAIN: 'by train',
            FLIGHT: 'by plane',
            BOAT: 'by boat'
        },
        firstCountry: 'First recorded visit to {name}',
        firstCity: 'First recorded visit to {name}',
        home: 'Home',
        flag: 'Flag of {country}',
        zone: 'Local dates in {zone}',
        zoneFallback: 'Dates in your profile timezone, {zone}; the local timezone is unknown',
        actions: {
            openDays: 'Open those days',
            openDay: 'Open that day',
            openTrip: 'Open trip',
            openLabel: 'Open label',
            viewVisits: 'View visits',
            more: 'More options for {headline}'
        },
        photosFailed: 'Photos could not be loaded',
        seeAllPhotos: 'See the photo | See all {count} photos',
        seeManyPhotos: 'See all photos ({count}+)',
        retryPhotos: 'Retry',
        photoAlt: 'Photo from {headline}'
    },
    hide: {
        memory: 'Hide this memory',
        place: 'Don’t show memories from {label}',
        dates: 'Hide memories from these dates…',
        hidden: 'Memory hidden.',
        undo: 'Undo',
        failed: 'The memory could not be hidden',
        datesTitle: 'Hide memories from these dates',
        datesText: 'Memories overlapping these dates will not be shown. Nothing is deleted.',
        datesConfirm: 'Hide',
        cancel: 'Cancel'
    },
    hiddenList: {
        title: 'Hidden memories',
        description: 'Memories matching these rules are not shown. Unhiding brings them back; nothing was deleted.',
        empty: 'You have not hidden any memories.',
        unhide: 'Unhide',
        failed: 'The rule could not be removed',
        close: 'Close',
        kinds: {
            MEMORY: 'Memory',
            EVENT: 'Memory',
            PLACE: 'Place',
            CITY: 'City',
            COUNTRY: 'Country',
            DATES: 'Dates'
        }
    }
}
