/** Connecting the iPhone app (Dutch). */
export default {
    openApp: 'Openen in GeoPulse',
    notInstalled: 'Hebt u de app nog niet?',
    installGuide: 'Zo installeert u de app',
    done: 'Gereed',
    newCode: 'Nieuwe QR-code',
    tryAgain: 'Opnieuw proberen',
    failed: 'De app kon niet worden verbonden. Probeer het opnieuw.',
    demoDisabled: 'De app verbinden is uitgeschakeld in de demomodus.',
    approved: 'Toegestaan. Wachten op de iPhone…',
    completed: 'Aangemeld als {email}. Rond het af in GeoPulse.',
    denied: 'De verbinding is geweigerd.',
    expired: 'Deze QR-code is al gebruikt of verlopen.',
    card: {
        title: 'GeoPulse voor iPhone',
        description: 'Verbind de app met dit account. U hoeft geen serveradres of wachtwoord te typen.',
        button: 'iPhone verbinden',
        connected: 'iPhone verbonden · laatste contact: {time}',
        connectedMany: '{count} iPhones verbonden · laatste contact: {time}',
        waiting: 'iPhone verbonden · nog geen locaties verzonden. Start de opname in GeoPulse op de iPhone.',
        silent: 'iPhone verbonden, maar laatste contact: {time}. Open GeoPulse op de iPhone en controleer of de opname aanstaat.',
        another: 'Nog een iPhone verbinden',
        manage: 'Toegang beheren'
    },
    dialog: {
        title: 'iPhone verbinden'
    },
    phone: {
        description: 'Opent de GeoPulse-app en verbindt deze met dit account.'
    },
    scan: {
        description: 'Scan met de camera van de iPhone of met Scan QR Code in GeoPulse.',
        qrLabel: 'QR-code om de iPhone-app te verbinden',
        enterAddress: 'Voer een adres in om de QR-code te krijgen.',
        addressLabel: 'Serveradres',
        addressHint: 'Via dit adres bereikt de iPhone GeoPulse.',
        addressInvalid: 'Voer een adres in zoals https://geopulse.example.com.',
        loopback: 'De iPhone kan dit adres niet bereiken, het werkt alleen op deze computer. Voer het adres in waarmee u GeoPulse op andere apparaten opent.',
        unencrypted: 'Dit adres is niet versleuteld (HTTP). Anderen op hetzelfde netwerk kunnen de aanmelding en uw gegevens meelezen.',
        copyLink: 'Installatielink kopiëren',
        linkCopied: 'Installatielink gekopieerd',
        copyFailed: 'De link kon niet worden gekopieerd'
    },
    confirm: {
        question: 'Een iPhone wil verbinding maken. Toont deze dit nummer?',
        hint: 'Toont uw iPhone een ander nummer of geen nummer, kies dan Weigeren.',
        allow: 'Toestaan',
        deny: 'Weigeren'
    },
    landing: {
        title: 'GeoPulse verbinden',
        description: 'Verbind de GeoPulse-app met {server}.',
        notIphone: 'Open deze pagina op uw iPhone.',
        afterInstall: 'Kom daarna terug naar deze pagina of scan de QR-code opnieuw.'
    },
    authorize: {
        title: 'GeoPulse verbinden',
        description: 'De GeoPulse-app met {server} verbinden als {email}?',
        connect: 'Verbinden',
        cancel: 'Annuleren',
        notFromApp: 'Open deze pagina vanuit de GeoPulse-app.'
    }
}
