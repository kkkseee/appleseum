// Account profile.
export const ru = {
  profileCatalog: 'Приложений в каталоге',
  profileCatalogValue: (total: number, delisted: number) =>
    `${total}, из них ${delisted} скрыты в App Store`,
  profileDrmKey: 'DRM-ключ аккаунта (FairPlay)',
  profileDrmReady: 'Получен',
  profileDrmPending: 'Получаем в фоне…',
  profileDrmLimit: 'Не получен: занято 5 / 5 слотов',
  profileDrmFailed: 'Не удалось получить',
  profileDrmAbsent: 'Отсутствует',
  profileDrmRetry: 'Получить',
  profileDrmLimitHint:
    'Освободите слот на другом Mac (App Store / iTunes) и нажмите «Получить» — или импортируйте готовый ключ в Настройках.',
  profileLoading: 'Загружаем данные профиля…',
  profileSignedInAt: 'Вход выполнен',
  profileAutoRelogin: 'Автоматический повторный вход',
  profileAutoReloginOn: 'Включён',
  profileAutoReloginOff: 'Выключен (пароль не сохранён)',
  accountSaveSession: 'Сохранить сессию',
  accountSavedSessionHint:
    'Зашифрованная сессия Apple ID остаётся на сервере после выхода и переключения аккаунта.',
  accountSavedList: 'Сохранённые аккаунты',
  accountActive: 'Активный',
  accountSwitch: 'Переключиться',
  accountUnpin: 'Убрать из сохранённых',
  email: 'Apple ID',
  profileName: 'Имя',
  accountId: 'ID аккаунта',
  country: 'Страна App Store',
}

export const en: typeof ru = {
  profileCatalog: 'Apps in the catalog',
  profileCatalogValue: (total: number, delisted: number) =>
    `${total}, of which ${delisted} are delisted`,
  profileDrmKey: 'Account DRM key (FairPlay)',
  profileDrmReady: 'Ready',
  profileDrmPending: 'Obtaining in background…',
  profileDrmLimit: 'Not obtained: 5 / 5 slots used',
  profileDrmFailed: 'Failed to obtain',
  profileDrmAbsent: 'Absent',
  profileDrmRetry: 'Get',
  profileDrmLimitHint:
    'Free up a slot on another Mac (App Store / iTunes) and click Get — or import an existing key in Settings.',
  profileLoading: 'Loading profile…',
  profileSignedInAt: 'Signed in at',
  profileAutoRelogin: 'Automatic re-sign-in',
  profileAutoReloginOn: 'Enabled',
  profileAutoReloginOff: 'Off (password not saved)',
  accountSaveSession: 'Save session',
  accountSavedSessionHint:
    'The encrypted Apple ID session stays on the server after signing out or switching accounts.',
  accountSavedList: 'Saved accounts',
  accountActive: 'Active',
  accountSwitch: 'Switch',
  accountUnpin: 'Remove from saved',
  email: 'Apple ID',
  profileName: 'Name',
  accountId: 'Account ID',
  country: 'App Store country',
}
