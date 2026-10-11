---
title: kbot — тестовий стенд (ТЗ для агента інфраструктури)
date: 2026-10-11
tags:
  - kbot
  - test-stand
  - vagrant
  - hyper-v
  - kind
  - oidc
  - gitops
description: Самодостатнє ТЗ на локальний стенд (Vagrant+Hyper-V, kind, OIDC, Redis, ArgoCD) для kbot.
version: 0.1.0
---

# kbot — тестовий стенд

> Цей документ самодостатній: його можна віддати агентові інфраструктури без
> додаткового контексту. Мета — підняти відтворюваний стенд, на якому kbot
> перевіряється як у реальному житті (OIDC → k8s RBAC, GitOps-доставка).
> Інфраструктура — **декларативна**; ручні зміни «на льоту» неприпустимі.

## 1. Що має вийти

Одна VM під керуванням Vagrant із Hyper-V. На ній: DNS, власний CA, OIDC-провайдер,
кластер kind із налаштованим OIDC-apiserver, TLS-Redis, ArgoCD та kbot, що
розгортається через GitOps. Доступ до сторінки логіну OIDC — і з ПК (Windows),
і з телефона.

## 2. Передумови на хості

- Windows із **Hyper-V** (увімкнений) і наявним **External Virtual Switch `sw-vlan`**
  (уже існує; прив'язаний до фізичного NIC).
- **Vagrant 2.4+**. Vagrant із Hyper-V вимагає запуску з-під **адміністратора**.
  Провайдер за замовчуванням: `hyperv`. VirtualBox **не використовується**.
- Мережа хоста (орієнтир): IP `192.168.128.33/23`, шлюз `192.168.128.254`,
  DNS-сервер `192.168.129.32`.

## 3. Мережа

- **Bridged (Hyper-V External `sw-vlan`)**, щоб стенд був доступний і з телефона.
- **Статична адреса в гостьовій ОС** (netplan), дефолт `192.168.128.60/23`,
  шлюз `192.168.128.254`, DNS `192.168.129.32`. Адреса — змінна.
- **Зона `kbot.test`** (`.test` — зарезервований TLD, публічно не резолвиться):
  - на VM працює **dnsmasq** (systemd), який обслуговує `kbot.test` (`auth`,
    `api`, `*`) і пересилає решту запитів на `192.168.129.32`;
  - на **`192.168.129.32`** налаштовується **conditional forwarder**: зону
    `kbot.test` пересилати на `192.168.128.60` (dnsmasq у VM).
- Issuer URL стабільний: `https://auth.kbot.test` — не залежить від IP.

## 4. CA і TLS

- Локальний CA генерується під час provision (openssl або step-ca).
- Сертифікати для `auth.kbot.test`, `api.kbot.test`, `*.kbot.test`.
- **Кореневий CA експортується у Synced Folder** для встановлення на ПК і телефон.
- Вимоги до пристроїв: на телефоні CA треба **встановити й позначити довіреним**,
  інакше будуть попередження й не спрацює WebAuthn (secure context).

## 5. OIDC-провайдер

- Приклад: **Authelia** (docker compose на VM, поза кластером), `auth.kbot.test:443`.
  Провайдер має бути **замінним**: нічого не хардкодити, споживачі беруть
  параметри з discovery/env.
- **Клієнт `kbot`:** grant types `urn:ietf:params:oauth:grant-type:device_code`
  і `refresh_token`; scopes `openid profile groups offline_access`; секрет —
  конфіденційний клієнт.
- ID-токен мусить містити **username і groups** (claims_policy), бо їх перевіряє
  kube-apiserver.
- **Тестові користувачі й групи** (файловий backend):
  | Користувач | Група | Призначення |
  |---|---|---|
  | admin | `kbot-admins` | повний доступ |
  | dev | `kbot-devs` | лише свій namespace |
  | viewer | `kbot-viewers` | тільки читання |
- TTL device code: 5–10 хв. ID-токен: ≤ 8 год.

## 6. Кластер kind

- kind + Docker на VM. Версія k8s: **≥ 1.31** (structured authentication).
- `kubectl` API публікується як **`api.kbot.test:6443`** (щоб працював і з Windows).
- **apiserver OIDC** через `--authentication-config` (файл `AuthenticationConfiguration`):
  - `issuer.url = https://auth.kbot.test`; `issuer.certificateAuthority` — CA стенда;
  - `audiences = ["kbot"]`;
  - `username.claim = preferred_username`, префікс `oidc:`;
  - `groups.claim = groups`, префікс `oidc:`.
- Файл конфігурації монтується в node вузла (kind `extraMounts`), шлях додається
  в `apiServer.extraArgs`.
- Зауваження: apiserver може стартувати до появи OIDC-провайдера — structured
  authn ініціалізується асинхронно й докидає JWKS пізніше.

## 7. Redis

- Розгортається декларативно **в кластері** (як залежність чарта kbot або окремим чартом).
- **Обов'язково TLS** (`rediss://`) і пароль. CA — сертифікат стенда.
- Перевірка: `redis-cli --tls --cacert <CA> -h <host> -p 6379 ping`.

## 8. RBAC і перевірка прав

- Role/ClusterRole, прив'язані до груп `oidc:kbot-admins`, `oidc:kbot-devs`,
  `oidc:kbot-viewers`.
- Приклади: viewer — `list/get` (без `pods/log`); dev — усе в своєму namespace +
  `pods/log`; admin — усе в кластері.
- **Прив'язку `system:basic-user` не видаляти** — потрібна для
  `SelfSubjectAccessReview` (перевірка прав у боті).

## 9. GitOps-доставка

Деталі — в `docs/gitops-delivery-design.md`. Вимоги до стенда:

- **ArgoCD** ставиться на стенд (Helm) і синхронізує Helm-чарт kbot із цього репо.
- **ArgoCD Image Updater** відслідковує нові теги образу в `ghcr.io/pervent/kbot`.
- Доступ ArgoCD до приватного GitHub-репо (deploy key / GitHub App у Secret).
- `imagePullSecret` для приватного ghcr-пакета.
- Секрети в Git — **SOPS + age** (не плейнтекст).

## 10. kbot

- Розгортається ArgoCD із чарта `deploy/helm/kbot` (не через `kind load`).
- `replicas: 1`, стратегія `Recreate`, `automountServiceAccountToken: false`.
- CA кластера для k8s-клієнта — з ConfigMap `kube-root-ca.crt`.
- Секрети (`TELE_TOKEN`, `OIDC_CLIENT_SECRET`, `SESSION_ENC_KEY`,
  `REDIS_PASSWORD`) — як файли (`*_FILE`).
- Вихідний доступ із подів: Telegram, `auth.kbot.test`, Redis, apiserver.

## 11. Synced Folder

Спільна тека між VM і хостом містить:

- `kubeconfig` (для `kubectl` з Windows, через `api.kbot.test:6443`);
- кореневий CA стенда (для ПК і телефона);
- `TELE_TOKEN` (або вказується шлях до файлу).

## 12. Порядок розгортання (ідемпотентний)

1. VM + netplan (статична IP).
2. dnsmasq (зона `kbot.test`) та інструкція для conditional forwarder.
3. CA і сертифікати; експорт CA у Synced Folder.
4. OIDC-провайдер + клієнт + тестові користувачі/групи.
5. kind + apiserver OIDC.
6. Redis (TLS).
7. RBAC для груп.
8. ArgoCD + Image Updater + доступ до репо/реєстру.
9. ArgoCD синхронізує kbot.
10. Перевірки (розділ 13).

## 13. Чекліст перевірки

- [ ] `auth.kbot.test` відкривається з ПК і телефона без попереджень (CA довірений).
- [ ] `kubectl --kubeconfig … get nodes` працює з Windows.
- [ ] Device flow завершується: бот показує `user_code`, логін успішний.
- [ ] viewer не бачить кнопок write-дій; dev бачить лише свій namespace;
      admin бачить усе.
- [ ] Live-логи показують останні рядки й зупиняються кнопкою/автостопом.
- [ ] `git push` → CI збирає образ → Image Updater оновлює тег → ArgoCD
      синхронізує новий под.
- [ ] Відкат: `git revert` повертає попередній стан через ArgoCD.
- [ ] Redis недоступний → бот відповідає помилкою (fail closed), не обходить.

## 14. Змінні стенда (дефолти)

| Змінна | Дефолт |
|---|---|
| `VM_IP` | `192.168.128.60` |
| `VM_PREFIX` | `23` |
| `VM_GATEWAY` | `192.168.128.254` |
| `UPSTREAM_DNS` | `192.168.129.32` |
| `DOMAIN` | `kbot.test` |
| `K8S_VERSION` | `1.31` |
| `OIDC_ISSUER` | `https://auth.kbot.test` |
| `OIDC_CLIENT_ID` | `kbot` |
| `IMAGE` | `ghcr.io/pervent/kbot` |

## 15. Відомі застереження

- Vagrant+Hyper-V потребує адмін-права і наявного `sw-vlan`.
- Зміна `VM_IP` вимагає оновлення conditional forwarder на `192.168.129.32`
  (issuer URL при цьому **не змінюється**).
- Без встановленого CA на телефоні частина функцій (WebAuthn) не працюватиме.
