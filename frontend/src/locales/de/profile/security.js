/**
 * Security tab: password form (German).
 */
export default {
    title: 'Sicherheit',
    description: 'Verwalte Passwörter, verknüpfte Anmeldemethoden und API-Zugriff.',
    changePasswordHeading: 'Passwort ändern',
    setPasswordHeading: 'Passwort festlegen',
    changePasswordDescription: 'Ändere das Passwort, mit dem du dich anmeldest.',
    setPasswordDescription: 'Füge ein Passwort als Anmeldemethode für dein Konto hinzu.',
    currentPassword: {
        title: 'Aktuelles Passwort',
        description: 'Bestätige dein bisheriges Passwort.',
        placeholder: 'Aktuelles Passwort eingeben'
    },
    newPassword: {
        title: 'Neues Passwort',
        description: 'Mindestens sechs Zeichen.',
        placeholder: 'Neues Passwort eingeben'
    },
    confirmPassword: {
        title: 'Neues Passwort bestätigen',
        description: 'Gib das neue Passwort noch einmal ein.',
        placeholder: 'Neues Passwort wiederholen'
    },
    cancel: 'Abbrechen',
    changePasswordSubmit: 'Passwort ändern',
    setPasswordSubmit: 'Passwort festlegen',
    deleteAccount: {
        heading: 'Konto löschen',
        description: 'Lösche dein Konto und alle Daten darin endgültig.',
        button: 'Konto löschen…',
        dialogTitle: 'Dein Konto löschen?',
        warning: 'Dadurch werden dein Standortverlauf, deine Zeitleiste, Reisen, Favoriten, Freigaben und Einstellungen gelöscht, und du wirst überall abgemeldet. Das lässt sich nicht rückgängig machen. Exportiere deine Daten vorher, wenn du sie behalten möchtest.',
        passwordLabel: 'Gib zur Bestätigung dein Passwort ein',
        emailLabel: 'Gib zur Bestätigung {email} ein',
        confirm: 'Mein Konto löschen',
        wrongPassword: 'Das Passwort ist falsch.',
        failed: 'Das Konto konnte nicht gelöscht werden.',
        done: {
            title: 'Konto gelöscht',
            detail: 'Du bist abgemeldet. Deine Daten werden vom Server entfernt.'
        }
    },
    validation: {
        currentRequired: 'Aktuelles Passwort ist erforderlich',
        newRequired: 'Neues Passwort ist erforderlich',
        newTooShort: 'Das Passwort muss mindestens 6 Zeichen lang sein',
        confirmRequired: 'Bitte bestätige dein neues Passwort',
        mismatch: 'Die Passwörter stimmen nicht überein'
    }
}
