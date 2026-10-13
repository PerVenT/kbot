# Spike — device flow (refresh-токен і конфіденційний клієнт)

Дата: 2026-10-11 · Провайдер: **Authelia 4.39** · Стенд на момент spike: старий Vagrant-стенд (видалений);
конфіг клієнтів `kbot`/`kbot-cli` перенесено в `deploy/platform/oidc/authelia/configuration.yml`

## Питання

1. Чи приймає провайдер **конфіденційний клієнт** (`client_secret_basic`) для device flow?
2. Чи видає `grant_type=device_code` **refresh-токен**? (Від цього залежить
   життєвий цикл сесії бота: довгі сесії через refresh проти повторного логіну.)

## Результат

| Перевірка | Результат |
|---|---|
| Device authorization з `-u kbot:<secret>` | **OK** (`user_code`, `verification_uri`, `interval=10`, `expires_in=599`) |
| Логін через API (`/api/firstfactor`) | HTTP 200 |
| Token endpoint після підтвердження | видає `access_token`, `id_token`, **`refresh_token`** |
| `has_refresh_token` | **true** |
| `scope` | `openid profile groups offline_access` |
| `expires_in` | `3599` (≈1 год) |

**ID-токен (claims):** `iss=https://auth.kbot.app.home.lab`, `aud=[kbot]`,
`preferred_username=admin`, `groups=[kbot-admins]`, `sub=<uuid>`.

**access_token:** 99 символів, не JWT (opaque). → **у кластер ходимо ID-токеном** (JWT).

## Наслідки для дизайну

1. **Сесії довгі через refresh-токен.** Сесію можна тримати, оновлюючи її
   refresh-токеном; повторний логін потрібен лише коли refresh відкликано/прострочено.
2. **Refresh — одноразовий (ротація).** Паралельні оновлення небезпечні → у боті
   обов'язковий **mutex на користувача під час refresh**.
3. **У k8s — ID-токен.** access_token opaque, apiserver його не перевірить як JWT.
4. **Claims для RBAC на місці.** `audience=kbot`, `preferred_username`, `groups`
   присутні в ID-тоці завдяки `claims_policy` — kube-apiserver зможе віддати
   username/groups для RBAC.
5. **`offline_access` необхідний** для видачі refresh-токена — лишаємо в scope.

## Відтворення

Скрипт зі старого стенду видалено. Повторна перевірка проти поточного стенду
(`make dev`) входить у ручний чекліст MVP (`docs/kbot-manual-checklist.md`):
реальний логін бота дає ті самі токени.
