# kbot — Unified 3-layer DevOps & Kubernetes monorepo
# Структура організована самодостатніми блоками (Шар 1 / Шар 2 / Шар 3),
# щоб кожен шар можна було легко винести в окремий репозиторій.
SHELL := /usr/bin/env bash
.DEFAULT_GOAL := help

# ==============================================================================
# Спільні налаштування
# ==============================================================================
STATE_DIR := ./state
DIST_DIR  := $(STATE_DIR)/dist
ENGINE    ?=

.PHONY: help
help: ## Показати довідку по всіх шарах
	@awk 'BEGIN {FS = ":.*##"; printf "\nВикористання: make \033[36m<target>\033[0m\n"} \
		/^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) } \
		/^[a-zA-Z0-9_%-]+:.*?## / { printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

# ==============================================================================
# Шар 1: Кластер (самодостатній — infra/local)
# ==============================================================================
INFRA_SCRIPTS  := ./infra/local/scripts
CLUSTER_NAME   ?= kbot
NODES          ?= 3
NODE_CPUS      ?= 2
NODE_MEMORY_MB ?= 2048
NAMESPACE      ?=
AUTO_INSTALL   ?= 1
TOOLS          := minikube kind k3d

export CLUSTER_NAME NODES NODE_CPUS NODE_MEMORY_MB NAMESPACE ENGINE AUTO_INSTALL

.PHONY: $(TOOLS) ensure-cluster status cluster-clean

##@ Шар 1: Кластер
k3d: ## Підняти кластер k3d (1 server + 2 agents + Gateway API CRDs)
	@$(INFRA_SCRIPTS)/k3d.sh up

kind: ## Підняти кластер kind (1 control-plane + 2 workers)
	@$(INFRA_SCRIPTS)/kind.sh up

minikube: ## Підняти кластер minikube (3 ноди)
	@$(INFRA_SCRIPTS)/minikube.sh up

ensure-cluster: ## Перевірити кластер; якщо недоступний — підняти k3d
	@if ! kubectl config current-context >/dev/null 2>&1 || ! kubectl cluster-info --request-timeout=3s >/dev/null 2>&1; then \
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

# ==============================================================================
# Шар 2: Платформа (самодостатній — platform/)
# ==============================================================================
PLAT_SCRIPTS     := ./platform/scripts
CHARTS_DIR       := ./platform/charts
SMOKE_DIR        := ./platform/smoke-test/whoami
ENV              ?= local
ENV_FILE         ?= platform/envs/$(ENV).yaml
DOMAIN           ?= $(shell awk '/^[[:space:]]*baseDomain:/ {print $$2; exit}' $(ENV_FILE))
SSO_NAMESPACE    ?= authelia
ARGOCD_NAMESPACE ?= argocd
GIT_REPO_URL     ?= $(shell git remote get-url origin 2>/dev/null | sed -E 's|^git@github\.com:|https://github.com/|')
GIT_BRANCH       ?= $(shell git rev-parse --abbrev-ref HEAD 2>/dev/null || echo main)

export DOMAIN SSO_NAMESPACE ARGOCD_NAMESPACE

.PHONY: helm-repos helm-deps dev dev-gitops dev-jenkins lint

##@ Шар 2: Платформа
helm-repos: ## Додати та оновити Helm-репозиторії платформи
	helm repo add --force-update jetstack https://charts.jetstack.io
	helm repo add --force-update traefik https://traefik.github.io/charts
	helm repo add --force-update authelia https://charts.authelia.com
	helm repo add --force-update argo https://argoproj.github.io/argo-helm
	helm repo add --force-update jenkins https://charts.jenkins.io
	helm repo update

helm-deps: helm-repos ## Завантажити залежності платформенних Helm-чартів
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

dev-jenkins: ensure-cluster helm-repos ## Розгорнути Jenkins (M6.2) у k3d за Gateway API
	helm dependency update $(CHARTS_DIR)/jenkins
	helm upgrade --install jenkins $(CHARTS_DIR)/jenkins --create-namespace --namespace jenkins --wait -f $(ENV_FILE)
	@printf "Jenkins URL: https://jenkins.%s\nAdmin password: " "$(DOMAIN)"
	@kubectl -n jenkins get secret jenkins -o jsonpath='{.data.jenkins-admin-password}' | base64 -d; echo

lint: lint-app helm-deps ## Перевірити всі Helm-чарти та bash-скрипти
	helm lint $(SMOKE_DIR) -f $(ENV_FILE)
	helm lint $(CHARTS_DIR)/cert-manager
	helm lint $(CHARTS_DIR)/mesh-pki -f $(ENV_FILE)
	helm lint $(CHARTS_DIR)/traefik -f $(ENV_FILE)
	helm lint $(CHARTS_DIR)/authelia -f $(ENV_FILE) --skip-schema-validation
	helm lint $(CHARTS_DIR)/argocd -f $(ENV_FILE)
	helm lint platform/gitops --set repoURL=$(GIT_REPO_URL) --set env=$(ENV)
	@for f in $(INFRA_SCRIPTS)/*.sh $(PLAT_SCRIPTS)/*.sh; do bash -n $$f && echo "ok  $$f"; done

# ==============================================================================
# Шар 3: Додаток та CI/CD-контракт (самодостатній — app/)
# ==============================================================================
APP_DIR         := ./app
APP             := kbot
APP_VALUES      ?= $(APP_DIR)/helm/values.yaml
REGISTRY        ?= ghcr.io/pervent
PLATFORMS       ?= linux/amd64,linux/arm64
BUILD_PLATFORMS ?= linux/amd64,linux/arm64,darwin/arm64,windows/amd64
VERSION         ?= $(shell git describe --tags --exact-match 2>/dev/null || echo "$$(git describe --tags --abbrev=0 2>/dev/null || echo v0.0.0)-$$(git rev-parse --short HEAD 2>/dev/null || echo dev)")
CHART_VERSION   := $(patsubst v%,%,$(VERSION))
IMAGE           := $(REGISTRY)/$(APP):$(VERSION)

# Автовизначення контейнерного рушія (спільне з infra/local/scripts/common.sh; при винесенні app/ — фолбек на docker)
IMG_ENGINE  ?= $(or $(ENGINE),$(shell bash -c 'if [ -f $(INFRA_SCRIPTS)/common.sh ]; then { source $(INFRA_SCRIPTS)/common.sh; detect_engine; } >/dev/null 2>&1; printf "%s" "$$ENGINE"; else printf "docker"; fi'))
BUILD_CMD    = $(if $(filter docker,$(IMG_ENGINE)),docker buildx build,$(IMG_ENGINE) build)
BUILD_FLAGS ?=

.PHONY: lint-app format test build image push helm-package helm-bump print-version clean

##@ Шар 3: Додаток
lint-app: ## Перевірити Helm-чарт додатку 
	helm lint $(APP_DIR)/helm $(if $(wildcard $(ENV_FILE)),-f $(ENV_FILE))

format: ## Форматувати Go-код локальним gofmt
	gofmt -s -w $(APP_DIR)

test: ## Запустити Go-тести у build-stage (однаково локально і в CI)
	$(BUILD_CMD) --target test --progress=plain $(BUILD_FLAGS) $(APP_DIR)

build: ## Зібрати multi-arch бінарники через Dockerfile (--target binary) у ./state/dist
	@mkdir -p $(DIST_DIR)
	@if [ "$(IMG_ENGINE)" = "docker" ]; then \
		$(BUILD_CMD) --target binary --platform $(BUILD_PLATFORMS) \
			--build-arg VERSION=$(VERSION) $(BUILD_FLAGS) \
			--output type=local,dest=$(DIST_DIR) $(APP_DIR); \
	else \
		IFS=',' read -ra plats <<< "$(BUILD_PLATFORMS)"; \
		for p in "$${plats[@]}"; do \
			$(BUILD_CMD) --target binary --platform "$$p" \
				--build-arg VERSION=$(VERSION) $(BUILD_FLAGS) \
				--output type=local,dest=$(DIST_DIR) $(APP_DIR); \
		done; \
	fi

image: ## Зібрати OCI multi-arch образ (linux/amd64,linux/arm64)
	@if [ "$(IMG_ENGINE)" = "docker" ]; then \
		$(BUILD_CMD) --platform $(PLATFORMS) --build-arg VERSION=$(VERSION) $(BUILD_FLAGS) -t $(IMAGE) $(APP_DIR); \
	else \
		$(IMG_ENGINE) manifest rm $(IMAGE) 2>/dev/null || true; \
		$(IMG_ENGINE) manifest create $(IMAGE); \
		$(BUILD_CMD) --platform $(PLATFORMS) --manifest $(IMAGE) --build-arg VERSION=$(VERSION) $(BUILD_FLAGS) $(APP_DIR); \
	fi

push: ## Зібрати та запушити OCI multi-arch образ у REGISTRY
	@if [ "$(IMG_ENGINE)" = "docker" ]; then \
		$(BUILD_CMD) --platform $(PLATFORMS) --build-arg VERSION=$(VERSION) $(BUILD_FLAGS) -t $(IMAGE) --push $(APP_DIR); \
	else \
		$(MAKE) image; \
		$(IMG_ENGINE) manifest push $(IMAGE) docker://$(IMAGE); \
	fi

helm-package: ## Запакувати Helm-чарт додатка у ./state/dist (версія з git-тега)
	@mkdir -p $(DIST_DIR)
	helm package $(APP_DIR)/helm --version $(CHART_VERSION) --app-version $(VERSION) -d $(DIST_DIR)

helm-bump: ## Оновити image.tag у APP_VALUES до поточної VERSION
	yq -i '.image.tag = "$(VERSION)"' $(APP_VALUES)

print-version: ## Вивести поточну VERSION
	@printf '%s\n' "$(VERSION)"

clean: ## Видалити зібрані артефакти (./state/dist) та локальний образ/manifest
	rm -rf $(DIST_DIR)
	@if [ "$(IMG_ENGINE)" = "docker" ]; then \
		docker rmi -f $(IMAGE) 2>/dev/null || true; \
	else \
		$(IMG_ENGINE) manifest rm $(IMAGE) 2>/dev/null || true; \
	fi
