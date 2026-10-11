# Тестовий стенд kbot — план реалізації

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Підняти відтворюваний локальний стенд (Vagrant + Hyper-V) з kind-кластером, OIDC-apiserver, TLS-Redis, RBAC і ArgoCD, доступний із ПК та телефона, і провести spike щодо refresh-токена для `device_code`.

**Architecture:** Одна VM (Ubuntu 24.04) у bridged-мережі `sw-vlan` зі статичною IP. На VM: dnsmasq для зони `kbot.test`, локальний CA, OIDC-провайдер (Authelia у docker compose), кластер kind із structured authn, TLS-Redis, ArgoCD. Уся конфігурація — декларативні файли; provision-скрипти ідемпотентні. Хост і телефон отримують CA і вказують DNS із conditional forwarder.

**Tech Stack:** Vagrant 2.4+ (провайдер `hyperv`), Hyper-V External `sw-vlan`, Ubuntu 24.04, dnsmasq, openssl, docker + docker compose, kind (k8s ≥ 1.31), Redis (TLS), Helm (ArgoCD).

**Spec:** `docs/test-stand.md`

## Global Constraints

- Провайдер віртуалізації — **Hyper-V** (`hyperv`), **не VirtualBox**. Vagrant запускається з-під **адміністратора**.
- Комутатор — наявний External **`sw-vlan`**.
- Гостьова ОС — **Ubuntu 24.04 LTS**; IP ставиться **статично в гостьовій ОС** (netplan).
- Дефолти: `VM_IP=192.168.128.60`, `VM_PREFIX=23`, `VM_GATEWAY=192.168.128.254`, `UPSTREAM_DNS=192.168.129.32`, `DOMAIN=kbot.test`, `K8S_VERSION=1.31`, `OIDC_ISSUER=https://auth.kbot.test`, `OIDC_CLIENT_ID=kbot`.
- Домен `kbot.test` обслуговує dnsmasq у VM; на `192.168.129.32` — conditional forwarder зони `kbot.test` на `VM_IP`.
- OIDC-провайдер — **замінний**: жодних хардкодів, усе через конфіг. Authelia — лише приклад.
- Redis — **обов'язково TLS** (`rediss://`) і пароль.
- Прив'язку `system:basic-user` у кластері не видаляти.
- Секрети не в Git у плейнтексті (застосунок ними ще не користується на цьому етапі).
- Поза межами цього плану (окремий підпроєкт «GitOps і доставка»): CI, Helm-чарт kbot, ArgoCD Image Updater, SOPS-секрети, деплой самого бота.

## Review Focus

- **Hyper-V і адмін-права:** якщо Vagrant запущено не з-під адміністратора або `sw-vlan` відсутній, `vagrant up` падає. Перевірка в Task 1.
- **Замкнене коло apiserver↔провайдер:** apiserver стартує раніше за OIDC-провайдера й тимчасово не може дістати JWKS. Перевірка в Task 7 (кластер піднімається, OIDC підхоплюється після появи провайдера).
- **Телефон не резолвить `kbot.test`:** без conditional forwarder `auth.kbot.test` недоступний з телефона. Перевірка в Task 11.
- **CA не довірений на пристрої:** попередження браузера й відмова WebAuthn (потрібен secure context). Перевірка в Task 11.
- **IP у домені замість стабільного імені:** issuer має бути `https://auth.kbot.test`, а не IP. Перевірка в Task 6.

---

### Task 1: Каркас стенда і VM

**Files:**
- Create: `infra/stand/Vagrantfile`
- Create: `infra/stand/provision/00-base.sh`
- Create: `infra/stand/README.md`
- Create: `infra/stand/.gitignore` (ігнорувати `certs/`, `state/`, `*.retry`)

**Interfaces:**
- Produces: VM `kbot-stand` з Hyper-V, доступна по SSH і bridged-адресі; базові пакети (curl, jq, openssl, apt-transport-https).

- [ ] **Step 1: Створити `Vagrantfile`**

Описати одну VM: box `bento/ubuntu-24.04` (або `generic/ubuntu2404`), провайдер `hyperv`, `vmname = "kbot-stand"`, `memory = 8192`, `cpus = 4`, прив'язка до комутатора `sw-vlan`, synced folder `state/` на хост.

- [ ] **Step 2: Створити `provision/00-base.sh`**

Ідемпотентний скрипт: `apt-get update`, встановлення `curl jq openssl ca-certificates gnupg`, вимкнення swap (потрібно kind).

- [ ] **Step 3: Перевірити, що провайдер і комутатор доступні**

Run (PowerShell від адміністратора): `vagrant up`
Expected: VM створена без помилок; `vagrant status` → `running`.

- [ ] **Step 4: Перевірити доступ по SSH**

Run: `vagrant ssh -c "uname -a && echo OK"`
Expected: рядок з `Ubuntu` і `OK`.

- [ ] **Step 5: Commit**

```bash
git add infra/stand/Vagrantfile infra/stand/provision/00-base.sh infra/stand/README.md infra/stand/.gitignore
git commit -m "infra(stand): vagrant + hyperv vm skeleton"
```

---

### Task 2: Статична IP (netplan)

**Files:**
- Create: `infra/stand/provision/10-network.sh`
- Create: `infra/stand/netplan/50-kbot.yaml.tpl`

**Interfaces:**
- Consumes: VM з Task 1.
- Produces: стабільна адреса `VM_IP/VM_PREFIX` зі шлюзом `VM_GATEWAY` і DNS `UPSTREAM_DNS`.

- [ ] **Step 1: Створити шаблон netplan**

Конфіг для інтерфейсу Hyper-V (`eth0`): static `addresses`, `routes` (default → `VM_GATEWAY`), `nameservers` (`UPSTREAM_DNS`).

- [ ] **Step 2: Створити `provision/10-network.sh`**

Підставити змінні у шаблон, покласти в `/etc/netplan/`, `netplan apply`. Ідемпотентно (перевіряти поточну адресу).

- [ ] **Step 3: Перевірити адресу і зв'язність**

Run: `vagrant ssh -c "ip -4 addr show eth0 | grep 192.168.128.60 && ping -c1 192.168.128.254"`
Expected: адреса присутня; ping успішний.

- [ ] **Step 4: Перевірити доступ з хоста**

Run (PowerShell): `ping 192.168.128.60`
Expected: відповідь.

- [ ] **Step 5: Commit**

```bash
git add infra/stand/provision/10-network.sh infra/stand/netplan/50-kbot.yaml.tpl
git commit -m "infra(stand): static netplan addressing"
```

---

### Task 3: dnsmasq для зони `kbot.test`

**Files:**
- Create: `infra/stand/provision/20-dnsmasq.sh`
- Create: `infra/stand/dnsmasq/kbot.test.conf`

**Interfaces:**
- Consumes: статична IP (Task 2).
- Produces: у VM на :53 резолвиться `auth.kbot.test`, `api.kbot.test`, `*.kbot.test` → `VM_IP`; решта форвардиться на `UPSTREAM_DNS`.

- [ ] **Step 1: Створити `dnsmasq/kbot.test.conf`**

`address=/auth.kbot.test/<VM_IP>`, `address=/api.kbot.test/<VM_IP>`, `address=/.kbot.test/<VM_IP>`, `server=<UPSTREAM_DNS>`, `listen-address=<VM_IP>,127.0.0.1`.

- [ ] **Step 2: Створити `provision/20-dnsmasq.sh`**

Встановити dnsmasq, покласти конфіг (вимкнути systemd-resolved на :53, якщо заважає), перезапустити. Ідемпотентно.

- [ ] **Step 3: Перевірити резолв у VM**

Run: `vagrant ssh -c "dig +short auth.kbot.test @127.0.0.1 && dig +short example.com @127.0.0.1"`
Expected: перший — `192.168.128.60`; другий — резолвиться через upstream.

- [ ] **Step 4: Commit**

```bash
git add infra/stand/provision/20-dnsmasq.sh infra/stand/dnsmasq/kbot.test.conf
git commit -m "infra(stand): dnsmasq zone for kbot.test"
```

---

### Task 4: Локальний CA і сертифікати

**Files:**
- Create: `infra/stand/provision/30-ca.sh`
- Create: `infra/stand/certs/.gitkeep`
- Modify: `infra/stand/.gitignore` (ігнорувати `certs/*.key`, `certs/*.crt`)

**Interfaces:**
- Consumes: VM (Task 1).
- Produces: кореневий CA у `state/ca/rootCA.crt` (спільна тека) та серверний сертифікат з SAN `auth.kbot.test, api.kbot.test, *.kbot.test`.

- [ ] **Step 1: Створити `provision/30-ca.sh`**

Якщо CA немає — згенерувати (openssl): root CA, проміжний/серверний cert із SAN, викласти `rootCA.crt` у synced folder. Ідемпотентно (не перегенеровувати наявні).

- [ ] **Step 2: Перевірити сертифікат і ланцюг**

Run: `vagrant ssh -c "openssl x509 -in /etc/kbot/certs/server.crt -noout -text | grep -A1 'Subject Alternative Name' && openssl verify -CAfile /etc/kbot/certs/rootCA.crt /etc/kbot/certs/server.crt"`
Expected: у SAN перелічені `auth.kbot.test`, `api.kbot.test`, `*.kbot.test`; `verify OK`.

- [ ] **Step 3: Перевірити експорт CA на хост**

Run (PowerShell): `Test-Path infra\stand\state\ca\rootCA.crt`
Expected: `True`.

- [ ] **Step 4: Commit**

```bash
git add infra/stand/provision/30-ca.sh infra/stand/certs/.gitkeep infra/stand/.gitignore
git commit -m "infra(stand): local CA and certs for kbot.test"
```

---

### Task 5: OIDC-провайдер (Authelia, приклад)

**Files:**
- Create: `infra/stand/provision/40-oidc.sh`
- Create: `infra/stand/oidc/docker-compose.yaml`
- Create: `infra/stand/oidc/authelia/configuration.yml`
- Create: `infra/stand/oidc/authelia/users_database.yml`

**Interfaces:**
- Consumes: CA (Task 4), DNS (Task 3).
- Produces: OIDC discovery на `https://auth.kbot.test/.well-known/openid-configuration`; клієнт `kbot` з grant types `device_code`,`refresh_token`, scopes `openid profile groups offline_access`, claims `preferred_username`+`groups`; тестові користувачі admin/dev/viewer у групах `kbot-admins`/`kbot-devs`/`kbot-viewers`.

- [ ] **Step 1: Створити `oidc/authelia/configuration.yml`**

Приклад Authelia: TLS (сертифікати з Task 4), OIDC з issuer `https://auth.kbot.test`, клієнт `kbot` (confidential, device_code + refresh_token, scopes), claims_policy з `preferred_username` і `groups` в ID-токені, TTL device code 5–10 хв, lifespan ID-токена ≤ 8 год.

- [ ] **Step 2: Створити `oidc/authelia/users_database.yml`**

Три користувачі з хешами паролів (невідомі/тестові) і групами зі spec.

- [ ] **Step 3: Створити `oidc/docker-compose.yaml` і `provision/40-oidc.sh`**

compose із сервісом authelia, порт `443:9091`, монтування конфігів і сертифікатів. Скрипт піднімає compose, ідемпотентно.

- [ ] **Step 4: Перевірити discovery через TLS**

Run: `vagrant ssh -c "curl -s --cacert /etc/kbot/certs/rootCA.crt https://auth.kbot.test/.well-known/openid-configuration | jq -r '.issuer, .device_authorization_endpoint'"`
Expected: `https://auth.kbot.test` і `.../device-authorization`.

- [ ] **Step 5: Перевірити, що grant_types клієнта містять device_code**

Run: `vagrant ssh -c "curl -s --cacert /etc/kbot/certs/rootCA.crt https://auth.kbot.test/.well-known/openid-configuration | jq -r '.grant_types_supported[]'" | Select-String device_code`
Expected: присутній `urn:ietf:params:oauth:grant-type:device_code`.

- [ ] **Step 6: Commit**

```bash
git add infra/stand/provision/40-oidc.sh infra/stand/oidc
git commit -m "infra(stand): OIDC provider (authelia example) with device_code client"
```

---

### Task 6: Spike — refresh-токен і конфіденційний клієнт для `device_code`

**Files:**
- Create: `infra/stand/scripts/spike-device-flow.sh`
- Create: `docs/spike-device-flow.md`

**Interfaces:**
- Consumes: OIDC-провайдер (Task 5).
- Produces: зафіксований факт — чи видається `refresh_token` при `grant_type=device_code`, і чи приймається конфіденційний клієнт (`client_secret_basic`).

- [ ] **Step 1: Створити `scripts/spike-device-flow.sh`**

Скрипт: (1) `POST` на device-authorization з `client_id`+`client_secret` і scope зі spec; (2) вивести `user_code`+`verification_uri`; (3) опитувати token-ендпоінт з `grant_type=urn:ietf:params:oauth:grant-type:device_code`; (4) розпарсити відповідь і надрукувати, чи є `refresh_token`, чи прийнято `client_secret`.

- [ ] **Step 2: Запустити spike вручну**

Run: `vagrant ssh -c "bash /opt/kbot/scripts/spike-device-flow.sh"`
Action: підтвердити логін у браузері (ПК), дочекатися токенів.
Expected: скрипт друкує `refresh_token: present|absent` і `confidential_client: accepted|rejected`.

- [ ] **Step 3: Задокументувати результат у `docs/spike-device-flow.md`**

Записати факт, версію провайдера і наслідок для дизайну (чи потрібен повторний логін після закінчення ID-токена).

- [ ] **Step 4: Commit**

```bash
git add infra/stand/scripts/spike-device-flow.sh docs/spike-device-flow.md
git commit -m "spike: device_code refresh token and confidential client"
```

---

### Task 7: Кластер kind із OIDC-apiserver

**Files:**
- Create: `infra/stand/provision/50-kind.sh`
- Create: `infra/stand/kind/kind-config.yaml`
- Create: `infra/stand/kind/authentication-config.yaml`

**Interfaces:**
- Consumes: CA (Task 4), DNS (Task 3), OIDC-провайдер (Task 5).
- Produces: кластер k8s ≥ 1.31; apiserver довіряє issuer `https://auth.kbot.test`, `audience=kbot`, username з `preferred_username`, groups з `groups`, префікс `oidc:`; API доступний як `https://api.kbot.test:6443`; `kubeconfig` у synced folder.

- [ ] **Step 1: Створити `kind/kind-config.yaml`**

`apiServer.extraArgs["authentication-config"]=/etc/kubernetes/authn/config.yaml`; `extraMounts` конфіга автентифікації; `networking.apiServerAddress: api.kbot.test`; `extraPortMappings` 6443.

- [ ] **Step 2: Створити `kind/authentication-config.yaml`**

Structured authn: `issuer.url=https://auth.kbot.test`, `issuer.certificateAuthority` (CA стенда), `audiences=[kbot]`, `username.claim=preferred_username` (prefix `oidc:`), `groups.claim=groups` (prefix `oidc:`).

- [ ] **Step 3: Створити `provision/50-kind.sh`**

Встановити kind+kubectl, створити кластер із версією `K8S_VERSION`, викласти `kubeconfig` у synced folder.

- [ ] **Step 4: Перевірити кластер з хоста**

Run (PowerShell): `kubectl --kubeconfig infra\stand\state\kubeconfig get nodes`
Expected: один `Ready`-вузол.

- [ ] **Step 5: Перевірити, що issuer приймається apiserver**

Run: `vagrant ssh -c "kubectl get --raw /.well-known/openid-configuration 2>/dev/null || true; kubectl api-resources | head"`
Expected: apiserver відповідає; кластер функціональний (OIDC підхопиться після появи провайдера).

- [ ] **Step 6: Commit**

```bash
git add infra/stand/provision/50-kind.sh infra/stand/kind
git commit -m "infra(stand): kind cluster with OIDC structured authn"
```

---

### Task 8: Redis із TLS

**Files:**
- Create: `infra/stand/provision/60-redis.sh`
- Create: `infra/stand/redis/redis.conf`
- Create: `infra/stand/redis/redis-tls.yaml` (Deployment+Service у кластері)

**Interfaces:**
- Consumes: CA (Task 4), кластер (Task 7).
- Produces: Redis у кластері з TLS і паролем; доступний як `rediss://redis.kbot.test:6379`.

- [ ] **Step 1: Створити `redis/redis.conf`**

`tls-port 6379`, `port 0`, `tls-cert-file`, `tls-key-file`, `tls-ca-cert-file`, `requirepass` (з Secret).

- [ ] **Step 2: Створити `redis/redis-tls.yaml`**

Deployment+Service+ConfigMap+Secret (пароль), монтування сертифікатів.

- [ ] **Step 3: Створити `provision/60-redis.sh`**

`kubectl apply -f`, дочекатися `Ready`.

- [ ] **Step 4: Перевірити TLS-пінг**

Run: `vagrant ssh -c "kubectl run redis-cli --rm -it --image=redis:7 --restart=Never -- redis-cli --tls --cacert /etc/kbot/certs/rootCA.crt -h redis -a <pass> ping"`
Expected: `PONG`.

- [ ] **Step 5: Commit**

```bash
git add infra/stand/provision/60-redis.sh infra/stand/redis
git commit -m "infra(stand): TLS redis in cluster"
```

---

### Task 9: RBAC для тестових груп

**Files:**
- Create: `infra/stand/rbac/roles.yaml`

**Interfaces:**
- Consumes: кластер (Task 7), групи (Task 5).
- Produces: ClusterRole/Role + bindings для `oidc:kbot-admins`, `oidc:kbot-devs` (namespace-scoped), `oidc:kbot-viewers` (лише читання); прив'язка `system:basic-user` збережена.

- [ ] **Step 1: Створити `rbac/roles.yaml`**

viewer — `list/get` (без `pods/log`); dev — усе в одному namespace + `pods/log`; admin — усе в кластері.

- [ ] **Step 2: Застосувати**

Run: `vagrant ssh -c "kubectl apply -f /opt/kbot/rbac/roles.yaml"`
Expected: створено ClusterRole/ClusterRoleBinding/Role/RoleBinding.

- [ ] **Step 3: Перевірити поведінку ролей**

Run: `vagrant ssh -c "kubectl auth can-i delete pods --as=oidc:viewer --as-group=oidc:kbot-viewers -n default && kubectl auth can-i delete pods --as=oidc:admin --as-group=oidc:kbot-admins -n default"`
Expected: перший — `no`; другий — `yes`.

- [ ] **Step 4: Перевірити, що SSAR доступний для звичайного користувача**

Run: `vagrant ssh -c "kubectl auth can-i create selfsubjectaccessreviews --as=oidc:viewer --as-group=oidc:kbot-viewers"`
Expected: `yes`.

- [ ] **Step 5: Commit**

```bash
git add infra/stand/rbac/roles.yaml
git commit -m "infra(stand): RBAC for oidc groups"
```

---

### Task 10: ArgoCD (встановлення)

**Files:**
- Create: `infra/stand/provision/70-argocd.sh`

**Interfaces:**
- Consumes: кластер (Task 7).
- Produces: ArgoCD у кластері; доступ через `kubectl port-forward` або ingress `argocd.kbot.test`; `argocd` CLI налаштований.

- [ ] **Step 1: Створити `provision/70-argocd.sh`**

Встановити ArgoCD (Helm або `kubectl apply` маніфестів), дочекатися `Ready`.

- [ ] **Step 2: Перевірити доступність**

Run: `vagrant ssh -c "kubectl -n argocd get deploy argocd-server -o jsonpath='{.status.readyReplicas}'"`
Expected: `1`.

- [ ] **Step 3: Commit**

```bash
git add infra/stand/provision/70-argocd.sh
git commit -m "infra(stand): install argocd"
```

---

### Task 11: Налаштування хоста й телефона + наскрізна перевірка

**Files:**
- Modify: `infra/stand/README.md` (керівництво: conditional forwarder, довіра CA)
- Create: `infra/stand/scripts/verify-all.sh`

**Interfaces:**
- Consumes: усі попередні задачі.
- Produces: інструкції для `192.168.129.32` (forwarder зони `kbot.test` → `VM_IP`) і для встановлення CA на ПК/телефон; наскрізний verify-скрипт із чеклістом зі spec.

- [ ] **Step 1: Дописати в `README.md` кроки для хоста й телефона**

Conditional forwarder; імпорт `rootCA.crt` у Windows і на телефон (Android: Settings → Security → Install certificate; iOS: профіль + довіра).

- [ ] **Step 2: Створити `scripts/verify-all.sh`**

Перевірки: DNS, TLS discovery, ідемпотентність (`vagrant provision` не змінює стан), Redis PONG, RBAC `can-i`, ArgoCD ready. Кожен пункт — `PASS/FAIL`.

- [ ] **Step 3: Перевірити з ПК і телефона**

Run (ПК, PowerShell): `(Invoke-WebRequest https://auth.kbot.test/.well-known/openid-configuration).StatusCode`
Run (телефон): відкрити `https://auth.kbot.test/` у браузері.
Expected: ПК — `200` без попереджень; телефон — сторінка логіну без попередження про сертифікат.

- [ ] **Step 4: Запустити наскрізний verify**

Run: `vagrant ssh -c "bash /opt/kbot/scripts/verify-all.sh"`
Expected: усі пункти `PASS`.

- [ ] **Step 5: Commit**

```bash
git add infra/stand/README.md infra/stand/scripts/verify-all.sh
git commit -m "infra(stand): host/phone setup docs and end-to-end verify"
```

---

## Self-Review

**Spec coverage (`docs/test-stand.md`):** §3 мережа → Task 2,3,11; §4 CA/TLS → Task 4; §5 OIDC → Task 5,6; §6 kind → Task 7; §7 Redis → Task 8; §8 RBAC → Task 9; §9 GitOps → Task 10 (лише ArgoCD; решта — окремий план); §10 kbot → поза цим планом; §11 synced folder → Task 1,4,7; §12 порядок → порядок задач; §13 чекліст → Task 11; §14 змінні → Global Constraints; §15 застереження → Review Focus.

**Свідомі прогалини:** деплой kbot, CI, Image Updater, SOPS — винесено в план «GitOps і доставка». Це узгоджено з поділом на підпроєкти.

**Порядок:** spike (Task 6) стоїть після OIDC-провайдера і до кластера, бо його результат впливає на дизайн сесій застосунку і не потребує кластера.
