/**
 * Security tab (Ukrainian).
 *
 * DRAFT: machine-drafted translations, pending native-speaker review.
 */
export default {
    title: 'Безпека',
    description: 'Керуйте паролями, підключеними способами входу та доступом до API.',
    changePasswordHeading: 'Змінити пароль',
    setPasswordHeading: 'Встановити пароль',
    changePasswordDescription: 'Оновіть пароль, який використовується для входу в обліковий запис.',
    setPasswordDescription: 'Додайте пароль як спосіб входу у ваш обліковий запис.',
    currentPassword: {
        title: 'Поточний пароль',
        description: 'Підтвердьте свій поточний пароль.',
        placeholder: 'Введіть поточний пароль'
    },
    newPassword: {
        title: 'Новий пароль',
        description: 'Використовуйте щонайменше шість символів.',
        placeholder: 'Введіть новий пароль'
    },
    confirmPassword: {
        title: 'Підтвердьте новий пароль',
        description: 'Введіть той самий новий пароль ще раз.',
        placeholder: 'Підтвердьте новий пароль'
    },
    cancel: 'Скасувати',
    changePasswordSubmit: 'Змінити пароль',
    setPasswordSubmit: 'Встановити пароль',
    deleteAccount: {
        heading: 'Видалення акаунта',
        description: 'Назавжди видалити ваш акаунт і всі його дані.',
        button: 'Видалити акаунт…',
        dialogTitle: 'Видалити ваш акаунт?',
        warning: 'Буде видалено історію місцезнаходжень, хронологію, подорожі, улюблені місця, спільні доступи й налаштування, а всі сеанси завершаться. Скасувати це неможливо. Якщо хочете зберегти дані, спершу експортуйте їх.',
        passwordLabel: 'Введіть пароль для підтвердження',
        emailLabel: 'Введіть {email} для підтвердження',
        confirm: 'Видалити мій акаунт',
        wrongPassword: 'Неправильний пароль.',
        failed: 'Не вдалося видалити акаунт.',
        done: {
            title: 'Акаунт видалено',
            detail: 'Ви вийшли з акаунта. Ваші дані видаляються із сервера.'
        }
    },
    validation: {
        currentRequired: 'Поточний пароль обовʼязковий',
        newRequired: 'Новий пароль обовʼязковий',
        newTooShort: 'Пароль має містити щонайменше 6 символів',
        confirmRequired: 'Підтвердьте новий пароль',
        mismatch: 'Паролі не збігаються'
    }
}
