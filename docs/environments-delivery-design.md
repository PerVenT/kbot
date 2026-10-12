---
title: Середовища і доставка — дизайн платформи kbot
date: 2026-10-12
tags:
  - kbot
  - design-doc
  - devops
  - gitops
  - kind
  - k3s
  - oidc
  - sops
description: Dev-середовище однією командою, промоція «тег → staging» через GitOps, межі репозиторіїв kbot/infra. Шаблон DevOps-доставки, придатний для будь-якого продакшн.
version: 0.1.1
---

# Середовища і доставка — дизайн платформи kbot

> Design Doc за конвенціями: проблема, рішення, відкинуті альтернативи, вплив на
> безпеку. Замінює собою `docs/test-stand.md` та `docs/gitops-delivery-design.md`.

## 1. Проблема

`feature/test-stand` (46 комітів) мішає субстрат (Vagrant + shell-провізіонери),
платформний шар і доставку в одній гілці. «Тестовий стенд» виріс до майже прод:
OIDC-apiserver, TLS-Redis, ArgoCD, Image Updater, SOPS. Shell-скрипти не дають
гарантованої ідемпотентності, стенд не піднімається одною командою, і його
неможливо прийняти в `main` без великого рев'ю й переписування. Водночас сам
застосунок kbot — досі hello-бот.

Потрібен **DevOps-шаблон**: застосунок + доставка, що працюють однаково в
локальному dev і на «справжньому» k3s/k8s, з одним джерелом правди для
платформного шару.

## 2. Ціль і критерії успіху

- Розробник з клонованого репо піднімає dev **однією командою** (`make dev`),
  без доступу до baremetal.
- Dev і staging — **клони аж до субстрату**: платформний k8s-шар і workload —
  байт-у-байт однакові манифести; відрізняються лише домен, issuer-URL, values
  і субстрат.
- **Тег = реліз**: `vX.Y.Z` → CI будує і підписує образ, відкриває PR з бампом
  версії; merge PR = рішення про реліз; ArgoCD синкає чарт і образ **разом**,
  з одного коміту.
- Жодних ручних `kubectl apply` ні в dev, ні в staging. Секрети в Git — лише
  шифротекстом.

## 3. Межі

**Входить:** dev-середовище (compose + kind), промоція (CI + GitOps), схема
CA/TLS, секрети, цільова структура репо, інтерфейс до infra-репо.

**Не входить (окремі підпроєкти):**

- застосунок kbot MVP — свій дизайн і план (`docs/mvp-design.md`);
- infra-репо: ОС baremetal, кластери k3s, managed-ноди (ansible + tofu) — свій
  життєвий цикл, своя специфікація там;
- Mini App, метрики — відкладено (див. `docs/mvp-design.md`).

## 4. Архітектура: шари і два репо

```
kbot-репо (цей)                             infra-репо (окремий)
────────────────────────────                ────────────────────────────
compose.yaml ─► authelia + dnsmasq          ansible ─► baremetal ОС, к3s
make dev ─► kind create (в Docker)                   tofu ────► managed-ноди
make dev ─► helm install argocd-entry ┐     ansible ─► helm install argocd-entry
                                      │      (чарт звідси ↑, values staging)
                                      │      ────────────────────────────
                ArgoCD (bootstrap «пушем» у кожному середовищі)
                                      │
  платформний шар: cert-manager (mesh-CA), Traefik (ingress), Redis (TLS)
  workload: kbot (Helm-чарт, ArgoCD Application)
  ← deploy/ — джерело правди для всіх середовищ
```

Правила шарів:

- **Нижче ArgoCD — субстрат.** Dev = compose + Makefile; staging/prod =
  ansible + tofu (infra-репо). Різні інструменти, однакова роль.
- **Bootstrap ArgoCD — спільна точка входу обох середовищ.** Helm-чарт
  `deploy/platform/argocd-entry`: dev ставить його `make dev`, staging —
  ansible (infra-репо). Все вище ArgoCD тягнеться GitOps-ом звідси.
- **Image Updater вилучено.** Джерело версії — виключно git (як для dev,
  так і для staging): один механізм, нуль зайвих сервісів.
- **Authelia і dnsmasq — субстратні сервіси** (у «справжньому» проді
  OIDC-провайдер зовнішній). Конфіг клієнтів/користувачів authelia — спільний
  звідси (`deploy/platform/oidc/`), субстрат лише його запускає.
- **Відкинуті альтернативи:** Vagrant+shell (немає ідемпотентності і
  декларативності), staging = kind-on-VM (не «справжній» кластер, слабка
  схожість із прод), Image Updater (друге джерело правди версій), k3s у
  dev (важчий цикл, ніша kind не покриває), монорепо з infra (шаблон
  прив'язується до конкретного заліза).

## 5. Dev-середовище

Compose керує лише **стабільним** субстратом; kind-вузол ephemeral — його
створює CLI `kind` на кроці bootstrap (kind і так сам створює свій контейнер).

| compose-сервіс | Роль |
|---|---|
| `authelia` | OIDC issuer; **сам термінує TLS** на `:9091` (`auth-kbot.pem/.key`); Traefik проксує на нього по HTTPS, ніколи по HTTP |
| `dnsmasq` | `:53`; зона `kbot.app.home.lab` → IP хоста; решта → upstream |

**`make dev`:**

1. перевірка деп (docker, kind, kubectl, helm);
2. `docker compose up -d` (authelia, dnsmasq);
3. `kind create cluster`: extraPortMappings **80/443** (Traefik) + **6443**;
   `certSANs: api.kbot.app.home.lab, 127.0.0.1, localhost` (локальний
   kubectl ходить на loopback: хост не досягає власної LAN-адреси через
   Docker Desktop; віддалені клієнти — на `api.kbot.app.home.lab`);
   вузол отримує запис `/etc/hosts` для зони (apiserver має резолвити
   issuer); structured-authn конфіг (issuer
   `https://auth.kbot.app.home.lab`, CA-bundle = home-lab root); kubeconfig →
   `state/`;
4. секрети dev: якщо `deploy/secrets/*.enc.yaml` відсутні — bootstrap шифрує
   локальні секрети (wildcard-ключ для default cert Traefik, `TELE_TOKEN`)
   через SOPS з локальним age-ключем; age-ключ подається ArgoCD repo-server;
5. `helm install` **argocd-entry** (values dev) → ArgoCD + кореневий
   Application (гілка `main`);
6. ArgoCD тягне платформний шар (cert-manager, Traefik, Redis) +
   Application kbot; wait-ready; друк URL-ів і шляхів.

**`make dev-down`** — kind delete + compose down; `state/` (kubeconfig,
сертифікати) лишається. **`make dev-reset`** — видалити `state/` і підняти
з нуля. Обидва шляхи — ідемпотентні.

Dev-цикл через git: merge у `main` → CI білдить `:sha-<short>` → CI робить
bump-коміт `envs/dev` (з `[skip ci]`, щоб не зациклити пайплайн) → ArgoCD
авто-sync оновлює под.

## 6. CA і TLS

Нічого не генеруємо: CA — **вхід**, а не вихід. Наявні артефакти (тека
`certs/`, гітігнорована):

| Артефакт | Роль | Дійсний до |
|---|---|---|
| `home-lab-root.pem` | **edge-trust**: довіра пристроїв (ПК/телефон), structured-authn apiserver (issuer CA-bundle) | 2036 |
| `wildcard-kbot.pem/.key` | **edge TLS**: default cert Traefik, усі імена `*.kbot.app.home.lab` (включно з `auth.`) | Oct 2027 |
| `auth-kbot.pem/.key` | **backend TLS**: серверний сертифікат authelia (SAN лише `auth.kbot.app.home.lab`); Traefik перевіряє його через home-lab root | Oct 2027 |
| cert-manager self-signed CA | **mesh-trust**: тільки всередині кластера (Redis-TLS тощо) | безстроково, у кластері |

Розподіл «edge/mesh» як у справжньому проді: зовнішній користувач довіряє
одному root; внутрішній трафік — власному CA кластера, ключі home-lab root
у кластер не їдуть (і не можуть: підписний ключ `home.lab app CA` на цій
машині відсутній).

- **Єдиний TLS-вхід — Traefik (80/443)**: `auth.kbot.app.home.lab`
  маршрутизується до субстратного authelia (Service без Selector /
  ExternalName → gateway хоста); issuer portless.
- **authelia недоступна ззовні:** порт `9091` публікується лише на
  `127.0.0.1` (перевірки з хоста); назовні — тільки через Traefik (443).
  Traefik досягає authelia **по імені контейнера `kbot-authelia` у docker-
  мережі `kind`** (Service `ExternalName`; `dev-up.sh` підключає контейнер
  до мережі при кожному запуску) — IP хоста в git не потрапляє.
- **Traefik → authelia — лише HTTPS (HTTP заборонено).** authelia
  віддає `auth-kbot.pem`. SAN сертифіката — лише ім'я, а бекенд адресується
  за IP хоста, тому Traefik використовує `ServersTransport` із
  `serverName: auth.kbot.app.home.lab` і `rootCAs` = `home-lab-root.pem`
  (публічний сертифікат, у кластер як ConfigMap). `insecureSkipVerify` не
  використовується. Це окрема TLS-сесія від edge-сесії клієнта.
- **Apiserver:** `certSANs` у kind-конфізі (SAN додається у kind-івський
  serving-cert); kubeconfig несе kind-CA; зовнішнє керування кластером не
  потребує home-lab сертифікатів. Стейджинг — той самий патерн через
  `tls-san` у k3s. Serving-cert apiserver — внутрішня справа кластера.
- Домен dev — `kbot.app.home.lab` (без env-префіксів): сертифікат dev-only;
  staging/prod отримають власний набір і домен від infra-репо.
- **Обмеження:** leaf-терміни Oct 2027 — поновлювати через `home.lab app CA`
  там, де він живе; нові SAN поза `*.kbot.app.home.lab` локально не підписати.

## 7. Промоція: тег → staging

- `deploy/envs/dev/` — тягне `main`, образ `:sha-<short>` (бамп CI-комітом).
- `deploy/envs/staging/` — тягне гілку **`release/staging`**, чіп-версія
  `vX.Y.Z` (бамп через PR).

**Потік релізу:**

1. merge у `main` → CI: vet/test/build, push `ghcr.io/pervent/kbot:sha-<short>`;
2. готовність → анотований тег `vX.Y.Z` → CI: той самий пайплайн + push
   `:vX.Y.Z`, SBOM (syft), cosign; **авто-PR у `release/staging`**: бамп
   `envs/staging` `image.tag: vX.Y.Z`;
3. merge PR = рішення про реліз → ArgoCD staging синкає чарт і образ разом;
4. rollback = revert того PR → ArgoCD повертає стан.

Гілка `release/staging` ізолює staging від merge-потоку в `main`. Prod потім
— та ж механіка через `release/prod` з ручним sync-гейтом.

## 8. Секрети

- **SOPS + age**: `deploy/secrets/*.enc.yaml` + `.sops.yaml` (creation rules
  per env); ArgoCD repo-server з sops-тулінгом; age-ключ: dev — локальний
  (`age.key`, гітігнорований), staging — продувається infra-репо при
  bootstrap ArgoCD.
- Секрети k8s — через `*_FILE` (реалізовано `readEnvOrFile`, уже в `main`):
  значення монтується файлом, застосунок читає. Нічого нового не треба.
- Приватні ключі й age-ключі — **ніколи** в git (`.gitignore`: `certs/`,
  `age.key`, `state/`).

## 9. CI

- **PR/main:** `go vet ./...`, `go test ./...`, build (multi-arch amd64/arm64),
  push `:sha-<short>` (тільки main); на main — bump-коміт `envs/dev` з
  `[skip ci]`.
- **Тег `vX.Y.Z`:** vet/test/build, push `:vX.Y.Z`, SBOM (syft), cosign,
  авто-PR у `release/staging`.
- Основа: **distroless nonroot** образ (червоне з `feature/test-stand`).

## 10. Цільова структура репо

```
deploy/
  platform/
    argocd-entry/        # чарт: bootstrap ArgoCD + кореневий Application
    oidc/                # конфіг authelia (клієнти/користувачі) — спільний
    cert-manager/        # mesh-CA issuer
    traefik/             # ingress + default cert (wildcard)
    redis/               # TLS
  kbot/                  # Helm-чарт застосунку
  envs/
    dev/                 # values dev: main, :sha-<short>
    staging/             # values staging: release/staging, :vX.Y.Z
  secrets/               # SOPS-шифротексти + .sops.yaml
compose.yaml             # authelia, dnsmasq
Makefile                 # dev / dev-down / dev-reset
certs/                   # (ignored) наявні сертифікати
state/                   # (ignored) kubeconfig, артефакти dev
.github/workflows/       # CI
docs/                    # специфікації і плани
```

## 11. Інтерфейс до infra-репо

**Infra надає:** кластер k3s (staging/prod) + kubeconfig-контексти;
встановлені сертифікати свого домену; DNS зони; bootstrap ArgoCD через
**цей** чарт `argocd-entry` (values staging); age-ключ у ArgoCD; managed-ноди
(tofu).

**Цей репо надає:** усе вище ArgoCD — платформний шар і workload, GitOps-ом.

Межа жорстка: нуль ansible/tofu тут; нуль знань про застосунок там.

## 12. Доля `feature/test-stand`

Гілка **не мерджиться**; лишається як reference; видаляється після
реалізації. Робочу теку почистити від залишків (`infra/` з `.vagrant`,
`state/`).

- **Червоне:** Dockerfile (distroless nonroot); CI-воркфлоу (SBOM + cosign);
  Helm-чарт kbot (переробка в `deploy/kbot/`); SOPS-патерн + `.sops.yaml`;
  результати spike (`docs/spike-device-flow.md`: refresh-токен видається, у
  k8s ходимо ID-токеном); уроки kind structured-authn (`certSANs`,
  authentication-config, extraMounts).
- **Вигине без сліду:** `infra/stand/**` (Vagrant, shell-провізіонери,
  шаблони, SMB-костилі); `docs/test-stand.md`, `docs/gitops-delivery-design.md`
  (замінені цим дизайном); Image Updater wiring.

## 13. Чекліст приймання

- [ ] З клонованого репо, без доступу до baremetal: `make dev` → за один
      прогін compose + кластер Ready, ArgoCD Synced, kbot відповідає, TLS
      довірений через home-lab root, зона `kbot.app.home.lab` резолвиться.
- [ ] `make dev-down && make dev` — ідемпотентно; `make dev-reset` → повний
      рестарт працює.
- [ ] Merge у main → CI: образ `:sha-<short>` + bump dev → под dev оновився.
- [ ] Тег `vX.Y.Z` → CI: образ + SBOM + cosign + PR у `release/staging`;
      merge → staging синкує чіп-версію; revert → відкат.
- [ ] У git — лише шифротекст секретів; `TELE_TOKEN` через `*_FILE`
      працює in-cluster; жодного ручного `kubectl apply`.

## 14. Ризики й застереження

- **Порт 53 на Windows-хості** (dnsmasq): **підтверджено конфлікт** —
  `:53` тримає Windows ICS (`SharedAccess`, `ipnathlp.dll`), а публікація
  `<LAN-IP>:53` у Docker Desktop приймається, але трафік до контейнера не
  доходить. dnsmasq публікується на `DNS_PORT` (за замовч. **5300**; `5353`
  займає mDNS). Клієнти не ходять на нестандартний порт — потрібен DNS-
  форвардер зони на `:5300` або hosts-записи.
- **Windows Firewall:** адаптер у категорії `Public` без allow-правил для
  Docker блокує вхідні за LAN-адресою (з loopback усе працює). Дозволено
  лише `LocalSubnet`: UDP `5300`; TCP `5300`, `443`, `6443`. Порти `9091`
  (authelia) і `80` навмисно закриті. З самого хоста на його LAN-адресу
  Docker Desktop не пропускає — перевіряти з іншої машини.
- **Годинник хоста:** authelia падає на NTP-перевірці при зсуві >3с;
  у dev це `ntp.disable_failure: true` (попередження, не фатально).
- **Порти 80/443** можуть бути зайняті локальними сервісами — перевірити.
- **Docker Desktop (Windows)** publish портів: доступ із телефона по LAN
  залежить від behavior Docker Desktop + Windows Firewall — якщо ні, dev
  лишиться доступним лише з ПК (прийнятно для dev).
- **Leaf-терміни (Oct 2027)** — календарне нагадування у tracker.
- **Дрейф `release/staging`** від `main`: періодичний rebase/refresh PR.
- **Авто-PR у захищену гілку:** GITHUB_TOKEN не відкриє PR у protected
  `release/staging` — потрібен bot-PAT (зазначити в реалізації CI).
- **Bump-коміт CI у main:** обов'язковий `[skip ci]` проти зациклення.

## 15. Змінні середовища (параметри)

| Змінна | Dev | Примітка |
|---|---|---|
| `DOMAIN` | `kbot.app.home.lab` | dev-only; staging — домен infra |
| `OIDC_ISSUER` | `https://auth.kbot.app.home.lab` | portless, за Traefik |
| `OIDC_CLIENT_ID` | `kbot` | як у spike |
| `IMAGE` | `ghcr.io/pervent/kbot` | |
| `K8S_VERSION` | 1.31+ | structured authentication |
| `UPSTREAM_DNS` | `192.168.129.32` | для dnsmasq dev |
| `DNS_PORT` | `5300` | опублікований порт dnsmasq (`:53` зайнятий ICS) |
| `HOST_IP` | LAN IPv4 хоста | `scripts/host-ip.sh`; відповідь dnsmasq для зони |
