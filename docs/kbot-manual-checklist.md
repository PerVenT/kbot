# kbot MVP — ручний чекліст (E2E)

Передумови: `make dev` виконано; у `.env` задано `ALLOWED_TELEGRAM_IDS` (ваш id) і
`TELE_TOKEN`; на ПК довіряється `certs/home-lab-root.pem`; DNS зони
`kbot.app.home.lab` працює (або `--host-resolver-rules`, див. README). Користувачі
Authelia: `admin` (група `kbot-admins`), `dev` (`kbot-devs`), `viewer`
(`kbot-viewers`).

Для кожного пункту: ☐ → ✅ або ❌ + примітка.

## Вхід і сесія
- ☐ `/start` → екран входу; кнопка «Увійти» показує код і кнопку «Відкрити».
- ☐ Підпис про звіряння коду видно; перехід за посиланням показує той самий код.
- ☐ Вхід як `admin` → бот надсилає нове повідомлення «Ви увійшли як admin», групи `kbot-admins`.
- ☐ «Скасувати» під час очікування → екран входу, пізніший вхід теж працює.
- ☐ Сторонній Telegram-акаунт (не з allowlist) → «Доступ закрито» і його id.
- ☐ Бот мовчить у груповому чаті.
- ☐ Рестарт пода `kbot` (`kubectl -n default rollout restart deploy/kbot`) → сесія жива, `/start` одразу показує головну.
- ☐ Через ≥ 1 год (ID-токен минув): будь-яка кнопка працює без повторного входу (refresh).
- ☐ «Налаштування → Вийти → Так» → екран входу; повторний `/start` просить увійти.

## Права (RBAC)
- ☐ `admin`: на головній є «Вузли»; Namespaces показує всі; у Deployment є «Перезапустити» і «Масштабувати».
- ☐ `dev`: «Вузли» **немає**; Namespaces показує лише `default` (fallback з `NAMESPACES`); restart/scale є.
- ☐ `viewer`: у Deployment **немає** «Перезапустити»/«Масштабувати»; у поді немає «Видалити под»; логи й describe є.
- ☐ Змінити роль у кластері (`kubectl -n default delete rolebinding oidc-kbot-devs`), не оновлюючи екран, натиснути «Перезапустити» → «Немає прав: patch deployments…», дія не виконалась.

## Огляд
- ☐ Вузли: список зі статусом, деталі вузла.
- ☐ Namespaces → `default` → Deployments → `kbot` → «Поди» → под → Describe, Events.
- ☐ Пагінація: створити 15 тестових подів (`kubectl -n default create deploy t --image=busybox --replicas=15 -- sleep 3600`) → `◀ 1/2 ▶` працює; прибрати.

## Дії
- ☐ Restart Deployment `t` → «Перезапуск запущено»; `kubectl -n default rollout status deploy/t` бачить новий rollout.
- ☐ (workload під ArgoCD: у dev `replicas` і `restartedAt` у `ignoreDifferences`, інакше selfHeal одразу повертає значення з git) Scale `t` на 3 → підтвердження → `kubectl get deploy t` = 3.
- ☐ Delete pod → підтвердження → под зникає (і відтворюється контролером).
- ☐ Для кожної дії в логах бота є рядок `audit` з `tg_id`, `username`, `action`, `resource`, `result` (`kubectl -n default logs deploy/kbot | grep audit`).

## Логи
- ☐ Tail 50/100/500 перемикаються.
- ☐ Лог із `<`, `&` відображається без поламаної розмітки.
- ☐ Довгий лог → обрізання з приміткою; «Повний лог (.txt)» надсилає файл.
- ☐ Under-privileged користувач без `get pods/log` не бачить кнопку «Логи».
- ☐ Live: повідомлення оновлюється ~раз на 3 с; «Стоп» зупиняє; сам зупиняється через 5 хв; другий Live того ж користувача замінює перший.

## Стійкість
- ☐ `kubectl -n default scale deploy redis --replicas=0` → будь-яка кнопка: «Тимчасова помилка», жодних змін у кластері; після `--replicas=1` бот відновлюється сам.
  Відповідь має прийти за кілька секунд (Redis-таймаути 2 с). Redis у dev без персистентності: після його рестарту сесії зникають — потрібен новий вхід (це очікувано).
- ☐ Перемкнути мову (Налаштування → Мова) → усі екрани англійською/українською; мова переживає вихід.
- ☐ Секрети не в git: `git grep -n "client_secret\|SESSION_ENC_KEY" -- ':!docs' ':!internal' ':!cmd' ':!deploy/platform/oidc'` не знаходить значень.

## Spike (device flow на поточному стенді)
- ☐ Вхід дав сесію, що переживає ID-токен (≥ 1 год) → refresh-токен видається (підтверджує `docs/spike-device-flow.md` на новому стенді).
