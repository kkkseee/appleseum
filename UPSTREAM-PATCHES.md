# Наши правки поверх `hyperion-cs/appleseum` (памятка для будущих обновлений)

Форк: `kkkseee/appleseum` (ветка `dev`).
База апстрима: коммит `2c5b9a7` (13.12.2026, соответствует релизу v1.2.1).
Правки фич вынесены в отдельный diff: `patches/fibeo-features.patch`
(пути `applekit/`, `backend/`, `frontend/`; workflow `.github/workflows/build-fork.yml`
в патч не входит — он наш, форковый).

## Что добавлено (новые файлы — переносить копированием)

| Файл | Назначение |
|---|---|
| `applekit/acquire.go` | Публичный API `(*Client).Acquire(ctx, appId)`, константы статусов, ошибки `ErrAppNotFree`, `ErrAppPriceUnknown` |
| `applekit/appstore_id.go` | `ParseAppStoreId` — разбор `id(\d+)` из ссылки `apps.apple.com` / `itunes.apple.com` или числового ID (только `https`) |
| `applekit/internal/storekit/acquire.go` | Реализация `buyProduct`: проверка бесплатной цены через публичный lookup, XML-plist запрос, разбор ответа/ошибок/AMD-действий |
| `applekit/internal/storekit/acquire_test.go` | Unit-тесты через `applebackemu` (бесплатное, платное, неизвестная цена, `already_owned`, истёкшая сессия, ошибки, не-Apple URL) |
| `applekit/appstore_id_test.go` | Тесты разбора ссылок и ID |
| `backend/internal/db/migrations/006.sql` | Таблица `pinned_sessions` (сохранённые сессии), `PRAGMA user_version=6` |
| `backend/internal/db/pinned_sessions.go` | SQL-методы сохранённых сессий: `ListPinnedSessions`, `ReadPinnedSession`, `PinSession`, `SyncPinnedSession`, `UpdatePinnedSessionSecrets`, `UnpinSession`, `UnpinOwnerSession`, `HasPinnedSession`, `SwitchToPinnedSession` |
| `backend/internal/db/pinned_sessions_test.go` | Тест БД: сохранение, изоляция scope, синхронизация, переключение, снятие с сохранения |
| `backend/internal/wire/accounts.go` | JSON-типы и валидация: `SavedAccount`, `SavedAccounts`, `PinRequest`, `SwitchRequest`, `AcquireRequest`, `AcquireResponse` |
| `backend/internal/session/accounts.go` | Операции workspace: `SavedAccounts`, `PinAccount`, `SwitchAccount`, синхронизация сохранённой сессии `syncPinned` |
| `backend/internal/session/acquire.go` | `AcquireApp` для активной или сохранённой сессии; проверка «уже куплено» по каталогу; маппинг ошибок; сохранение обновлённых секретов pinned-сессии |
| `backend/internal/api/accounts.go` | HTTP-обработчики `/api/accounts/saved`, `/api/accounts/pin`, `/api/accounts/switch` |
| `backend/internal/api/acquire.go` | HTTP-обработчик `/api/appstore/acquire` |
| `backend/integr_test/accounts_test.go` | Интеграционные тесты сохранённых сессий и acquire-эндпоинта |
| `frontend/src/components/SavedAccountsPanel.vue` | UI: переключатель «Сохранить сессию» и список сохранённых аккаунтов с кнопками «Переключиться» / «Убрать» |

## Минимальные правки в существующих файлах

| Файл | Что изменено |
|---|---|
| `applekit/internal/ams/bag.go` | Поле `Bag.BuyProductURL` (`json:"buyProduct"`), проверка `httpx.IsAppleUrl` для него в `ParseBag` |
| `applekit/internal/applebackemu/bag.go` | В тестовый `BagJson` добавлен `buyProduct` |
| `backend/internal/account/session.go` | Опциональный интерфейс `AcquireSession` (как `CatalogCacheSession`), чтобы не ломать фейковые сессии в тестах |
| `backend/internal/db/database.go` | `schemaVersion = 6` |
| `backend/internal/fault/fault.go` | Коды `AppNotFree` (`app_not_free`) и `AppPriceUnknown` (`app_price_unknown`) |
| `backend/internal/api/respond.go` | HTTP-статусы: `app_not_free` → 422, `app_price_unknown` → 502 |
| `backend/internal/api/routes.go` | 4 новых маршрута (см. ниже) |
| `backend/internal/session/apple.go` | В `Workspace.save` после успешной записи сессии вызывается `syncPinned(ctx)` — сохранённая сессия остаётся свежей |
| `backend/internal/session/login.go` | В `Workspace.install` вызывается `syncPinned(ctx)` (обновление/повторный вход в сохранённый аккаунт) |
| `frontend/src/api/types.ts` | Перегенерирован `go run ./backend/cmd/api-types` (не править руками!) |
| `frontend/src/api/credentials.ts` | `/appstore/acquire` добавлен в `appleActions` (X-Session-Key в публичном режиме) |
| `frontend/src/i18n/groups/profile.ts`, `errors.ts` | Строки ru/en для новых элементов и ошибок |
| `frontend/src/views/ProfileView.vue` | Встроен `SavedAccountsPanel`, событие `refresh` |
| `frontend/src/views/LoginView.vue` | Встроен `SavedAccountsPanel` под формой входа (для входа в сохранённый аккаунт после выхода) |
| `frontend/src/app/App.vue` | `ProfileView @refresh="session.refresh"` |

## Инварианты безопасности (не ослаблять при переносе!)

1. **Только Apple и только https.** Все новые запросы идут через `s.Client` (uTLS-транспорт `httpx`, который сам запрещает не-https). `buyProduct`-адрес из bag проверяется `httpx.IsAppleUrl` и в `ams.ParseBag`, и в `buyProductEndpoint`; при отсутствии в bag строится только `https://[p<Pod>-]buy.itunes.apple.com/WebObjects/MZBuy.woa/wa/buyProduct`. Lookup цены — `https://itunes.apple.com/lookup`. `http.DefaultClient` / `http.Get` не используются.
2. **Acquire — только бесплатные приложения.** Перед любым запросом `buyProduct` вызывается `confirmFreePrice`: публичный lookup по стране storefront аккаунта; цена должна быть явно `0`. Платное → `ErrAppNotFree`, цена не подтверждена/приложения нет в lookup → `ErrAppPriceUnknown`; запрос покупки в этих случаях не отправляется (это проверяют тесты `TestAcquireRejectsPaidAppWithoutPurchaseRequest`, `TestAcquireRejectsUnknownPriceWithoutPurchaseRequest`).
3. **Никаких паролей в открытом виде.** `pinned_sessions.secrets` — тот же зашифрованный AES-GCM блоб, что лежит в `sessions.secrets` (шифруется ключом рабочей области `account.Seal(key, sessionId, ...)`). В JSON отдаются только `session_id`, `email`, `name`, `country`, `storefront`, `pinned` (+ `active_session_id` на верхнем уровне).
4. **Logout и переключение не стирают сохранённое.** `db.Logout` по-прежнему чистит только `sessions.secrets`; `SwitchToPinnedSession` трогает только активную строку `sessions`, нужный `devices.account_id` и отменяет активные загрузки прежнего аккаунта; строки других `pinned_sessions` не удаляются.
5. **Изоляция по рабочей области.** `pinned_sessions.scope_id` = `w.Id` (`local` в локальном режиме, id браузерной сессии в публичном). Чужой scope в `ReadPinnedSession`/`ListPinnedSessions` не виден.
6. **Только бесплатные лицензии;** никаких `pricingParameters` вроде платных/подписочных — используется `STDQ`, `price: "0"`, `buyWithoutAuthorization: "true"`.

## Протокол `buyProduct` (как реализовано в `storekit/acquire.go`)

- URL: `s.amd.Bag.BuyProductURL` (ключ bag `buyProduct`); иначе `https://<buyHost>/WebObjects/MZBuy.woa/wa/buyProduct`, где `buyHost` = `p<Pod>-buy.itunes.apple.com` при заданном Pod, иначе `buy.itunes.apple.com`. В query добавляется `guid`.
- Метод POST, тело — XML plist, `Content-Type: application/x-www-form-urlencoded; charset=utf-8` (как в `volumeStoreDownload`), заголовки: `iCloud-DSID`, `X-Dsid`, `X-Apple-Store-Front`, `X-Token`; при наличии AMD-провайдера — метаданные Configurator + `X-Apple-AMD`/`X-Apple-AMD-M` (и до 6 повторов по `X-Apple-AMD-Action`, как в `dispatch.go`).
- Поля plist: `appExtVrsId: "0"`, `buyWithoutAuthorization: "true"`, `creditDisplay: ""`, `guid`, `hasAskedToFulfillPreorder: "true"`, `hasBeenAuthedForBuy: "true"`, `hasDoneAgeCheck: "true"`, `kbsync` (из `s.kbsync(ctx)`), `needDiv: "0"`, `origPage: "Software-<id>"`, `origPageLocation: "Buy"`, `price: "0"`, `pricingParameters: "STDQ"`, `productType: "C"`, `salableAdamId`, `serialNumber` (как `deviceSerialNumber(guid)` из `dispatch.go`).
- Ответ: `jingleDocType == "purchaseSuccess"` и `status == 0` → `acquired`; `failureType == "5002"` или HTTP 500 → `already_owned`; `failureType` 2034/2042/1008 или `Your password has changed.` → `*SessionRejection` (обёртка `ErrSessionExpired`, чтобы сработал штатный повторный вход); `HTTP 401`/403 `authentication` → `ErrSessionExpired`; иначе понятная ошибка.
- Уже куплено также проверяется до запроса: `CatalogName(ctx, owner, appId)` по таблице `catalog` (если каталог уже обновлялся).

## API

- `GET /api/accounts/saved` → `{"accounts":[{"session_id","email","name","country","storefront","pinned"}],"active_session_id":"..."}`. Активный аккаунт идёт первым с `session_id = active_session_id` (`"local"` в локальном режиме); сохранённые неактивные — со своими `session_id` (UUID).
- `POST /api/accounts/pin` `{"session_id":"local"|"<uuid>","pinned":true|false}` → обновлённый `SavedAccounts`.
- `POST /api/accounts/switch` `{"session_id":"<uuid>"}` → `wire.Account` (email, name, id, country, storefront, signedInAt).
- `POST /api/appstore/acquire` `{"url":"https://apps.apple.com/ru/app/.../id123456789"}` или `{"app_id":"123456789"}`, опционально `"session_id":"<uuid>"` → `{"ok":true,"app_id":"123456789","status":"acquired"|"already_owned","account_email":"..."}`. Доступ `owner`, `keyRequired` (в публичном режиме нужен `X-Session-Key`).
- Как скачивать `.ipa` после добавления: `POST /api/catalog/refresh` (202) → дождаться в `GET /api/state` `catalog.status == "ready"` → `POST /api/downloads` с телом `{"selection":{"ids":["123456789"]},"versions":[]}` (202); прогресс и список файлов — `GET /api/library`. Каталог обновляется отдельно, потому что `Acquire` только получает лицензию.

## Как переносить на новый релиз апстрима

1. `git fetch origin` (апстрим) → создать ветку от тега/коммита апстрима в форке (или смёржить апстрим в `dev`).
2. Попробовать применить патч: `git apply --3way patches/fibeo-features.patch`
   (или `git am`/`git cherry-pick` — в патче только рабочие файлы, без workflow).
3. Если апстрим изменил затронутые функции, сверить вручную по списку «Минимальные правки» выше; новые файлы копируются целиком.
4. Перегенерировать типы фронтенда: `go run ./backend/cmd/api-types` (CI проверяет `--check`, руками `types.ts` не править).
5. Прогнать проверки:
   - `cd applekit && go test ./... -count=1`
   - `go test -p 1 ./backend/... ./scripts/... -count=1`
   - `npm ci --prefix frontend && npm test --prefix frontend && node scripts/frontend_check_ui.js`
   - `APPLESEUM_VERSION=<ver> node scripts/backend_build.js --frontend-only`
6. Закоммитить в `kkkseee/appleseum` и запустить `build-fork.yml` (dispatch с версией, например `1.2.2-fork.1`): prepare → test → build (windows-amd64, linux-amd64, linux-arm64), артефакты только в GitHub Actions.
7. При изменении схемы БД: новые миграции — только новым файлом `migrations/00N.sql` + `schemaVersion = N`; существующие не переписывать (у пользователей уже есть `metadata.db`).

## Проверка на реальном роутере (заметки)

- Бинарник для Flint 4 — артефакт `appleseum-linux-arm64` (не выкладывать, пока соседние задачи используют `/www_apps/cgi-bin/appleseum`).
- Для реального `buyProduct` нужен живой signed-in аккаунт Apple ID в Appleseum; ключи/пароль в репозиторий и логи не писать.
