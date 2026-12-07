# kbot — Unified DevOps & Kubernetes Learning Platform

Єдиний 3-шаровий монорепозиторій курсу **Prometheus `GlobalLogic DEVOPS101`**: від Go Telegram-бота (`apps/kbot`) через контейнеризацію, локальний Kubernetes (`infra/local`), платформу з Gateway API + SSO (`platform/charts`), Helm/Canary/GitHub Release, CI/CD, Terraform + Flux + SOPS до повної Observability (`OTEL + Prometheus + Loki + Grafana`).

## Структура

```text
kbot/
├── app/                 # Шар 3: Додаток (Go, Dockerfile, Helm chart)
├── platform/            # Шар 2: Платформа (Gateway API, SSO, GitOps, Observability)
├── infra/               # Шар 1: Кластер та інфраструктура (local k3d/kind + Terraform GKE)
├── state/               # Локальні артефакти збірки (бінарники, .tgz, секрети — в .gitignore)
├── scripts/             # Утиліти та git hooks (kubeplugin, gitleaks)
├── pipeline/            # Jenkins / GitLab CI конвеєри
├── docs/                # Concept, MVP, ADR
```
## CI/CD Workflow

```mermaid
flowchart LR
    DEV["git push → develop"] --> TEST["GH Actions: go test + helm lint"]
    TEST --> BUILD["Build multi-arch image (amd64/arm64)"]
    BUILD --> GHCR["Push → ghcr.io/pervent/kbot:<tag>"]
    GHCR --> BUMP["Commit new image.tag → app/helm/values.yaml"]
    BUMP --> ARGO["Argo CD auto-sync → Kubernetes"]
```
