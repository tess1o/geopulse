/** Connecting the iPhone app (German). */
export default {
    openApp: 'In GeoPulse öffnen',
    notInstalled: 'Hast du die App noch nicht?',
    installGuide: 'So installierst du sie',
    done: 'Fertig',
    newCode: 'Neuer QR-Code',
    tryAgain: 'Erneut versuchen',
    failed: 'Die App konnte nicht verbunden werden. Bitte versuche es erneut.',
    demoDisabled: 'Das Verbinden der App ist im Demo-Modus deaktiviert.',
    approved: 'Zugelassen. Warte auf das iPhone…',
    completed: 'Angemeldet als {email}. Schließe die Einrichtung in GeoPulse ab.',
    denied: 'Die Verbindung wurde abgelehnt.',
    expired: 'Dieser QR-Code wurde bereits verwendet oder ist abgelaufen.',
    card: {
        title: 'GeoPulse für iPhone',
        description: 'Verbinde die App mit diesem Konto. Du musst weder Serveradresse noch Passwort eingeben.',
        button: 'iPhone verbinden',
        connected: 'iPhone verbunden · letzter Kontakt: {time}',
        connectedMany: '{count} iPhones verbunden · letzter Kontakt: {time}',
        waiting: 'iPhone verbunden · noch keine Standorte gesendet. Starte die Aufzeichnung in GeoPulse auf dem iPhone.',
        silent: 'iPhone verbunden, aber letzter Kontakt: {time}. Öffne GeoPulse auf dem iPhone und prüfe, ob die Aufzeichnung läuft.',
        another: 'Weiteres iPhone verbinden',
        manage: 'Zugriff verwalten'
    },
    dialog: {
        title: 'iPhone verbinden'
    },
    phone: {
        description: 'Öffnet die GeoPulse-App und verbindet sie mit diesem Konto.'
    },
    scan: {
        description: 'Scanne den Code mit der iPhone-Kamera oder mit Scan QR Code in GeoPulse.',
        qrLabel: 'QR-Code zum Verbinden der iPhone-App',
        enterAddress: 'Gib eine Adresse ein, um den QR-Code zu erhalten.',
        addressLabel: 'Serveradresse',
        addressHint: 'Unter dieser Adresse erreicht das iPhone GeoPulse.',
        addressInvalid: 'Gib eine Adresse wie https://geopulse.example.com ein.',
        loopback: 'Das iPhone kann diese Adresse nicht erreichen, sie funktioniert nur auf diesem Computer. Gib die Adresse ein, unter der du GeoPulse von anderen Geräten öffnest.',
        unencrypted: 'Diese Adresse ist nicht verschlüsselt (HTTP). Andere im selben Netzwerk könnten die Anmeldung und deine Daten mitlesen.',
        copyLink: 'Einrichtungslink kopieren',
        linkCopied: 'Einrichtungslink kopiert',
        copyFailed: 'Der Link konnte nicht kopiert werden'
    },
    confirm: {
        question: 'Ein iPhone möchte sich verbinden. Zeigt es diese Zahl an?',
        hint: 'Wenn dein iPhone eine andere oder keine Zahl zeigt, wähle Ablehnen.',
        allow: 'Zulassen',
        deny: 'Ablehnen'
    },
    landing: {
        title: 'GeoPulse verbinden',
        description: 'Verbinde die GeoPulse-App mit {server}.',
        notIphone: 'Öffne diese Seite auf deinem iPhone.',
        afterInstall: 'Kehre danach zu dieser Seite zurück oder scanne den QR-Code erneut.'
    },
    authorize: {
        title: 'GeoPulse verbinden',
        description: 'Die GeoPulse-App mit {server} als {email} verbinden?',
        connect: 'Verbinden',
        cancel: 'Abbrechen',
        notFromApp: 'Öffne diese Seite aus der GeoPulse-App.'
    }
}
