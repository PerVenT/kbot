---
title: kbot MVP — дизайн застосунку
date: 2026-10-11
tags:
  - kbot
  - design-doc
  - kubernetes
  - telegram
  - oidc
  - zero-trust
description: Telegram-бот для керування Kubernetes-кластером. Дизайн MVP (бот-only, long polling).
version: 0.1.1
---

# kbot MVP — дизайн застосунку

> Design Doc за вимогами конвенцій (розділ 1.3): проблема, рішення, відкинуті
> альтернативи, вплив на безпеку та продуктивність.

## 1. Проблема

Команді потрібен швидкий спосіб дивитися стан Kubernetes-кластера й виконувати
типові операції без доступу до консолі та без ручного вводу команд. Наявний
`kbot` — це hello-бот без жодної логіки. Потрібен інструмент, який водночас
дотримується Zero Trust: кожен користувач діє **під власною ідентичністю**, а
права визначає кластер, а не бот.

## 2. Ціль і критерії успіху

Користувач із allowlist відкриває бота, входить через OIDC, і кнопками:
оглядає кластер, дивиться логи, виконує безпечні операції — і бачить лише те,
на що має права в кластері.

- Вхід прив'язаний до OIDC-ідентичності; права — реальний k8s RBAC.
- Жодних текстових команд, окрім `/start`.
- Усі дії перевіряються на права заздалегідь, а не лише «по факту 403».

## 3. Межі MVP

**Входить:**

- Огляд і діагностика (тільки читання): вузли, namespaces, workloads, поди,
  деталі, describe, events.
- Логи подів: хвіст, файл `.txt` на вимогу, обмежений Live-режим.
- Safe write для **усіх розділів workloads**: restart (Deployments, StatefulSets,
  DaemonSets), scale (Deployments, StatefulSets), delete (Pods).
- Перевірка прав на кожну дію через `SelfSubjectAccessReview`.
- i18n: українська та англійська.

**Не входить (відкладено, див. §13):**

- Mini App і будь-який HTTP-сервер; логін і робота — лише в чаті з long polling.
- Графіки та метрики.
- Видалення цілих workloads, cordon/drain вузлів.
- Прив'язка OIDC-ідентичності до Telegram ID через claim.

## 4. Ключові рішення

| Рішення | Вибір | Обґрунтування |
|---|---|---|
| Канал UI | тільки чат (long polling) | без публічного ендпоінта; Mini App відкладено |
| Дії в кластері | токен користувача (OIDC → k8s RBAC) | PoLP; бот не має власних прав |
| Логін | OIDC device flow (RFC 8628) | не потрібен вхідний HTTP-ендпоінт |
| Тип OIDC-клієнта | конфіденційний, якщо задано секрет | бекенд здатен зберігати секрет |
| Сесії | Redis, значення шифровані AES-256-GCM | зовнішній стан; токени не в плейнтексті |
| Redis | обов'язково TLS | вимога конвенцій (шифрування in transit) |
| Чат-UI | рушій станів B-lite | узгоджений UX на 12–15 екранах, без «фреймворку» |
| Логи | хвіст + файл на вимогу + Live | Live був причиною Mini App; даємо в чаті |
| Доставка | GitOps (окремий spec) | `deploy/` чарт, ArgoCD + Image Updater |

## 5. Архітектура

Один бінарник, один процес, **без вхідних портів**. Залежності спрямовані в один
бік: адаптер Telegram → UI → сервіси. Сервіси не знають про Telegram, тому
майбутній HTTP-адаптер для Mini App підключиться без змін.

| Пакет | Відповідальність |
|---|---|
| `internal/config` | env, `*_FILE`, клієнт Redis (TLS) |
| `internal/oidc` | discovery, device authorization, опитування token-ендпоінта, refresh |
| `internal/auth` | allowlist, оркестрація логіну, видача актуального токена |
| `internal/session` | Redis: сесії (шифровані), незавершені логіни, стан навігації, мова |
| `internal/k8s` | фабрика клієнтів на користувача + операції + SSAR |
| `internal/logstream` | Live-сесії логів: реєстр, тротлінг, автостоп, ліміти |
| `internal/ui` | рушій B-lite: `View`, роутер, стан навігації, хелпери |
| `internal/ui/screens` | екрани |
| `internal/i18n` | каталоги uk/en |
| `internal/bot` | адаптер telebot: middleware, callback → роутер, рендер View |

```mermaid
flowchart LR
  TG[Telegram] -->|long polling| BOT[bot: adapter]
  BOT --> UI[ui: router + screens]
  UI --> AUTH[auth]
  UI --> K8S[k8s]
  UI --> LS[logstream] --> K8S
  AUTH --> OIDC[oidc] --> IDP[(OIDC-провайдер)]
  AUTH --> SESS[session] --> REDIS[(Redis + TLS)]
  UI -->|nav state| SESS
  K8S -->|Bearer: ID-токен користувача| KAPI[(kube-apiserver)]
```

**Розгортання:** Deployment з `replicas: 1` і стратегією `Recreate` (long polling
не дозволяє двох споживачів). Власний ServiceAccount бота **не має RBAC-прав**;
`automountServiceAccountToken: false`; CA кластера — з ConfigMap `kube-root-ca.crt`.

## 6. Конфігурація

| Змінна | Призначення | За замовчуванням |
|---|---|---|
| `TELE_TOKEN` / `TELE_TOKEN_FILE` | токен бота | обов'язкова |
| `OIDC_ISSUER_URL` | issuer (решта — з discovery) | обов'язкова |
| `OIDC_DEVICE_AUTH_URL` | перевизначення device endpoint | з discovery |
| `OIDC_CA_FILE` | додатковий CA для TLS до провайдера (home-lab root) | системний пул |
| `OIDC_CLIENT_ID` | ідентифікатор клієнта | `kbot` |
| `OIDC_CLIENT_SECRET` / `_FILE` | секрет клієнта | порожньо → публічний клієнт |
| `OIDC_SCOPES` | scopes | `openid profile groups offline_access` |
| `OIDC_USERNAME_CLAIM` | claim імені (лише показ) | `preferred_username` |
| `OIDC_GROUPS_CLAIM` | claim груп (лише показ) | `groups` |
| `REDIS_ADDR` | адреса Redis (TLS обов'язковий) | `rediss://redis:6379` |
| `REDIS_PASSWORD` / `_FILE` | пароль | порожньо |
| `REDIS_TLS_CA_FILE` | CA для перевірки сервера | обов'язкова, якщо TLS |
| `REDIS_KEY_PREFIX` | префікс ключів | `kbot:` |
| `SESSION_ENC_KEY` / `_FILE` | ключ AES-256-GCM: base64 від 32 байт | обов'язкова |
| `SESSION_MAX_AGE_SECONDS` | верхня межа TTL сесії в Redis, коли є refresh-токен | `28800` |
| `K8S_API_URL` | адреса apiserver | `https://$KUBERNETES_SERVICE_HOST:$KUBERNETES_SERVICE_PORT` |
| `K8S_CA_FILE` | CA apiserver (ConfigMap `kube-root-ca.crt`) | `/etc/kbot/kube-ca/ca.crt` |
| `ALLOWED_TELEGRAM_IDS` | allowlist | порожньо → доступ закритий |
| `NAMESPACES` | fallback-список namespace | порожньо |
| `LOG_TAIL_DEFAULT` | рядків у хвості | `100` |
| `LOG_FILE_MAX_BYTES` | ліміт файлу `.txt` | `10485760` |
| `LOG_LIVE_MAX_SECONDS` | автостоп Live | `300` |
| `LOG_LIVE_INTERVAL_SECONDS` | тротлінг редагувань | `3` |
| `LOG_LIVE_MAX_STREAMS` | ліміт потоків на весь бот | `10` |

**Правило `*_FILE` (для всіх секретів).** Якщо задано і `X`, і `X_FILE`, бот
**не падає**: бере значення з `X_FILE` (вищий пріоритет) і пише `warning`:
«змінна задана двічі, використано значення з файла». Кінцевий `\n` у файлі
обрізається.

**Незалежність від провайдера.** Жодних зашитих назв: provider-specific лише
через env. Authelia в документах фігурує як приклад.

## 7. Автентифікація, сесії, токени

### 7.1. Middleware

1. Telegram ID не в `ALLOWED_TELEGRAM_IDS` → коротка відмова, рядок в аудит, стоп.
2. Немає сесії в `kbot:session:<tg_id>` → екран логіну; бажаний екран зберігаємо,
   щоб повернутися після входу.

### 7.2. Логін (device flow)

- `POST <device_endpoint>` зі scope з `OIDC_SCOPES`; клієнт конфіденційний, якщо
  заданий секрет.
- Бот показує `user_code` моноширинним, кнопку «Відкрити» з
  `verification_uri_complete` **із підписом «переконайтесь, що код збігається»**,
  та «Скасувати». TTL коду — 5–10 хв (на боці провайдера).
- Опитування token-ендпоінта з інтервалом `interval`:
  `authorization_pending` → чекати; `slow_down` → +5 с; `access_denied` /
  `expired_token` → повідомити й запропонувати ще раз.
- Один незавершений логін на користувача; новий скасовує старий. `device_code`
  ніколи не показується й не логується.
- **Незавершені логіни — в пам'яті.** Рестарт під час логіну → натиснути «Увійти»
  ще раз.
- Успіх: ID-токен перевіряється через JWKS (підпис, `iss`, `aud`, `exp`); `sub`,
  ім'я та групи з нього — **лише для показу**.

```mermaid
sequenceDiagram
  participant U as Користувач
  participant B as kbot
  participant I as OIDC-провайдер
  U->>B: «Увійти»
  B->>I: device-authorization (client, scope)
  I-->>B: device_code + user_code + verification_uri
  B-->>U: код + посилання + «звірте код»
  loop кожні interval
    B->>I: token (device_code)
    I-->>B: authorization_pending → токени
  end
  B->>B: сесія в Redis (шифрована)
  B-->>U: «Ви увійшли як …»
```

### 7.3. Сесія

```
Session{TelegramID, Sub, Username, Groups, IDToken, RefreshToken, IDTokenExpiry, CreatedAt}
```

- Увесь блоб шифрується **AES-256-GCM**: ключ 32 байти з `SESSION_ENC_KEY`,
  випадковий nonce на кожен запис.
- **AAD = TelegramID** — блоб неможливо підмінити між користувачами.
- Перший байт — версія ключа (місце для ротації). У MVP ключ один.
- TTL = термін життя refresh-токена, або `IDTokenExpiry`, якщо refresh немає.
- Мова — окремий ключ `kbot:lang:<tg_id>` (переживає вихід).

### 7.4. Життєвий цикл токена

Ходимо в apiserver **з ID-токеном** (його перевіряє kube-apiserver як OIDC JWT).

```mermaid
stateDiagram-v2
  [*] --> NoSession
  NoSession --> PendingLogin: «Увійти»
  PendingLogin --> Active: токени отримано
  PendingLogin --> NoSession: denied / expired / скасовано
  Active --> Refreshing: до exp < 60s
  Refreshing --> Active: новий id+refresh
  Refreshing --> NoSession: refresh відхилено / немає refresh
  Active --> NoSession: «Вийти» (+ revoke)
```

- **Mutex на користувача під час refresh.** Провайдер ротує refresh-токени й
  кожен одноразовий, тож паралельний refresh «зламав» би сесію.
- **Spike виконано** (`docs/spike-device-flow.md`, Authelia 4.39): провайдер
  видає refresh-токен для `device_code`, конфіденційний клієнт працює, ID-токен
  містить `preferred_username` і `groups`. Якщо інший провайдер refresh не дасть —
  сесія живе стільки, скільки ID-токен (рекомендовано ≤ 8 год).
- «Вийти» видаляє сесію і, за можливості, відкликає refresh-токен.

### 7.5. Перевірка прав (SSAR)

```go
type Action struct{ Verb, Group, Resource, Subresource, Namespace, Name string }
type Authorizer interface{ Can(ctx, userToken, Action) (bool, string, error) }
```

| Дія | Перевірка |
|---|---|
| Вузли | `list nodes` |
| Namespaces | `list namespaces` |
| Workloads/поди | `list deployments,statefulsets,daemonsets` (apps), `list pods` у ns |
| Деталі/events | `get pods`, `list events` у ns |
| Логи | `get pods/log` у ns |
| Restart | `patch deployments\|statefulsets\|daemonsets` (apps) у ns |
| Scale | `patch deployments/scale\|statefulsets/scale` (apps) у ns |
| Delete pod | `delete pods` у ns |

Перевірка у **трьох місцях**: (1) під час показу екрана (недозволені кнопки не
показуємо); (2) **перед виконанням** — свіжий запит без кешу; (3) сам apiserver
як остання межа. Результати для показу кешуються в пам'яті на 30 с за
`(tg_id, Action)`.

**Права лише на свій namespace:** якщо `list namespaces` недоступний, беремо
`NAMESPACES` і показуємо ті, де `list pods` дозволено.

## 8. UI-рушій B-lite

```go
type View struct {
    Text     string   // HTML
    Rows     [][]Button
    Document *File    // необов'язковий .txt
}
type Button struct { Label string; Target *Target; URL string }
type Target struct { Screen string; Params map[string]string }

type Screen interface {
    ID() string
    Render(ctx context.Context, env Env, p Params) (View, error) // Env: user, lang, authorizer, services
}
```

- **Одна вставка в Redis на кожен показаний екран.** Цілі кнопок зберігаються
  під `kbot:nav:<tg_id>:<viewKey>` (TTL 24 год); у `callback_data` — лише
  `v:<viewKey>:<idx>`. Так вкладаємось у ліміт 64 байти за будь-яких назв.
- Чужий callback не спрацює: ключ шукається за Telegram ID того, хто натиснув.
- Прострочений ключ → «екран застарів» + домашній екран.
- Навігація редагує те саме повідомлення; результати, файли й Live — новими.
- Хелпери: пагінація (по 10, `◀ n/m ▶`), `Confirm(summary, onConfirm)`, показ дій
  лише за дозволом `authorizer`.
- Команди: лише `/start`. Мова: з налаштувань → `language_code` (`uk` → uk, інакше en).

```mermaid
flowchart TD
  Login --> Home
  Home --> Nodes --> Node
  Home --> NS[Namespaces] --> Ns[Namespace]
  Home --> Settings --> Lang[Мова]
  Settings --> Logout
  Ns --> Deps[Deployments] --> Dep[Deployment]
  Ns --> STS[StatefulSets]
  Ns --> DS[DaemonSets]
  Ns --> Pods
  Dep --> Pods
  Dep --> Restart[Confirm restart]
  Dep --> Scale[Scale picker] --> ScaleConfirm[Confirm scale]
  Pods --> Pod
  Pod --> Describe
  Pod --> Events
  Pod --> Logs[Logs: контейнер -> 50/100/500|файл|Live]
  Pod --> Delete[Confirm delete]
```

## 9. Kubernetes-операції

**Read.** Typed clientset на кожен запит. У списках: под — phase, ready `x/y`,
restarts, age; deployment — ready/desired; сортування за іменем.

**Describe** — власне компактне зведення (статус, умови, контейнери, вузол, IP);
пакет `kubectl/describe` не тягнемо (KISS). Завеликий текст — файлом.

**Events** — останні 10 для об'єкта за `fieldSelector involvedObject.*`.

**Write (усі розділи):**

| Розділ | Дія | Механізм |
|---|---|---|
| Deployments | restart | merge-патч анотації `kubectl.kubernetes.io/restartedAt` |
| StatefulSets | restart | те саме |
| DaemonSets | restart | те саме |
| Deployments | scale | patch субресурсу `deployments/scale` |
| StatefulSets | scale | patch субресурсу `statefulsets/scale` |
| Pods | delete | delete зі стандартним grace period |

Scale-пікер: поточна кількість + `−1 +1 0 1 2 3 5`, далі підтвердження.

## 10. Логи

**Хвіст:** `PodLogOptions{Container, TailLines: 50|100|500, LimitBytes: 1 MiB}`.
До 3500 символів — у `<pre>` повідомлення; довше — обрізаємо («показано останні N
рядків») і показуємо кнопку **«📄 Повний лог (.txt)»**. Кнопка заново тягне лог і
**повторно перевіряє `get pods/log`**; розмір обмежений `LOG_FILE_MAX_BYTES`.
Автоматично `.txt` не надсилається.

**Live (`internal/logstream`):**

| Параметр | Значення |
|---|---|
| Потоків | 1 на користувача (новий зупиняє старий), `LOG_LIVE_MAX_STREAMS` на бот |
| Тротлінг | раз на `LOG_LIVE_INTERVAL_SECONDS`, і лише якщо текст змінився |
| Буфер | кільцевий, останні 40 рядків, обрізання до 4096 символів ПІСЛЯ екранування |
| Автостоп | `LOG_LIVE_MAX_SECONDS` або кнопка «⏹ Стоп» |
| 429 від Telegram | чекати `retry_after`, потім продовжити |

## 11. Помилки

| Ситуація | Поведінка |
|---|---|
| apiserver 401 | одна спроба refresh; інакше скидання сесії + логін |
| apiserver 403 | сесія жива; «Немає прав: `<verb> <resource>` у `<ns>`» з `Status.message` |
| OIDC недоступний | «сервіс входу недоступний»; backoff до кінця TTL |
| Redis недоступний | **fail closed**: «тимчасова помилка», без обходу |
| Будь-яка write-дія | аудит-рядок у `slog` JSON: `tg_id`, `username`, дія, ресурс, результат |

Токени, `device_code`, `user_code` ніколи не логуються.

## 12. Безпека (ZTA)

- **Identity:** кожна дія — токеном користувача; бот не має власних прав (PoLP).
- **Автентифікація:** OIDC device flow; `*_FILE` для секретів; секрети не в Git.
- **Шифрування:** TLS до Redis (`rediss`), AES-256-GCM для сесій, AAD = tg_id.
- **Авторизація:** SSAR перед дією + apiserver як остання межа.
- **Defence in depth:** allowlist, TTL коду, звіряння коду, fail closed.
- **Аудит:** усі write-дії та відмови логуються.

**Відхилення від конвенцій:** device flow **не використовує PKCE** (вимога 6.2).
Це усвідомлене відхилення: обрано заради відсутності вхідного ендпоінта в MVP.
Компенсація: allowlist, короткий TTL, обов'язкове звіряння коду.

## 13. Відкинуті альтернативи

| Альтернатива | Чому відкинуто |
|---|---|
| Mini App + HTTP у MVP | публічний ендпоінт, Ingress/TLS, фронтенд — завеликий обсяг |
| Auth Code + PKCE (зовнішній браузер) | вимагає callback-ендпоінта, якого в MVP немає |
| Один ServiceAccount + ролі в боті | дублює RBAC; порушує PoLP |
| UI-рушій B-full (DSL) | надлишково для 12–15 екранів (YAGNI) |
| Тонкі хендлери (A) | дублювання пагінації/back/64 байт |
| Спільний кеш informers | порушує per-user RBAC |

## 14. Тестування (TDD)

| Що | Як |
|---|---|
| UI-рушій | маршрутизація, nav-state, пагінація, `callback_data` ≤ 64 байт |
| Екрани | fake-сервіси + fake `Authorizer`; перевірка приховування кнопок |
| i18n | повнота ключів uk/en |
| `session` | roundtrip шифру; чужий AAD → помилка; TTL (`miniredis`) |
| `oidc` | `httptest`-сервер: pending/slow_down/denied/expired/success/refresh |
| `auth` | mutex refresh; переходи станів; 401 → refresh → logout |
| `k8s` | fake clientset + reactor для SSAR і патчів |
| `logstream` | фейкові годинник і редактор: тротлінг, автостоп, ліміти, 429 |
| E2E | поза автотестами MVP; ручний чекліст (`docs/kbot-manual-checklist.md`) |

`make test` → `go test ./...`; `make lint` → додається `go vet ./...`.

## 15. Передумови (поза репо)

- **kube-apiserver OIDC** (structured authn, k8s ≥ 1.30): issuer провайдера,
  `audience` = `OIDC_CLIENT_ID`, username з `OIDC_USERNAME_CLAIM`, groups з
  `OIDC_GROUPS_CLAIM`, префікс `oidc:`.
- **OIDC-клієнт:** grant types `device_code` і `refresh_token`; scopes з
  `OIDC_SCOPES`; ID-токен мусить містити username/groups для k8s.
- **RBAC:** Role/ClusterRole, прив'язані до груп. Прив'язку `system:basic-user`
  (потрібна для SSAR) не видаляти.
- **Redis:** з TLS і паролем.
- **Секрети:** `TELE_TOKEN`, `OIDC_CLIENT_SECRET`, `SESSION_ENC_KEY`,
  `REDIS_PASSWORD` — як файли (K8s Secret).
- **Мережа:** вихідний доступ до Telegram, OIDC-провайдера, Redis, apiserver.

Dev-середовище, що задовольняє ці передумови (kind + Authelia + Redis TLS +
ArgoCD): `docs/environments-delivery-design.md`; запуск — `make dev`.

## 16. Відкладено

Mini App і HTTP-сервер; стек фронтенду й топологія репо фронтенду; OpenAPI;
графіки та метрики; прив'язка OIDC до Telegram ID (claim); кілька реплік і
webhook; видалення цілих workloads; cordon/drain вузлів; restart/scale для
більшої кількості типів.

## 17. Прийняті ризики

- **Фішинг device flow.** Компенсація: allowlist + TTL коду + звіряння коду.
  Залишковий ризик: інсайдер із allowlist може заманити колегу. Майбутнє
  покращення — прив'язка через claim Telegram ID.
- **Токен під час Live-стріму.** apiserver перевіряє токен лише на старті
  потоку; автостоп обмежує вікно.
- **Рестарт під час логіну** втрачає незавершений логін (просимо повторити).
