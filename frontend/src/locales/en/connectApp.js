/**
 * Connecting the GeoPulse iPhone app: the card and dialog in Location Sources and Profile > Security, the page the QR
 * code opens (/connect-ios) and the app's consent page (/app/connect-ios/authorize).
 */
export default {
    openApp: 'Open in GeoPulse',
    notInstalled: 'Don\'t have the app yet?',
    installGuide: 'How to install it',
    done: 'Done',
    newCode: 'New QR code',
    tryAgain: 'Try again',
    failed: 'Could not connect the app. Please try again.',
    demoDisabled: 'Connecting the app is disabled in demo mode.',
    approved: 'Allowed. Waiting for the iPhone…',
    completed: 'Signed in as {email}. Finish in GeoPulse.',
    denied: 'The connection was denied.',
    expired: 'This QR code was already used or has expired.',
    card: {
        title: 'GeoPulse for iPhone',
        description: 'Connect the app to this account. No server address or password to type.',
        button: 'Connect iPhone',
        connected: 'iPhone connected · last contact {time}',
        connectedMany: '{count} iPhones connected · last contact {time}',
        waiting: 'iPhone connected · no locations sent yet. Start recording in GeoPulse on the iPhone.',
        silent: 'iPhone connected, but last contact was {time}. Open GeoPulse on the iPhone and check that recording is on.',
        another: 'Connect another iPhone',
        manage: 'Manage access'
    },
    dialog: {
        title: 'Connect iPhone'
    },
    phone: {
        description: 'Opens the GeoPulse app and connects it to this account.'
    },
    scan: {
        description: 'Scan with the iPhone\'s Camera, or with Scan QR Code in GeoPulse.',
        qrLabel: 'QR code that connects the iPhone app',
        enterAddress: 'Enter an address to get the QR code.',
        addressLabel: 'Server address',
        addressHint: 'The iPhone uses this address to reach GeoPulse.',
        addressInvalid: 'Enter an address like https://geopulse.example.com.',
        loopback: 'The iPhone can\'t reach this address, it only works on this computer. Enter the address you open GeoPulse at from other devices.',
        unencrypted: 'This address is not encrypted (HTTP). Others on the same network could read the sign-in and your data.',
        copyLink: 'Copy setup link',
        linkCopied: 'Setup link copied',
        copyFailed: 'Could not copy the link'
    },
    confirm: {
        question: 'An iPhone wants to connect. Does it show this number?',
        hint: 'If your iPhone shows another number or none, choose Deny.',
        allow: 'Allow',
        deny: 'Deny'
    },
    landing: {
        title: 'Connect GeoPulse',
        description: 'Connect the GeoPulse app to {server}.',
        notIphone: 'Open this page on your iPhone.',
        afterInstall: 'Then come back to this page, or scan the QR code again.'
    },
    authorize: {
        title: 'Connect GeoPulse',
        description: 'Connect the GeoPulse app to {server} as {email}?',
        connect: 'Connect',
        cancel: 'Cancel',
        notFromApp: 'Open this page from the GeoPulse app.'
    }
}
