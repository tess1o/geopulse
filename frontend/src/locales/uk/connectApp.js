/** Connecting the iPhone app (Ukrainian). */
export default {
    openApp: 'Відкрити в GeoPulse',
    notInstalled: 'Ще не маєте застосунку?',
    installGuide: 'Як встановити',
    done: 'Готово',
    newCode: 'Новий QR-код',
    tryAgain: 'Спробувати ще раз',
    failed: 'Не вдалося підключити застосунок. Спробуйте ще раз.',
    demoDisabled: 'Підключення застосунку вимкнено в демо-режимі.',
    approved: 'Дозволено. Очікуємо на iPhone…',
    completed: 'Вхід виконано як {email}. Завершіть у GeoPulse.',
    denied: 'Підключення відхилено.',
    expired: 'Цей QR-код уже використано або його термін дії минув.',
    card: {
        title: 'GeoPulse для iPhone',
        description: 'Підключіть застосунок до цього облікового запису. Не потрібно вводити адресу сервера чи пароль.',
        button: 'Підключити iPhone',
        connected: 'iPhone підключено · останній зв’язок: {time}',
        connectedMany: 'Підключено iPhone: {count} · останній зв’язок: {time}',
        waiting: 'iPhone підключено · геодані ще не надходили. Увімкніть запис у GeoPulse на iPhone.',
        silent: 'iPhone підключено, але останній зв’язок: {time}. Відкрийте GeoPulse на iPhone і перевірте, чи ввімкнено запис.',
        another: 'Підключити ще один iPhone',
        manage: 'Керувати доступом'
    },
    dialog: {
        title: 'Підключення iPhone'
    },
    phone: {
        description: 'Відкриває застосунок GeoPulse і підключає його до цього облікового запису.'
    },
    scan: {
        description: 'Відскануйте камерою iPhone або кнопкою Scan QR Code у GeoPulse.',
        qrLabel: 'QR-код для підключення застосунку на iPhone',
        enterAddress: 'Введіть адресу, щоб отримати QR-код.',
        addressLabel: 'Адреса сервера',
        addressHint: 'За цією адресою iPhone звертатиметься до GeoPulse.',
        addressInvalid: 'Введіть адресу на кшталт https://geopulse.example.com.',
        loopback: 'iPhone не може відкрити цю адресу, вона працює лише на цьому комп\'ютері. Введіть адресу, за якою ви відкриваєте GeoPulse з інших пристроїв.',
        unencrypted: 'Ця адреса не зашифрована (HTTP). Інші користувачі тієї ж мережі можуть перехопити вхід і ваші дані.',
        copyLink: 'Копіювати посилання',
        linkCopied: 'Посилання скопійовано',
        copyFailed: 'Не вдалося скопіювати посилання'
    },
    confirm: {
        question: 'iPhone хоче підключитися. Чи показує він це число?',
        hint: 'Якщо ваш iPhone показує інше число або не показує жодного, виберіть «Відхилити».',
        allow: 'Дозволити',
        deny: 'Відхилити'
    },
    landing: {
        title: 'Підключення GeoPulse',
        description: 'Підключіть застосунок GeoPulse до {server}.',
        notIphone: 'Відкрийте цю сторінку на iPhone.',
        afterInstall: 'Потім поверніться на цю сторінку або відскануйте QR-код ще раз.'
    },
    authorize: {
        title: 'Підключення GeoPulse',
        description: 'Підключити застосунок GeoPulse до {server} як {email}?',
        connect: 'Підключити',
        cancel: 'Скасувати',
        notFromApp: 'Відкрийте цю сторінку із застосунку GeoPulse.'
    }
}
