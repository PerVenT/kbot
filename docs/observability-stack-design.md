---
title: kbot — Grafana-стек спостережуваності (етап A)
date: 2026-10-13
tags:
  - kbot
  - design-doc
  - observability
  - opentelemetry
  - grafana
description: OTel Collector, Tempo, Loki, Prometheus, Pyroscope і Grafana в dev-кластері через ArgoCD, вхід у Grafana через authelia OIDC.
version: 0.1.0
---

# kbot — Grafana-стек спостережуваності (етап A)

> Design Doc за вимогами конвенцій: проблема, рішення, відкинуті альтернативи,
> безпека. Це **етап A**: сам стек. Етап B (інструментація бота) отримає окремий
> spec і план після завершення цього етапу.

## 1. Проблема

Бот і платформа працюють у dev-кластері, але немає способу в реальному часі
побачити, що саме відбувається: де бот витрачає час (трейси), що споживає
CPU/пам'ять (профілі), які метрики й логи видає кластер. Потрібне єдине місце
з усіма чотирма сигналами, доступне за тим самим входом, що й решта dev-середовища.

## 2. Ціль і критерії успіху

Етап A готовий, коли виконуються всі пункти (перевіряє `scripts/check-observability.sh`
і ручні кроки нижче):

1. `make dev` піднімає стек; усі Applications Synced/Healthy, усі PVC Bound.
2. Grafana відкривається на `https://grafana.kbot.app.home.lab`, вхід лише через
   authelia. Група `kbot-admins` отримує роль Admin, `kbot-devs` Editor,
   `kbot-viewers` Viewer. Вхід за локальним паролем вимкнено.
3. Тестові дані доходять наскрізь без участі бота: `telemetrygen` шле трейси,
   метрики й логи в gateway, і їх видно в Tempo, Prometheus, Loki; тестовий
   профіль, відправлений у Pyroscope, видно в Grafana.
4. Логи всіх подів кластера (Traefik, ArgoCD, Redis, kbot) видно в Loki з
   мітками `namespace`, `pod`, `container`.
5. Атрибути з чутливими іменами (`authorization`, `token`, `code`, `secret`,
   `password`, `cookie`) вирізаються в gateway до експорту; перевіряється
   автоматичним тестом на тестовому спані.
6. Дані переживають рестарт подів (PVC): рестарт Tempo не втрачає раніше
   записані трейси.
7. Ретенція 7 діб у всіх сховищах (Tempo, Loki, Prometheus, Pyroscope); скрипт
   перевірки читає значення з конфігів.

## 3. Межі етапу A

**Входить:** шість сховищ/збирачів і Grafana як ArgoCD Applications, provisioning
datasources, OIDC-вхід у Grafana, ротація текстових логів на вузлі, скрипт
перевірки, документація (README).

**Не входить:** інструментація бота (етап B), дашборди й алерти під бота (етап B),
продакшен-режим (розподілені розгортання, S3, HA, multi-tenancy), зовнішній
доступ, довготривале зберігання понад 7 діб.

## 4. Ключові рішення

| Питання | Рішення |
|---|---|
| Склад | Окремі офіційні helm-чарти, кожен як окремий ArgoCD Application; стиль той самий, що в Traefik і cert-manager |
| Режим | Single-binary / monolithic, мінімальні ресурси, одна репліка |
| Сигнали | Трейси, метрики, логи, профілі (усі чотири) |
| Колектор | Upstream OpenTelemetry Collector contrib: gateway (Deployment) для OTLP і DaemonSet для логів подів |
| Зберігання | PVC на kind (local-path), переживає рестарт подів, не переживає `make dev-reset` |
| Ретенція | 7 діб для всіх сховищ |
| Вхід | Grafana через authelia OIDC, мапінг груп на ролі, локальний вхід вимкнено |
| Секрети | OIDC-секрет Grafana через sops, як решта секретів |
| Версії | Усі чарти й образи закріплені на точних версіях, без `latest` |

## 5. Архітектура

```
 kbot (етап B) ──OTLP gRPC──▶ otel-gateway ──traces──▶ Tempo
      │                            ├──metrics (remote write)──▶ Prometheus
      │                            └──logs (OTLP/HTTP)──▶ Loki
      └──push профілів──▶ Pyroscope

 otel-logs (DaemonSet, filelog /var/log/pods) ──logs──▶ Loki

 Grafana ──datasources (provisioning)──▶ Tempo, Loki, Prometheus, Pyroscope
 Користувач ──HTTPS──▶ Traefik (grafana.kbot.app.home.lab) ──▶ Grafana ──OIDC──▶ authelia
```

- Namespace `observability`. Application-и: `otel-gateway`, `otel-logs`, `tempo`,
  `loki`, `prometheus`, `pyroscope`, `grafana`. Маніфести й values у
  `deploy/platform/<назва>/`, Application-обгортки в
  `deploy/envs/dev/templates/` (як `redis.yaml`), порядок через `sync-wave`.
- **Збір логів.** Додатки пишуть у stdout; kubelet зберігає stdout у текстових
  файлах `/var/log/pods/<ns>_<pod>_<uid>/<container>/N.log` на вузлі. DaemonSet
  `otel-logs` монтує цей каталог (hostPath, лише читання) і читає файли
  `filelog`-ресивером, додає мітки з імені каталогу й шле в Loki. Логи через
  Kubernetes API не збираємо: це навантажує apiserver.
- **Ротація текстових логів на вузлі.** Налаштовує `scripts/dev-up.sh` через
  kubeadm patch у kind-конфігу: `containerLogMaxSize: 50Mi`,
  `containerLogMaxFiles: 2`. Часової ротації kubelet не має; історію за часом
  тримає Loki (7 діб).
- **Слабка залежність.** Експорт телеметрії ніколи не блокує бота: якщо gateway
  недоступний, дані відкидаються, бот працює далі (вимога до етапу B).
- **Зв'язки в Grafana.** Трейс → логи (за `trace_id`), трейс → профіль
  (span profiles), метрики → трейси (exemplars). Datasources створюються
  provisioning-файлами, а не вручну.

## 6. Ретенція та сховища

| Компонент | Ретенція | Параметр | PVC (початково) |
|---|---|---|---|
| Tempo | 7 діб | `compactor.compaction.block_retention: 168h` | 5 Gi |
| Loki | 7 діб | `limits_config.retention_period: 168h`, compactor `retention_enabled: true` | 10 Gi |
| Prometheus | 7 діб | `--storage.tsdb.retention.time=7d` | 5 Gi |
| Pyroscope | 7 діб | `retention` у конфігу компактора, 168h | 5 Gi |
| Grafana | н/д | SQLite у `/var/lib/grafana` | 1 Gi |

Розміри PVC початкові: їх уточнюємо на першому запуску за реальним споживанням.
Ресурси (`requests`/`limits`) задаються для кожного компонента й не прибираються.
Якщо вузол kind не вміщує стек, або якийсь компонент впирається в ліміт,
рішення щодо цього компонента приймається окремо з варіантами (не знімати ліміти
й не зменшувати ретенцію мовчки).

## 7. Вхід у Grafana (authelia OIDC)

- У `deploy/platform/oidc/authelia/configuration.yml` додається клієнт `grafana`:
  confidential, `authorization_policy: one_factor`, `redirect_uris:
  https://grafana.kbot.app.home.lab/login/generic_oauth`, scopes `openid profile
  groups email`, `claims_policy` із `preferred_username` і `groups` в ID-токені.
- Секрет клієнта: у `deploy/secrets/` (sops), хеш для authelia поряд із наявним
  `client_secret_hash`; Grafana читає його з Secret через `envFromSecret`.
- Grafana: `auth.generic_oauth` із `role_attribute_path`, що мапить групи:
  `kbot-admins` → `Admin`, `kbot-devs` → `Editor`, інакше `Viewer`;
  `role_attribute_strict: true` (користувач без групи не входить);
  `disable_login_form: true`.
- Grafana в кластері звертається до authelia за тим самим іменем, що й apiserver і
  бот (`auth.kbot.app.home.lab` через CoreDNS rewrite на Traefik) і довіряє CA
  через змонтований сертифікат (як `trust` у чарті kbot).
- Ingress: Traefik `IngressRoute` для `grafana.kbot.app.home.lab`, TLS із
  wildcard-сертифіката (cert-manager).

## 8. Безпека

- **Спостережуваність не розширює привілеїв.** Гості Grafana мають лише ролі за
  групами authelia; анонімний доступ вимкнено.
- **Редакція чутливих атрибутів** у gateway (`attributes`/`transform` processor)
  як другий рубіж: якщо бот (етап B) або застосунок випадково додасть токен чи
  код у спан або лог, він не потрапить у Tempo/Loki.
- **hostPath лише на читання** і лише для `/var/log/pods`; DaemonSet не
  привілейований, `readOnlyRootFilesystem`, `runAsNonRoot` де це можливо
  (доступ до файлів на вузлі може вимагати root; це фіксується в spec-коментарі
  Application і обмежується мінімальними capabilities).
- **Логи Kubernetes можуть містити чутливі дані** (чужі застосунки). Доступ до
  Loki обмежений Grafana-ролями; Viewer бачить усе, що бачить Explore. Це
  прийнятий ризик dev-стенду; для спільних середовищ потрібні окремі datasource
  permissions (поза етапом A).
- **Мережа:** сховища доступні лише всередині кластера (ClusterIP), назовні
  виставлена тільки Grafana.
- **Секрет OIDC** зберігається лише зашифрованим (sops) у репозиторії.

## 9. Відкинуті альтернативи

| Альтернатива | Чому ні |
|---|---|
| Grafana Alloy замість OTel Collector | Власний синтаксис, менше відповідає запиту «OTel Collector», менша навчальна цінність стандарту |
| Один образ `grafana/otel-lgtm` | Немає окремих сховищ і ретенцій, обмеження на OIDC і PVC |
| `grafana/k8s-monitoring` мета-чарт | Важкий, складно налаштувати й зменшити |
| Збір логів через Kubernetes API | Навантаження на apiserver, гірше для «всіх подів» |
| Зберігання тільки в `emptyDir` | Користувач обрав PVC: дані мають переживати рестарт подів |
| Часова ротація логів вузла через додатковий CronJob | Зайвий компонент із правами запису на вузлі; 7 діб історії дає Loki |

## 10. Тестування

- `scripts/check-observability.sh`: перевіряє Applications, PVC, ретенцію в
  конфігах, відповіді health-ендпоінтів, наявність datasources.
- Наскрізний тест із `telemetrygen` (трейси, метрики, логи) і запит до Tempo,
  Prometheus, Loki; для профілю — тестовий пуш у Pyroscope.
- Автоматичний тест редакції: спан із `authorization` проходить gateway без нього.
- Ручна перевірка входу для трьох груп (admin / dev / viewer).
- Перевірка стійкості до рестарту: перезапуск Tempo, повторний запит старого трейсу.

## 11. Ризики

| Ризик | Пом'якшення |
|---|---|
| Сім компонентів не вміщуються у вузол kind | Ресурси задані явно; про кожен проблемний компонент питаємо окремо з варіантами |
| Права на читання `/var/log/pods` у вузлі kind | Перевірка на першому кроці плану |
| Дискове навантаження (логи всього кластера, 7 діб) | Ротація 50Mi×2, ретенція в Loki 7 діб, розміри PVC уточнюємо за даними |
| Розбіжності версій чартів | Закріплені версії, перевірка Synced/Healthy |
| Authelia недоступна під час запуску Grafana | Grafana чекає через readiness; бот і платформа від неї не залежать |

## 12. Відкладено

- Етап B: інструментація бота (OTLP-трейси й метрики, структуровані логи з
  `trace_id`, push профілів, дашборди й алерти).
- Алерти, Alertmanager, notification-канали.
- Persistence для Redis у dev (той самий механізм PVC; окреме рішення).

## 13. Прийняті ризики

- Дані на local-path PVC не переживають `make dev-reset` (кластер видаляється).
- Viewer у Grafana бачить логи всього кластера.
