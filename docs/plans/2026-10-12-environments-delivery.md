# Середовища і доставка — план реалізації

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Реалізувати `docs/environments-delivery-design.md`: `make dev` однією командою піднімає dev-кластер (compose + kind + ArgoCD + платформний шар + kbot), CI білдить образи і промоутить теги у `release/staging` через авто-PR.

**Architecture:** Субстрат dev — Docker Desktop + compose (authelia, dnsmasq) + kind (створює bootstrap-скрипт, не compose). Спільна точка входу — Helm-чарт `deploy/platform/argocd-entry` (ArgoCD + кореневий Application). Все вище ArgoCD — з `deploy/` (платформні застосунки + kbot), GitOps-ом. Секрети — SOPS+age (шифротекст у git, bootstrap-механізм для raw Secret-ів, helm-secrets для values). Промоція — тег → CI (SBOM+cosign) → авто-PR у `release/staging`.

**Tech Stack:** Windows-хост + Git Bash + Docker Desktop; kind (k8s ≥1.31, structured authn), kubectl, Helm 3, ArgoCD (+helm-secrets), SOPS+age, Authelia, dnsmasq, Traefik, cert-manager, Redis (TLS); GitHub Actions (buildx, syft, cosign).

**Spec:** `docs/environments-delivery-design.md`

## Global Constraints

- `DOMAIN=kbot.app.home.lab`; `OIDC_ISSUER=https://auth.kbot.app.home.lab`; `OIDC_CLIENT_ID=kbot`.
- `IMAGE=ghcr.io/pervent/kbot`; dev-тег `sha-<short>` (гілка `main`), staging-тег `vX.Y.Z` (гілка `release/staging`).
- K8s ≥ 1.31 (structured authentication); kind-вузол ephemeral, compose — лише authelia+dnsmasq.
- Сертифікати **не генеруються**: `certs/home-lab-root.pem` (edge-trust), `certs/wildcard-kbot.pem/.key` (Traefik), `certs/auth-kbot.pem/.key` (запас). Ключі CA на цій машині немає — нові SAN не підписувати.
- Секрети в git — лише SOPS-шифротекст; `certs/`, `age.key`, `state/` — гітігноровані (вже в `.gitignore`).
- Нуль ansible/tofu в цьому репо; Image Updater не використовується; жодних ручних `kubectl apply` вище bootstrap.
- Образ — distroless nonroot; multi-arch (amd64+arm64).
- Bump-коміт CI у `main` — обов'язково з `[skip ci]`.
- Dev-команди виконуються з Git Bash на Windows ( Makefile/скрипти — POSIX sh).
- Імена в кластері: Secret-и `kbot-secrets`, `traefik-wildcard`, `argocd-age-key`; ArgoCD-застосунки `cert-manager`, `traefik`, `redis`, `kbot`; кореневий — `platform-root`.
- Kubeconfig dev — `state/kubeconfig`, server `https://127.0.0.1:6443` (хост не досягає власної LAN-адреси через Docker Desktop/WSL mirrored; `127.0.0.1` і `localhost` у `certSANs`). Віддалені клієнти використовують `https://api.kbot.app.home.lab:6443`.
- Передумова dev: вбудований Kubernetes у Docker Desktop **вимкнений** (конфлікт портів 6443/80/443 з kind). Потрібні `make`, `kind`, `kubectl`, `helm`, `sops`, `age`.
- `make dev-reset` чистить `state/` **і** compose-томи (ключ шифрування authelia у `state/` пов'язаний з її БД у томі).

## Review Focus

1. **Зайняті порти 53/80/443 на хості** → compose/kind не биндляться. Очікування: чітка помилка одразу. Verify: Task 2 (dns-перевірка), Task 3 (kind up).
2. **Stale kubeconfig після повторного `kind create`** (новий kind CA, `state/` нечищено) → TLS-помилка kubectl. Verify: Task 3 (dev-reset → dev працює з нуля).
3. **ArgoCD не декриптує values** (age-ключ не примонтований/не той файл у repo-server) → застосунки назавжди `Missing`. Verify: Task 7 (app Synced, под Running).
4. **Bump-коміт без `[skip ci]`** → нескінченний CI-цикл. Verify: Task 10 Step 1 (ран від bump-коміту не тригериться).
5. **Авто-PR падає** (GITHUB_TOKEN без прав / `release/staging` захищена) → реліз застряг без повідомлення. Verify: Task 10 Step 2 (PR існує після тегу).

---

### Task 1: Реструктуризація репо + червоне з `feature/test-stand`

**Files:**
- Create: `Dockerfile` (з `feature/test-stand:Dockerfile`, distroless nonroot)
- Create: `deploy/kbot/**` (перенос `feature/test-stand:deploy/helm/kbot/**`)
- Create: `docs/spike-device-flow.md` (з `feature/test-stand`)
- Delete: `docs/test-stand.md`, `docs/gitops-delivery-design.md`, `docs/plans/2026-10-11-test-stand.md`, `docs/plans/2026-10-11-gitops-delivery.md` (замінені новим дизайном; історія лишається в git)
- Локально (без коміту): видалити untracked-залишки `infra/` (включно зі старим `state/kubeconfig` — креденшели)

**Interfaces:**
- Produces: чарт `deploy/kbot` (name `kbot`, values `image.repository/tag`, `existingSecret`, mount файлів секретів); Dockerfile з entrypoint `./kbot start`.

- [ ] **Step 1: Забрати Dockerfile і spike-док**

```bash
git show feature/test-stand:Dockerfile > Dockerfile
git show feature/test-stand:docs/spike-device-flow.md > docs/spike-device-flow.md
```

- [ ] **Step 2: Перенести чарт у `deploy/kbot/`**

```bash
git checkout feature/test-stand -- deploy/helm/kbot/
git mv deploy/helm/kbot deploy/kbot   # (git checkout кладе у deploy/helm — перемістити)
```

- [ ] **Step 3: Видалити замінені доки; підготувати порожні `deploy/`-теки**

```bash
git rm docs/test-stand.md docs/gitops-delivery-design.md
git rm docs/plans/2026-10-11-test-stand.md docs/plans/2026-10-11-gitops-delivery.md
mkdir -p deploy/platform deploy/envs/dev deploy/envs/staging deploy/secrets scripts
```

- [ ] **Step 4: Локальний клінін (без git)**

```bash
rm -rf infra
```

Очікування: `git status` чистий (окрім навмисних нових файлів); `certs/`, `age.key` лишилися на диску і з'їдені `.gitignore`.

- [ ] **Step 5: Verify — чарт і збірка**

```bash
helm lint deploy/kbot
go vet ./... && go test ./...
docker build -t kbot:local .   # важкий крок; допустимо пропустити, якщо Dockerfile не чіпали
```
Expected: lint OK; vet/test OK; build OK.

- [ ] **Step 6: Commit**

```bash
git add Dockerfile deploy/ docs/ scripts/
git commit -m "platform: restructure repo, salvage dockerfile/chart/spike from feature/test-stand"
```

---

### Task 2: Субстрат dev — compose (authelia + dnsmasq)

**Files:**
- Create: `compose.yaml`
- Create: `deploy/platform/oidc/authelia/configuration.yml` (з `feature/test-stand:infra/stand/oidc/authelia/configuration.yml.tpl`, **із TLS**: `server.tls` на `/certs/auth-kbot.pem|.key`, `certs/` монтується read-only; HTTP до authelia заборонений; issuer `https://auth.kbot.app.home.lab`)
- Create: `deploy/platform/oidc/authelia/users_database.yml` (з тієї ж гілки — робочі хеші admin/dev/viewer)
- Create: `deploy/platform/dnsmasq/Dockerfile` (alpine + dnsmasq) і `deploy/platform/dnsmasq/dnsmasq.conf` (статичні налаштування; зона й upstream — аргументами з compose; ім'я не `kbot*` — `.gitignore` ігнорує цей префікс)
- Create: `scripts/host-ip.sh` (друкує LAN IPv4 хоста, не localhost)
- Create: `scripts/authelia-secrets.sh` (генерує session/storage/reset/hmac, JWKS-ключ, client secret + pbkdf2-хеш у `state/authelia/`; ідемпотентно)

**Interfaces:**
- Produces: `scripts/host-ip.sh` → stdout `HOST_IP` (використають Task 3, 6); compose-сервіси `authelia` (HTTPS `:9091`, сертифікат `auth-kbot`, published `9091:9091` на хості) і `dnsmasq` (`53:53/udp+tcp`), томи на `deploy/platform/oidc/` і dnsmasq-конфіг; env `HOST_IP` для dnsmasq A-записів.

- [ ] **Step 1: Написати `scripts/host-ip.sh` і вивести HOST_IP**

```bash
sh scripts/host-ip.sh
```
Expected: один LAN IPv4 (напр. `192.168.128.x`), не `127.*`.

- [ ] **Step 2: Написати dnsmasq-конфіг і compose**

dnsmasq: `address=/.kbot.app.home.lab/<HOST_IP>` (env-підстановка), `server=192.168.129.32` upstream, `listen-address=0.0.0.0`.
compose: два сервіси, `restart: unless-stopped`, healthcheck-и (authelia `/api/health`... якщо в образі є curl/wget; інакше без healthcheck).

- [ ] **Step 3: Verify — порти вільні і сервіси живі**

```bash
export HOST_IP=$(sh scripts/host-ip.sh)
docker compose up -d && docker compose ps
curl --resolve auth.kbot.app.home.lab:9091:$HOST_IP --cacert certs/home-lab-root.pem -s https://auth.kbot.app.home.lab:9091/api/health
```
Expected: обидва контейнери `Up`; authelia відповідає (200/OK). Якщо порт 53 зайнятий — чітка помилка бинду; зупинитись і зафіксувати (Review Focus 1).

- [ ] **Step 4: Verify — DNS**

```bash
docker compose exec dnsmasq nslookup auth.kbot.app.home.lab 127.0.0.1
```
Expected: відповідь = `$HOST_IP`. Порт `:53` на хості зайнятий ICS, тому dnsmasq публікується на `DNS_PORT` (5300); `nslookup -port` на Windows ненадійний — зовнішній запит перевіряти сирим DNS-клієнтом (UDP і TCP) або `dig -p 5300`. Доступ за LAN-адресою потребує allow-правил Windows Firewall (spec §14).

- [ ] **Step 5: Verify — OIDC discovery через порт (попередня перевірка конфігу authelia)**

```bash
docker compose logs authelia | grep -i error || true
```
Expected: без фатальних помилок конфігу (TLS/DISCOVERY перевіряється в Task 6 за Traefik).

- [ ] **Step 6: Commit**

```bash
git add compose.yaml deploy/platform/oidc deploy/platform/dnsmasq scripts/host-ip.sh
git commit -m "platform: dev substrate compose (authelia, dnsmasq) + host-ip script"
```

---

### Task 3: Bootstrap — kind + Makefile

**Files:**
- Create: `scripts/kind.yaml` (extraPortMappings 80/443/6443; `certSANs: api.kbot.app.home.lab`; extraMounts authn-конфігу)
- Create: `scripts/render-authn.sh` (генерує `state/authn/authentication-config.yaml` з issuer + CA-bundle `certs/home-lab-root.pem` + `certs/auth-kbot.pem`-ланцюгом — CA провайдера для apiserver)
- Create: `scripts/dev-up.sh`, `scripts/dev-down.sh`
- Modify: `Makefile` (таргети `dev`, `dev-down`, `dev-reset`, `deps-check`)

**Interfaces:**
- Consumes: compose і `host-ip.sh` (Task 2).
- Produces: `make dev` — повний bootstrap (кроки нижче); `state/kubeconfig` (server `https://api.kbot.app.home.lab:6443`, kind-CA); кластер kind `kbot` з structured authn.

- [ ] **Step 1: Написати `scripts/kind.yaml` і `render-authn.sh`; зрендерити authn-конфіг**

```bash
sh scripts/render-authn.sh && cat state/authn/authentication-config.yaml
```
Expected: `issuer.url: https://auth.kbot.app.home.lab`, `certificateAuthority` з PEM-bundle.

- [ ] **Step 2: Написати `scripts/dev-up.sh`** (порядок з spec §5: deps-check → compose up → kind create → kubeconfig rewrite у `state/` → вивід URL-ів; Secrets/helm — Tasks 4-5, скрипт має викликати їх, якщо вже існують)

- [ ] **Step 3: Написати `scripts/dev-down.sh` і Makefile-обгортки**

`dev-down`: kind delete + compose down (state лишається). `dev-reset`: `dev-down` + `rm -rf state/`.

- [ ] **Step 4: Verify — deps і кластер**

```bash
make dev
kubectl --kubeconfig state/kubeconfig get nodes
```
Expected: deps-check OK; kind `kbot` створений; один вузол `Ready`; kubeconfig server — `https://api.kbot.app.home.lab:6443`, TLS-помилок немає (SAN з `certSANs`).

- [ ] **Step 5: Verify — ідемпотентність і reset (Review Focus 2)**

```bash
make dev-down && make dev && kubectl --kubeconfig state/kubeconfig get nodes
make dev-reset && make dev && kubectl --kubeconfig state/kubeconfig get nodes
```
Expected: обидва шляхи закінчуються `Ready` без ручного втручання (dev-reset після повторного kind create теж — kubeconfig свіжий).

- [ ] **Step 6: Commit**

```bash
git add scripts/ Makefile
git commit -m "platform: kind bootstrap with structured authn, make dev/dev-down/dev-reset"
```

---

### Task 4: Секрети — SOPS+age

**Files:**
- Create: `deploy/secrets/.sops.yaml` (creation rules: `deploy/secrets/*.enc.yaml`, age-recipient з `age-keygen -y age.key`)
- Create: `deploy/secrets/kbot-secrets.enc.yaml` (helm-secrets values: `secrets.TELE_TOKEN` — з `.env`, або плейсхолдер `replace-me`; `secrets.REDIS_PASSWORD` — згенерований. `OIDC_CLIENT_SECRET`/`SESSION_ENC_KEY` додаються, коли їх споживатиме застосунок: client secret authelia живе в `state/` і змінюється при reset)
- Create: `deploy/secrets/traefik-wildcard.enc.yaml` (Secret `traefik-wildcard` у namespace `traefik`, type `kubernetes.io/tls`: `tls.crt` = leaf+проміжний з `certs/wildcard-kbot.pem`, `tls.key`; шифруються лише `data`/`stringData`)
- Modify: `.gitignore` (`kbot*` → `/kbot*`: інакше `kbot-secrets.enc.yaml` ігнорувався б)

**Interfaces:**
- Produces: SOPS-файли, що їх читають Task 5 (helm-secrets у repo-server), Task 7 (chart values `secrets.TELE_TOKEN`) і bootstrap (raw-apply `traefik-wildcard` + `argocd-age-key` з локального `age.key`).

- [ ] **Step 1: Створити `.sops.yaml` і зашифрувати**

```bash
age-keygen -y age.key   # recipient → вставити у deploy/secrets/.sops.yaml
```
Потім: плейнтексти у тимчасових файлах (поза git): `kbot-secrets.yaml` (`secrets.TELE_TOKEN` з `.env` або `replace-me`) і `traefik-wildcard.yaml` (Secret `traefik-wildcard`: `tls.crt`/`tls.key` з `certs/`), і:
```bash
sops --encrypt --config deploy/secrets/.sops.yaml kbot-secrets.yaml > deploy/secrets/kbot-secrets.enc.yaml
sops --encrypt --config deploy/secrets/.sops.yaml traefik-wildcard.yaml > deploy/secrets/traefik-wildcard.enc.yaml
sops --decrypt deploy/secrets/kbot-secrets.enc.yaml > /dev/null && echo DECRYPT-OK
```
Expected: `DECRYPT-OK`; у файлах — лише ciphertext; тимчасові плейнтексти видалені.

- [ ] **Step 2: Verify — гігієна git**

```bash
git grep -I "TELE_TOKEN" -- ':!docs' ':!cmd' || true
```
Expected: у проіндексованих файлах немає плейнтекст-токена/ключів.

- [ ] **Step 3: Commit**

```bash
git add deploy/secrets/
git commit -m "platform: sops-encrypted dev secrets (tele token, traefik wildcard cert)"
```

---

### Task 5: Чарт `argocd-entry` — ArgoCD + sops repo-server + кореневий Application

**Files:**
- Create: `deploy/platform/argocd-entry/Chart.yaml` (залежність: `argo/argo-cd` остання стабільна)
- Create: `deploy/platform/argocd-entry/values.yaml` (keys: `env`, `gitBranch`, `domain`, repo-server sops: helm-secrets-тулінг, монтування Secret `argocd-age-key`)
- Create: `deploy/platform/argocd-entry/templates/root-app.yaml` (Application `platform-root`: source path `deploy/envs/{{ .Values.env }}`, targetRevision `{{ .Values.gitBranch }}`, automated sync+selfHeal)

**Interfaces:**
- Consumes: кластер (Task 3), Secret `argocd-age-key` (bootstrap: `kubectl create secret generic argocd-age-key --from-file=agekey.txt=age.key -n argocd`).
- Produces: `helm install argocd-entry deploy/platform/argocd-entry --set env=dev,gitBranch=<поточна гілка>` (Task 3 `dev-up.sh` викликає після secrets); ArgoCD у ns `argocd`, здатний читати `secrets://`-valuesFiles; застосунок `platform-root`.

> **Реалізовано з відхиленнями:** bootstrap — `scripts/dev-bootstrap.sh` (викликається з `dev-up.sh`): namespace, `argocd-age-key`, секрет доступу до приватного репо `repo-kbot` (GitHub-токен з `.env`, у git не потрапляє), `helm upgrade --install`. Root Application — post-install/upgrade hook (CRD ставиться тим самим релізом). Deployment-и мають префікс `argocd-entry-*` (напр. `argocd-entry-repo-server`). `applicationSet` вимкнено `replicas: 0` (прапора `enabled` у чарті немає). Для `secrets://` увімкнено `HELM_SECRETS_VALUES_ALLOW_PATH_TRAVERSAL` (values поза каталогом чарта) — перевірити в Task 7. Корінь Application резолвить гілку з `origin`: гілку треба запушити.

- [ ] **Step 1: Bootstrap-крок у `dev-up.sh`: створити `argocd-age-key`, якщо немає**

- [ ] **Step 2: Verify — helm-рендер**

```bash
helm template argocd-entry deploy/platform/argocd-entry --set env=dev --set gitBranch=main | grep -E "platform-root|repoServer"
```
Expected: рендер містить `platform-root` з `path: deploy/envs/dev`, `targetRevision: main`; repo-server-патч sops/age.

- [ ] **Step 3: Verify — встановлення**

```bash
make dev   # або: helm install argocd-entry ... && kubectl -n argocd rollout status deploy/argocd-argocd-repo-server
kubectl -n argocd get deploy
```
Expected: repo-server і server `Ready`.

- [ ] **Step 4: Commit**

```bash
git add deploy/platform/argocd-entry/ scripts/dev-up.sh
git commit -m "platform: argocd-entry chart (argocd + helm-secrets repo-server + root app)"
```

---

### Task 6: Платформні застосунки — cert-manager, traefik, redis

> **Реалізовано з відхиленнями (перевірено живим прогоном):**
> - Замість `deploy/platform/*/application.yaml` і `deploy/envs/dev/applications.yaml`: `deploy/envs/dev` — **Helm-чарт** (Applications у `templates/`), root-app передає йому `gitBranch`/`repoURL` (`helm.parameters`), тож дочірні застосунки йдуть за тією ж гілкою. Спільне джерело правди — `deploy/platform/<x>/values.yaml` + `manifests/`; Applications — multi-source (чарт + `$values` + git-каталог маніфестів).
> - Traefik → authelia: ExternalName `kbot-authelia` у docker-мережі `kind` (`docker network connect` у `dev-up.sh`), `ServersTransport` з `serverName` і `rootCAsSecrets: home-lab-root` (Secret із `tls.ca`/`ca.crt`, створює bootstrap). Перевірено: `https://auth.kbot.app.home.lab/.well-known/openid-configuration` → 200, TLS довірений через home-lab root.
> - Секрети bootstrap-ом (sops, ключ `age.key`): `traefik-wildcard`, `home-lab-root`, `redis-auth` (пароль з `kbot-secrets.enc.yaml` — те саме джерело, що й у kbot).
> - Redis: `Certificate` має sync-wave `-1` (Deployment чекає на `redis-tls`; інакше взаємне блокування). Перевірено fail-closed: чужий CA → `certificate verify failed`, без TLS → reset, без пароля → `NOAUTH`.
> - **apiserver → issuer:** адреса `192.168.128.33` із вузла недосяжна (hairpin Docker Desktop); `/etc/hosts` вузла вказує на його IP у мережі `kind` (Traefik hostPort 443). Контейнер apiserver отримує **копію** `/etc/hosts` при старті, тому `dev-up.sh` перестворює static pod, лише коли запис змінився. Перевірено: помилки `oidc authenticator` зникли.
> - Входи через Traefik (wildcard edge TLS): `auth.`, `traefik.` (дашборд `/dashboard/`, редирект з `/`) і `argocd.kbot.app.home.lab`. ArgoCD UI — HTTPS і до бекенда: `argocd-server` віддає сертифікат mesh CA (`argocd-server-tls`), Traefik перевіряє його через `rootCAs`. ArgoCD читає цей секрет лише при старті, тому `dev-bootstrap.sh` чекає сертифікат і один раз перезапускає сервер (маркер-анотація `kbot.dev/tls-sha`). Дашборд Traefik без автентифікації (dev; обмежений підмережею фаєрволом).
> - З хоста edge перевіряти на `127.0.0.1:443` (`curl --resolve …:127.0.0.1`); перевірка за LAN-адресою — з іншої машини (spec §14).

**Files:**
- Create: `deploy/platform/cert-manager/application.yaml` (helm-застосунок) + `deploy/platform/cert-manager/mesh-issuer.yaml` (ClusterIssuer selfsigned = mesh CA)
- Create: `deploy/platform/traefik/application.yaml` (helm-застосунок; hostPorts 80/443; default cert = Secret `traefik-wildcard`; route `auth.kbot.app.home.lab` → `https://<HOST_IP>:9091` через `ServersTransport` з `serverName: auth.kbot.app.home.lab` і `rootCAs` = home-lab-root (ConfigMap); HTTP/`insecureSkipVerify` заборонені)
- Create: `deploy/platform/redis/redis-tls.yaml` (з `feature/test-stand:infra/stand/redis/redis-tls.yaml`; cert через cert-manager mesh CA; `requirepass` з `kbot-secrets`)
- Create: `deploy/envs/dev/applications.yaml` (застосунки `cert-manager`, `traefik`, `redis`, посилання на `deploy/platform/*`; helm values для env)

**Interfaces:**
- Consumes: `platform-root` (Task 5) тягне цей файл; `traefik-wildcard`/`kbot-secrets` (Task 4, raw-apply у bootstrap); `HOST_IP`.
- Produces: ingress `:443` з вайлдкард-сертифікатом; `redis` з TLS; mesh CA для in-cluster сертифікатів.

- [ ] **Step 1: Bootstrap-крок: raw-apply secret-ів (`sops -d deploy/secrets/traefik-wildcard.enc.yaml | kubectl apply -f -`) у `dev-up.sh` (якщо відсутні)**

- [ ] **Step 2: Verify — застосунки синкаються**

```bash
kubectl -n argocd get applications
kubectl --kubeconfig state/kubeconfig -n default get deploy,svc
```
Expected: `cert-manager`, `traefik`, `redis` → `Synced/Healthy`; поди Running.

- [ ] **Step 3: Verify — TLS edge (вайлдкард) і OIDC discovery**

```bash
export HOST_IP=$(sh scripts/host-ip.sh)
curl --resolve auth.kbot.app.home.lab:443:$HOST_IP \
     --cacert certs/home-lab-root.pem -s -o /dev/null -w '%{http_code}\n' \
     https://auth.kbot.app.home.lab/.well-known/openid-configuration
openssl s_client -connect $HOST_IP:443 -servername auth.kbot.app.home.lab </dev/null 2>/dev/null | openssl x509 -noout -subject
```
Expected: HTTP 200; subject = `CN=*.kbot.app.home.lab` (не kind-сертифікат). Backend-TLS: у логах Traefik немає `x509`/`tls` помилок до authelia; `curl --cacert certs/home-lab-root.pem https://auth.kbot.app.home.lab:9091/api/health` теж 200 (authelia справді на TLS).

- [ ] **Step 4: Verify — Redis TLS (fail closed)**

Витягти mesh-CA (CA redis-сертифіката) з Secret cert-manager'а у `state/redis-ca.crt`; запустити одноразовий под `redis:7` з CA, змонтованим через ConfigMap, і паролем із Secret `kbot-secrets` (`REDIS_PASSWORD`):
```bash
kubectl --kubeconfig state/kubeconfig run redis-cli --rm -it --image=redis:7 --restart=Never -- \
  sh -c 'redis-cli --tls --cacert /ca/ca.crt -h redis -a "$REDIS_PASS" ping'
```
Expected: `PONG`; з невідповідним CA — з'єднання НЕ встановлюється.

- [ ] **Step 5: Commit**

```bash
git add deploy/platform/ deploy/envs/dev/ scripts/dev-up.sh
git commit -m "platform: cert-manager, traefik (wildcard edge), redis tls via root app"
```

---

### Task 7: Workload — kbot через ArgoCD

> **Реалізовано з відхиленнями (перевірено живим прогоном):**
> - Чарт сам рендерить Secret `kbot-secrets` зі значень `secrets.*` (`templates/secret.yaml`); `*_FILE` генеруються з ключів Secret (`range`), тож у середовищі пода лише `TELE_TOKEN_FILE`/`REDIS_PASSWORD_FILE`, самих значень немає. Ключ `existingSecret` перейменовано на `secretName`. Шлях файлів лишився `/secrets` (як у чарті), а не `/etc/kbot/secrets`.
> - Application `kbot` — один source: `valueFiles` `../envs/dev/kbot-values.yaml` і `secrets://../secrets/kbot-secrets.enc.yaml` (відносно чарта). Це підтвердило, що `HELM_SECRETS_VALUES_ALLOW_PATH_TRAVERSAL` дозволяє values поза каталогом чарта: застосунок `Synced/Healthy`.
> - Образу в ghcr ще нема (CI — Task 8): `make dev-image` (`scripts/dev-image.sh`) збирає образ із тегом із `kbot-values.yaml` і завантажує його в kind (`pullPolicy: IfNotPresent`). Для приватних образів ghcr у Task 8 потрібен секрет `ghcr` (`imagePullSecrets`).
> - Бот у кластері: под `Running`, 0 перезапусків. `telebot.NewBot` викликає `getMe`, тому з хибним токеном процес падав би. Відповідь у Telegram перевіряє користувач.

**Files:**
- Modify: `deploy/kbot/` (Secret з `secrets.TELE_TOKEN` helm-secrets; env `TELE_TOKEN_FILE=/etc/kbot/secrets/TELE_TOKEN`; volume mount; envFrom ConfigMap)
- Create: `deploy/envs/dev/kbot-values.yaml` (image.repository `ghcr.io/pervent/kbot`, `image.tag: sha-localplaceholder`, replicaCount 1, Recreate)
- Modify: `deploy/envs/dev/applications.yaml` (+застосунок `kbot`: path `deploy/kbot`, valuesFiles [`deploy/envs/dev/kbot-values.yaml`, `secrets://deploy/secrets/kbot-secrets.enc.yaml`])

**Interfaces:**
- Consumes: `secrets://`-механізм repo-server (Task 5), chart (Task 1), `readEnvOrFile` (вже в main).
- Produces: працюючий kbot-под у dev; патерн, що повторює staging у `deploy/envs/staging/` (values для infra-репо).

- [ ] **Step 1: Verify — под Running і токен із файлу**

```bash
kubectl --kubeconfig state/kubeconfig -n default get pods -l app.kubernetes.io/name=kbot
kubectl --kubeconfig state/kubeconfig -n default exec deploy/kbot -- ls /etc/kbot/secrets
```
Expected: под `Running` (не CrashLoop — `readEnvOrFile` знайшов файл); у поді немає TELE_TOKEN у env-плейнтексті (тільки `TELE_TOKEN_FILE`).

- [ ] **Step 2: Verify — застосунок GitOps-статус**

```bash
kubectl -n argocd get application kbot
```
Expected: `Synced/Healthy`.

- [ ] **Step 3: Verify — бот відповідає** (якщо TELE_TOKEN не плейсхолдер)

В Telegram: надіслати `hello` боту. Expected: відповідь за наявною hello-логікою; подові логи без помилок токена.

- [ ] **Step 4: Commit**

```bash
git add deploy/kbot deploy/envs/dev/
git commit -m "platform: kbot workload via argocd with sops values and *_FILE token"
```

---

### Task 8: CI — main: build + push sha + bump dev

> **Реалізовано з відхиленнями:**
> - Воркфлоу: `test` (vet/test) → `image` (buildx, multi-arch amd64+arm64, push `sha-<7>` лише на `push`, у PR збірка без push) → `bump-dev` (лише `main`; `concurrency: bump-dev`, `git pull --rebase`, коміт з `[skip ci]`). Тег `v*` додається в Task 9. Перевірено `actionlint` (чисто) і dry-run `sed` на копії `kbot-values.yaml` (змінюється один рядок `tag:`).
> - Bump пушить у `main` через `GITHUB_TOKEN` (`contents: write`): якщо `main` захищена, потрібен bot-PAT (spec §14). `GITHUB_TOKEN`-коміти й так не запускають воркфлоу.
> - Для pull приватних образів ghcr `dev-bootstrap.sh` створює секрет `ghcr` із `GITHUB_TOKEN` (потрібен scope `read:packages`; перевірити після першого образу).
> - `dev-up.sh`: перестворення apiserver тепер перевіряє `/etc/hosts` **самого процесу apiserver** (а не файл вузла) і обробляє кілька sandbox-ів (раніше падало, коли їх було два).

**Files:**
- Create: `.github/workflows/ci.yaml` (переробка з `feature/test-stand:.github/workflows/ci.yaml`: vet/test → buildx multi-arch → push `:sha-<short>` → bump-джоба: commit `deploy/envs/dev/kbot-values.yaml` з `[skip ci]` у заголовку)

**Interfaces:**
- Consumes: чарт і values з Tasks 6-7; `IMAGE=ghcr.io/pervent/kbot`.
- Produces: на кожен merge у `main` — образ `sha-<short>` у ghcr + bump-коміт; dev-ArgoCD тягне оновлення.

- [ ] **Step 1: Verify — воркфлоу-синтаксис**

```bash
python -c "import yaml,sys; yaml.safe_load(open('.github/workflows/ci.yaml'))" 2>/dev/null || npx --yes js-yaml .github/workflows/ci.yaml > /dev/null
```
Expected: без помилок YAML.

- [ ] **Step 2: Commit**

```bash
git add .github/workflows/ci.yaml
git commit -m "ci: build multi-arch sha images on main and bump dev values"
```

- [ ] **Step 3: Verify — PR-ран зелений (без bump: bump — тільки на `main`)**

```bash
git push -u origin feature/platform
gh pr create --draft --fill
```
Expected: Actions-ран на PR успішний (vet/test/build/push sha-образу); bump-коміту немає. (Live-перевірка bump на main — Task 10, після фінального merge.)

---

### Task 9: CI — tag: SBOM + cosign + авто-PR у `release/staging`

> **Результати / відхилення (виконано):**
> - Тег `v*` обробляє той самий воркфлоу: `image` пушить `:vX.Y.Z` (metadata `type=ref,event=tag`), job `release` (лише для тегів, лише якщо коміт тега є в `main`) підписує образ **за digest** (cosign keyless, OIDC `id-token: write`), додає SBOM (syft/`anchore/sbom-action`) як attestation і відкриває PR `release/bump-<tag>` → `release/staging`. Нові actions закріплені на SHA.
> - Виправлено версію `v0.0.0` у боті: у Docker-збірці немає `.git`, тож `git describe` не працював. Тепер `Dockerfile` приймає `ARG VERSION`, CI передає `git describe --tags --always` (checkout з `fetch-depth: 0`).
> - Для PR потрібен дозвіл репозиторію *Settings → Actions → Allow GitHub Actions to create pull requests*; якщо `release/staging` захищена — bot-PAT.
> - `release/staging` треба засіяти з `main` (після merge цієї гілки) перед першим тегом.

**Files:**
- Modify: `.github/workflows/ci.yaml` (+джоб `release` на `push: tags: ['v*']`: push `:vX.Y.Z`, syft SBOM, cosign sign (червоне зі старого воркфлоу), створити/оновити гілку `release/staging` → commit bump `deploy/envs/staging/kbot-values.yaml` → `gh pr create --base release/staging`)

**Interfaces:**
- Consumes: `deploy/envs/staging/kbot-values.yaml` (створити тут: image.tag = останній тег).
- Produces: на тег — підписаний образ+SBOM і PR з бампом; merge PR = релізне рішення.

- [ ] **Step 1: Створити `deploy/envs/staging/kbot-values.yaml`** (image.repository `ghcr.io/pervent/kbot`, `image.tag: v1.0.5` — чіп до першого релізного тегу)

- [ ] **Step 2: Дописати release-джобу у воркфлоу і перевірити синтаксис**

```bash
python -c "import yaml; yaml.safe_load(open('.github/workflows/ci.yaml'))" 2>/dev/null || npx --yes js-yaml .github/workflows/ci.yaml > /dev/null
```
Expected: без помилок YAML.

- [ ] **Step 3: Створити `release/staging` на origin (насіння з поточного HEAD feature-гілки; живий тег-тест — Task 10)**

```bash
git push origin feature/platform:refs/heads/release/staging
```

- [ ] **Step 4: Commit**

```bash
git add .github/workflows/ci.yaml deploy/envs/staging/
git commit -m "ci: tag release pipeline (sbom, cosign, auto-pr to release/staging)"
```

---

### Task 10: README + фінальний merge + живі CI-перевірки + приймальний чекліст

**Files:**
- Modify: `README.md` (як підняти dev: передумови — Git Bash, Docker Desktop, kind, kubectl, helm, sops+age; `make dev`; довіра `certs/home-lab-root.pem` на ПК/телефоні; DNS-налаштування пристроїв на dnsmasq; релізний потік тег → PR)

**Interfaces:**
- Consumes: усе вище (Tasks 1-9).

- [ ] **Step 1: Фінальний merge у main і перевірка dev-bump (Review Focus 4)**

```bash
git checkout main && git merge feature/platform && git push origin main
```
Expected: merge-ран зелений; з'явився коміт `[skip ci] bump dev image to sha-<...>`; **новий Actions-ран від нього НЕ стартує**; `deploy/envs/dev/kbot-values.yaml` оновлений.

- [ ] **Step 2: Живий реліз: тег → release-ран (Review Focus 5)**

```bash
git tag v1.0.6 && git push origin v1.0.6
```
Expected: ран успішний; `ghcr.io/pervent/kbot:v1.0.6` + SBOM + cosign-підпис (`cosign verify`); **PR у `release/staging` існує** з бампом `image.tag: v1.0.6` (якщо PR не відкрився — `permissions: contents:write, pull-requests:write` у воркфлоу; далі bot-PAT за потреби).

- [ ] **Step 3: Verify — rollback-семантика**

```bash
gh pr merge <n> --merge
```
Expected: `release/staging` містить `image.tag: v1.0.6`; revert-PR повертає попереднє значення. (Стейджинг-кластера ще немає — сам sync = відкладений пункт spec §13.)

- [ ] **Step 4: Приймальний чекліст spec §13 (dev-пункти)**

`make dev-reset && make dev` з чистого клона → усі dev-пункти PASS; стейджинг-пункти позначити відкладеними до infra-репо.

- [ ] **Step 5: Commit README**

```bash
git add README.md
git commit -m "docs: dev environment and release flow readme"
```

---

## Self-Review

**Покриття spec:** §5 dev-середовище → Tasks 2,3; §6 CA/TLS → Tasks 3,6; §7 промоція → Tasks 8,9; §8 секрети → Task 4 (+5,7); §9 CI → Tasks 8,9; §10 структура → Task 1 (та кожен); §11 інтерфейс infra → Task 7 (staging values як контракт); §12 доля гілки → Task 1; §13 чекліст → Task 10; §14 ризики → Review Focus.

**Стейджинг-кластер не існує** — Items §13 про staging sync помічені відкладеними (Task 10 Step 3): це чесна межа цього плану; сам infra-репо — окремий проєкт.
