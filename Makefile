# kbot — Unified 3-layer DevOps & Kubernetes monorepo
SHELL := /usr/bin/env bash
.DEFAULT_GOAL := help

# ==============================================================================
# Шляхи та параметри
# ==============================================================================
INFRA_SCRIPTS := ./infra/local/scripts
PLAT_SCRIPTS  := ./platform/scripts
CHARTS_DIR    := ./platform/charts
SMOKE_DIR     := ./platform/smoke-test/whoami
APP_DIR       := ./app
STATE_DIR     := ./state

# Шар 1: Кластер
CLUSTER_NAME   ?= kbot
NODES          ?= 3
NODE_CPUS      ?= 2
NODE_MEMORY_MB ?= 2048
NAMESPACE      ?=
ENGINE         ?=
AUTO_INSTALL   ?= 1
TOOLS          := minikube kind k3d

# Шар 2: Платформа
ENV              ?= local
ENV_FILE         ?= platform/envs/$(ENV).yaml
DOMAIN           ?= $(shell awk '/^[[:space:]]*baseDomain:/ {print $$2; exit}' $(ENV_FILE))
SSO_NAMESPACE    ?= authelia
ARGOCD_NAMESPACE ?= argocd
GIT_REPO_URL     ?= $(shell git remote get-url origin 2>/dev/null | sed -E 's|^git@github\.com:|https://github.com/|')
GIT_BRANCH       ?= $(shell git rev-parse --abbrev-ref HEAD 2>/dev/null || echo main)

# Шар 3: Додаток (kbot)
APP        := kbot
REGISTRY   ?= ghcr.io/pervent
PLATFORMS  ?= linux/amd64,linux/arm64
GO_IMAGE   ?= quay.io/projectquay/golang:1.26
VERSION       ?= $(shell git describe --tags --exact-match 2>/dev/null || echo "$$(git describe --tags --abbrev=0 2>/dev/null || echo v0.0.0)-$$(git rev-parse --short HEAD 2>/dev/null || echo dev)")
CHART_VERSION := $(patsubst v%,%,$(VERSION))
TARGETOS   ?= $(shell uname -s | tr '[:upper:]' '[:lower:]')
TARGETARCH ?= $(shell uname -m | sed -e 's/x86_64/amd64/' -e 's/aarch64/arm64/')
IMAGE      := $(REGISTRY)/$(APP):$(VERSION)

# Автовизначення контейнерного рушія (спільне з infra/local/scripts/common.sh)
IMG_ENGINE ?= $(or $(ENGINE),$(shell bash -c '{ source $(INFRA_SCRIPTS)/common.sh; detect_engine; } >/dev/null 2>&1; printf "%s" "$$ENGINE"'))
BUILD_CMD   = $(if $(filter docker,$(IMG_ENGINE)),docker buildx build,$(IMG_ENGINE) build)
GO_RUN      = $(IMG_ENGINE) run --rm \
	-v "$(CURDIR)/$(APP_DIR):/src" \
	-v kbot-go-cache:/go/pkg/mod \
	-v kbot-go-build:/root/.cache/go-build \
	-w /src $(GO_IMAGE)

AUTHELIA_NAMESPACE := $(SSO_NAMESPACE)
export CLUSTER_NAME NODES NODE_CPUS NODE_MEMORY_MB NAMESPACE ENGINE AUTO_INSTALL DOMAIN AUTHELIA_NAMESPACE ARGOCD_NAMESPACE

.PHONY: help $(TOOLS) ensure-cluster status cluster-clean \
        helm-deps dev dev-gitops lint \
        format test build linux arm macos windows image push helm-package clean

help: ## Показати довідку по всіх шарах
	@awk 'BEGIN {FS = ":.*##"; printf "\nВикористання: make \033[36m<target>\033[0m\n"} \
		/^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) } \
		/^[a-zA-Z0-9_%-]+:.*?## / { printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

##@ Шар 1: Кластер
k3d: ## Підняти кластер k3d (1 server + 2 agents + Gateway API CRDs)
	@$(INFRA_SCRIPTS)/k3d.sh up

kind: ## Підняти кластер kind (1 control-plane + 2 workers)
	@$(INFRA_SCRIPTS)/kind.sh up

minikube: ## Підняти кластер minikube (3 ноди)
	@$(INFRA_SCRIPTS)/minikube.sh up

ensure-cluster: ## Перевірити кластер; якщо недоступний — підняти k3d
	@if ! kubectl cluster-info >/dev/null 2>&1; then \
		echo "Кластер не знайдено — піднімаю k3d..."; \
		$(INFRA_SCRIPTS)/k3d.sh up; \
	else \
		echo "Кластер доступний: $$(kubectl config current-context)"; \
	fi

status-%: ## Стан кластера (status-k3d | status-kind | status-minikube)
	@$(INFRA_SCRIPTS)/$*.sh status

status: ## Стан усіх локальних кластерів
	@for t in $(TOOLS); do echo "===== $$t ====="; $(INFRA_SCRIPTS)/$$t.sh status || true; done

delete-%: ## Видалити кластер (delete-k3d | delete-kind | delete-minikube)
	@$(INFRA_SCRIPTS)/$*.sh down

cluster-clean: ## Видалити всі локальні кластери
	@for t in $(TOOLS); do $(INFRA_SCRIPTS)/$$t.sh down || true; done

##@ Шар 2: Платформа
helm-deps: ## Завантажити залежності платформенних Helm-чартів
	@for c in cert-manager traefik authelia argocd; do \
		helm dependency build $(CHARTS_DIR)/$$c; \
	done

dev: ensure-cluster helm-deps ## Розгорнути платформу (cert-manager, mesh-pki, traefik, authelia, smoke-test)
	helm upgrade --install cert-manager $(CHARTS_DIR)/cert-manager --create-namespace --namespace cert-manager --wait
	helm upgrade --install mesh-pki $(CHARTS_DIR)/mesh-pki --namespace cert-manager --wait -f $(ENV_FILE)
	kubectl wait --for=condition=Ready clusterissuer/mesh --timeout=60s
	helm upgrade --install traefik $(CHARTS_DIR)/traefik --create-namespace --namespace traefik --wait -f $(ENV_FILE)
	kubectl wait --for=condition=Ready certificate/traefik-wildcard-tls -n traefik --timeout=60s
	bash $(PLAT_SCRIPTS)/authelia-secrets.sh
	helm upgrade --install authelia $(CHARTS_DIR)/authelia --create-namespace --namespace $(SSO_NAMESPACE) --wait -f $(ENV_FILE)
	bash $(PLAT_SCRIPTS)/render-k8s-oidc.sh
	helm upgrade --install whoami $(SMOKE_DIR) --create-namespace --namespace whoami -f $(ENV_FILE)

dev-gitops: dev ## Платформа + Argo CD (OIDC) + GitOps kbot
	bash $(PLAT_SCRIPTS)/render-argocd-oidc.sh
	helm upgrade --install argocd $(CHARTS_DIR)/argocd --create-namespace --namespace $(ARGOCD_NAMESPACE) --wait \
		-f $(ENV_FILE) \
		-f $(STATE_DIR)/argocd/oidc-values.yml \
		--set-file 'argo-cd.configs.secret.extra.oidc\.argocd\.clientSecret=$(STATE_DIR)/authelia/argocd_client_secret'
	bash $(PLAT_SCRIPTS)/kbot-secrets.sh
	helm upgrade --install gitops platform/gitops --namespace $(ARGOCD_NAMESPACE) \
		--set repoURL=$(GIT_REPO_URL) --set env=$(ENV) --set targetRevision=$(GIT_BRANCH)

lint: ## Перевірити всі Helm-чарти та bash-скрипти
	helm lint $(SMOKE_DIR) -f $(ENV_FILE)
	helm lint $(CHARTS_DIR)/cert-manager
	helm lint $(CHARTS_DIR)/mesh-pki -f $(ENV_FILE)
	helm lint $(CHARTS_DIR)/traefik -f $(ENV_FILE)
	helm lint $(CHARTS_DIR)/authelia -f $(ENV_FILE) --skip-schema-validation
	helm lint $(CHARTS_DIR)/argocd -f $(ENV_FILE)
	helm lint platform/gitops --set repoURL=https://github.com/PerVenT/kbot.git --set env=dev
	helm lint $(APP_DIR)/helm -f $(ENV_FILE)
	@for f in $(INFRA_SCRIPTS)/*.sh $(PLAT_SCRIPTS)/*.sh; do bash -n $$f && echo "ok  $$f"; done

##@ Шар 3: Додаток (kbot)
format: ## Форматувати Go-код у контейнері
	$(GO_RUN) gofmt -s -w .

test: ## Запустити Go-тести у контейнері
	$(GO_RUN) go test -v ./...

build: ## Зібрати бінарник через Dockerfile (--target binary) у ./state
	@mkdir -p $(STATE_DIR)
	$(BUILD_CMD) --target binary \
		--build-arg TARGETOS=$(TARGETOS) \
		--build-arg TARGETARCH=$(TARGETARCH) \
		--build-arg VERSION=$(VERSION) \
		--build-arg BIN_NAME="$(APP)-$(VERSION)-$(TARGETOS)-$(TARGETARCH)$(BIN_EXT)" \
		--output type=local,dest=$(STATE_DIR) $(APP_DIR)

linux: ## Збірка бінарника під linux/amd64
	@$(MAKE) build TARGETOS=linux TARGETARCH=amd64

arm: ## Збірка бінарника під linux/arm64
	@$(MAKE) build TARGETOS=linux TARGETARCH=arm64

macos: ## Збірка бінарника під darwin/arm64
	@$(MAKE) build TARGETOS=darwin TARGETARCH=arm64

windows: ## Збірка бінарника під windows/amd64
	@$(MAKE) build TARGETOS=windows TARGETARCH=amd64 BIN_EXT=.exe

image: ## Зібрати OCI multi-arch образ (linux/amd64,linux/arm64)
	@if [ "$(IMG_ENGINE)" = "docker" ]; then \
		$(BUILD_CMD) --platform $(PLATFORMS) --build-arg VERSION=$(VERSION) -t $(IMAGE) $(APP_DIR); \
	else \
		$(IMG_ENGINE) manifest rm $(IMAGE) 2>/dev/null || true; \
		$(IMG_ENGINE) manifest create $(IMAGE); \
		$(BUILD_CMD) --platform $(PLATFORMS) --manifest $(IMAGE) --build-arg VERSION=$(VERSION) $(APP_DIR); \
	fi

push: ## Запушити OCI multi-arch образ у REGISTRY
	@if [ "$(IMG_ENGINE)" = "docker" ]; then \
		$(BUILD_CMD) --platform $(PLATFORMS) --build-arg VERSION=$(VERSION) -t $(IMAGE) --push $(APP_DIR); \
	else \
		$(IMG_ENGINE) manifest push $(IMAGE) docker://$(IMAGE); \
	fi

helm-package: ## Запакувати Helm-чарт kbot у ./state (версія з git-тега)
	@mkdir -p $(STATE_DIR)
	helm package $(APP_DIR)/helm --version $(CHART_VERSION) --app-version $(VERSION) -d $(STATE_DIR)

clean: ## Видалити зібрані бінарники, Helm-пакети та образ/manifest
	rm -f $(STATE_DIR)/$(APP)-*
	@if [ "$(IMG_ENGINE)" = "docker" ]; then \
		docker rmi -f $(IMAGE) 2>/dev/null || true; \
	else \
		$(IMG_ENGINE) manifest rm $(IMAGE) 2>/dev/null || true; \
	fi
