# kbot

Telegram-бот на Go (`telebot.v4`, Cobra CLI) і його середовища доставки:
dev-кластер піднімається однією командою, образи збирає CI, реліз іде за тегом.
Дизайн: [`docs/environments-delivery-design.md`](docs/environments-delivery-design.md),
план: [`docs/plans/2026-10-12-environments-delivery.md`](docs/plans/2026-10-12-environments-delivery.md).

## Бот

Telegram-бот для керування Kubernetes кнопками (лише приватний чат, без вхідних
портів). Користувач входить через OIDC (device flow) і діє **під власною
ідентичністю**: права визначає k8s RBAC, а не бот.

Можливості: вузли, namespaces, workloads, поди (describe, events), логи (хвіст,
`.txt`, Live), restart/scale/delete pod із підтвердженням і аудитом, uk/en.

Налаштування — змінні середовища (повна таблиця: `docs/mvp-design.md` §6);
обов'язкові: `TELE_TOKEN`, `OIDC_ISSUER_URL`, `SESSION_ENC_KEY` (base64 від 32 байт),
`REDIS_TLS_CA_FILE`, `ALLOWED_TELEGRAM_IDS`. Секрети можна передавати файлами
(`X_FILE`). Ручна перевірка: `docs/kbot-manual-checklist.md`.

## Dev-середовище: `make dev`

Піднімає локально: compose-основу (authelia з власним TLS, dnsmasq), кластер
kind (k8s 1.31, OIDC-автентифікація через authelia), ArgoCD, платформу
(cert-manager, Traefik, Redis з TLS) і сам kbot. Далі ArgoCD веде кластер із git.

### Передумови

- Linux/macOS, або Windows з **Git Bash** і Docker Desktop (WSL2)
- `docker`, `kind`, `kubectl`, `helm`, `sops`, `age`, `make` (`make deps-check` покаже, чого бракує)
- `age.key` у корені репо (`age-keygen -o age.key`; публічний ключ має бути в
  `deploy/secrets/.sops.yaml`). У git не потрапляє
- `certs/` з сертифікатами (у git не потрапляє): `home-lab-root.pem`,
  `wildcard-kbot.pem/.key` (Traefik), `auth-kbot.pem/.key` (authelia, SAN лише
  `auth.kbot.app.home.lab`), `api-kbot.pem/.key`
- `.env` (див. `.env.example`): `GITHUB_TOKEN` для ArgoCD (читання приватного
  репо) і pull образів із ghcr, scope `repo` + `read:packages`; `TELE_TOKEN` для
  запуску бота поза кластером

### Команди

| Команда | Що робить |
| --- | --- |
| `make dev` | Ідемпотентно піднімає все; повторний запуск оновлює ArgoCD |
| `make dev-down` | Видаляє кластер і зупиняє compose (дані authelia лишаються) |
| `make dev-reset` | Повне скидання разом із томами і `state/`, потім `make dev` |
| `make dev-image` | Збирає kbot локально й вантажить у kind (без CI) |

Після `make dev`: `export KUBECONFIG="$PWD/state/kubeconfig"`.

### Після перезапуску Docker або ПК

Docker перегенеровує `/etc/hosts` вузла kind, і запис `auth.kbot.app.home.lab` зникає: apiserver перестає перевіряти OIDC-токени (у його логах `oidc: authenticator not initialized`), а бот розлогінює користувачів і не показує розділ «Вузли». Лікування: запустити `make dev` ще раз (він відновить запис і перезапустить apiserver).

### DNS і довіра до сертифікатів

Зона `kbot.app.home.lab` (`auth.`, `traefik.`, `argocd.`, `api.`) віддається
контейнером dnsmasq на **UDP/TCP 5300** (53 на Windows займає ICS, 5353 часто
теж зайнятий; змінюється через `DNS_PORT`). Налаштуйте свій DNS-форвардер:
зона `kbot.app.home.lab` → `<HOST_IP>:5300`. `HOST_IP` визначає
`scripts/host-ip.sh` (перекривається змінною середовища).

Щоб браузер і ОС довіряли TLS, імпортуйте `certs/home-lab-root.pem` у
довірені корневі сертифікати на ПК і телефоні.

Без DNS-форвардера, лише на цій машині:

```sh
# Chrome/Edge: усі *.kbot.app.home.lab на loopback
chrome --host-resolver-rules="MAP *.kbot.app.home.lab 127.0.0.1"
# curl
curl --connect-to "::127.0.0.1:" https://traefik.kbot.app.home.lab/dashboard/
```

### Що доступне

| URL | Що |
| --- | --- |
| `https://argocd.kbot.app.home.lab` | UI ArgoCD (через Traefik) |
| `https://traefik.kbot.app.home.lab/dashboard/` | Дашборд Traefik |
| `https://auth.kbot.app.home.lab` | authelia (OIDC issuer), лише через Traefik |
| `https://api.kbot.app.home.lab:6443` | API кластера (`state/kubeconfig`) |

authelia назовні напряму не публікується: слухає лише loopback і мережу `kind`.
Користувачі: `admin`, `dev`, `viewer` (`deploy/platform/oidc/authelia/users_database.yml`).

## Секрети

У git лише шифротекст ([SOPS](https://github.com/getsops/sops) + age):
`deploy/secrets/*.enc.yaml`. ArgoCD розшифровує їх через helm-secrets, ключ
`age.key` лежить у кластері секретом `argocd-age-key`. Бот читає секрети з
файлів (`TELE_TOKEN_FILE` тощо). Ручного `kubectl apply` секретів немає, окрім
початкового bootstrap у `scripts/dev-bootstrap.sh`.

Змінити секрет: `sops deploy/secrets/kbot-secrets.enc.yaml`, закомітити,
ArgoCD підхопить.

## CI і реліз

```text
PR → main        vet + test + збірка образу (без push)
merge у main     образ ghcr.io/pervent/kbot:sha-<short> → bump-коміт
                 deploy/envs/dev/kbot-values.yaml → dev-ArgoCD оновлюється
                 (коміт робить GITHUB_TOKEN, тому нового запуску CI немає)
тег vX.Y.Z       образ :vX.Y.Z + SBOM (syft) + підпис (cosign keyless)
                 → авто-PR у release/staging з бампом deploy/envs/staging/kbot-values.yaml
```

Реліз:

```sh
git checkout main && git pull origin main
git tag v1.0.6
git push origin v1.0.6
```

Merge PR `release: kbot v1.0.6` у `release/staging` і є релізним рішенням
(staging тягне цю гілку). Відкат: revert цього PR.

Перевірка підпису:

```sh
cosign verify ghcr.io/pervent/kbot:v1.0.6 \
  --certificate-identity-regexp 'https://github.com/PerVenT/kbot/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

Перевірка підпису потребує cosign v3 (образ підписано в новому форматі bundle/referrers).
Якщо колись замінити `GITHUB_TOKEN` на bot-PAT для bump-коміту, поверніть `[skip ci]`
у повідомлення bump-коміту, але тоді тегуйте коміт перед bump-ом (теги на `[skip ci]`
не запускають CI).

Налаштування репозиторію для релізу: *Settings → Actions → General → Allow
GitHub Actions to create pull requests*. Якщо `release/staging` захищена,
потрібен bot-PAT. Dependabot щотижня оновлює закріплені SHA actions.

## Структура

```text
cmd/, main.go            бот і CLI
Dockerfile               distroless, nonroot, ./kbot start
deploy/kbot/             Helm-чарт kbot
deploy/platform/         cert-manager, Traefik, Redis, authelia, dnsmasq, argocd-entry
deploy/envs/{dev,staging}/  значення середовищ (dev: main, staging: release/staging)
deploy/secrets/          секрети (SOPS)
scripts/                 dev-up/down/bootstrap, кластер kind
compose.yaml             authelia + dnsmasq
```

## Локальна збірка бота

```sh
make build   # kbot-<version>-<os>-<arch>; версія з git-тега
TELE_TOKEN=... ./kbot-* start
```
