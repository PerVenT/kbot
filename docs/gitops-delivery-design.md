---
title: kbot — GitOps і доставка (дизайн-документ)
date: 2026-10-11
tags:
  - kbot
  - gitops
  - argocd
  - helm
  - ci-cd
  - supply-chain
description: Декларативна доставка kbot у кластер. Монорепо, Helm, ArgoCD + Image Updater, CI з SBOM і підписом.
version: 0.1.0
---

# kbot — GitOps і доставка

> Design Doc за конвенціями (розділ 1.3) і в термінах GitOps (розділ 3):
> декларативність, pull-based, корекція дрейфу, аудит через Git.

## 1. Проблема

Доставку kbot треба зробити декларативною і відтворюваною: `git push` має
приводити до оновлення в кластері без ручних `kubectl`/`kind load`. Стан системи —
єдине джерело правди в Git.

## 2. Потік

```mermaid
flowchart LR
  DEV[git push] --> CI[GitHub Actions: vet, test, build]
  CI -->|push образу| GHCR[(ghcr.io/pervent/kbot)]
  IU[ArgoCD Image Updater] -->|читає нові теги| GHCR
  IU -->|оновлює тег у Application| ARGO[ArgoCD]
  ARGO -->|sync Helm-чарта| K8S[(Кластер)]
```

Дев-флоу: **застосунок → `git push` → CI → ArgoCD → деплой у кластер**.

## 3. Розташування в репо (монорепо)

| Шлях | Призначення |
|---|---|
| `deploy/helm/kbot/` | Helm-чарт застосунку |
| `deploy/apps/` | ArgoCD `Application`/`ApplicationSet` (за потреби) |
| `deploy/secrets/` | SOPS-зашифровані секрети |
| `.github/workflows/` | CI |

## 4. CI (GitHub Actions)

- Тригери: push у `main` і теги.
- Кроки: `go vet ./...`, `go test ./...`, збірка образу, push у
  `ghcr.io/pervent/kbot`.
- **Теги образу:** завжди `sha-<short>`; на git-тег — додатково SemVer.
- **Конвенції про ланцюжок постачання (розділ 6.4):** SBOM (syft) + підпис образу
  (cosign). Закладаємо; за потреби можна відкласти, але це відхилення задокументувати.
- Приватний ghcr-пакет вимагає `imagePullSecret` у кластері.

## 5. Helm-чарт

`deploy/helm/kbot` зі значеннями:

- `image.repository`, `image.tag` (керує Image Updater);
- `env` (без секретів) і посилання на секрети;
- `replicaCount: 1`; `strategy: Recreate`;
- `automountServiceAccountToken: false`;
- `serviceAccount` без RBAC;
- ресурси (requests/limits);
- за потреби — залежність Redis (або зовнішній Redis).

## 6. ArgoCD і Image Updater

- ArgoCD ставиться на стенд (Helm) і синхронізує чарт із цього репо.
- **Image Updater** відслідковує теги `sha-*` у `ghcr.io/pervent/kbot` і оновлює
  `image.tag` в `Application`.
- **Доступ до репо:** приватний GitHub → deploy key / GitHub App у Secret.
- **Self-heal:** увімкнений (корекція дрейфу за конвенціями 3.1).

## 7. Секрети

- Плейнтекст у Git заборонено (конвенції 6.3). Обрано **SOPS + age**;
  ArgoCD розшифровує через plugin. Альтернатива — Sealed Secrets.
- Значення секретів монтуються як **файли** (`*_FILE` у застосунку).

## 8. Середовища

- Зараз — `stand`. Далі — через overlays/values або `ApplicationSet`.
- Один чарт, різні values на середовище.

## 9. Відкинуті альтернативи

| Альтернатива | Чому відкинуто |
|---|---|
| `kind load` вручну | не декларативно, ламає GitOps |
| Окремий GitOps-репо | надлишково для одного проєкту |
| Kustomize замість Helm | Helm дає параметризацію та Image Updater з коробки |
| Тег `latest` | недетермінований деплой |
| Плейн-секрети в Git | заборонено конвенціями |

## 10. Прийняті ризики

- **Монорепо:** зміни застосунку й маніфестів в одному репо; при великому рості
  можна винести `deploy/` в окреме репо.
- **Image Updater пише тег сам:** зміни не проходять через PR (для середовища
  `stand` прийнятно; для прод — за потреби замінити на commit-back із review).

## 11. Чекліст

- [ ] `git push` → CI зелений, образ у ghcr.
- [ ] Image Updater оновив тег; ArgoCD синхронізував новий под.
- [ ] `git revert` → ArgoCD повернув попередній стан.
- [ ] Секрети в Git лише зашифровані (SOPS).
- [ ] Образ підписаний, SBOM згенеровано.
