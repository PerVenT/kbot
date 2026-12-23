# Unified 3-layer DevOps & Kubernetes monorepo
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

# Середовище і два джерела правди: infra — variables.tf env-кореня, platform — platform/envs/<env>.yaml
ENV        ?= local
INFRA_VARS ?= infra/terraform/envs/$(ENV)/variables.tf
ENV_FILE   ?= platform/envs/$(ENV).yaml
# $(call infra,<група>,<ключ>) → default object-змінної з INFRA_VARS
infra = $(shell yq -p hcl -oy '.variable.$(1).default.$(2)' $(INFRA_VARS))

CLUSTER_NAME   ?= $(call infra,cluster,name)
DOMAIN         ?= $(call infra,dns,base_domain)
OIDC_CLIENT_ID ?= $(call infra,oidc,client_id)
REGISTRY       ?= $(call infra,registry,kbot_image_repository)

.PHONY: help
help: ## Показати довідку по всіх шарах
	@awk 'BEGIN {FS = ":.*##"; printf "\nВикористання: make \033[36m<target>\033[0m\n"} \
		/^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) } \
		/^[a-zA-Z0-9_%-]+:.*?## / { printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

# ==============================================================================
# Шар 1: Кластер (infra/local)
# ==============================================================================
INFRA_SCRIPTS  := ./infra/local/scripts
NODES          ?= 3
NODE_CPUS      ?= 2
NODE_MEMORY_MB ?= 2048
NAMESPACE      ?=
AUTO_INSTALL   ?= 1
TOOLS          := kind k3d

export ENV CLUSTER_NAME NODES NODE_CPUS NODE_MEMORY_MB NAMESPACE ENGINE AUTO_INSTALL

.PHONY: $(TOOLS) oidc-config ensure-cluster status clean-cluster

##@ Шар 1: Кластер
k3d: oidc-config ## Підняти кластер k3d (1 server + 2 agents + Gateway API CRDs + OIDC apiserver)
	@bash $(INFRA_SCRIPTS)/preflight.sh
	@$(INFRA_SCRIPTS)/k3d.sh up

kind: oidc-config ## Підняти кластер kind (1 control-plane + 2 workers + OIDC apiserver)
	@bash $(INFRA_SCRIPTS)/preflight.sh
	@$(INFRA_SCRIPTS)/kind.sh up

oidc-config: pki ## Згенерувати state/$(ENV)/auth-config.yaml (OIDC apiserver) з infra + state/pki/root.pem — до створення кластера
	bash $(PLAT_SCRIPTS)/render-k8s-oidc.sh

ensure-cluster: oidc-config ## Перевірити кластер; якщо недоступний — підняти k3d
	@if ! kubectl config current-context >/dev/null 2>&1 || ! kubectl cluster-info --request-timeout=3s >/dev/null 2>&1; then \
		echo "Кластер не знайдено — піднімаю k3d..."; \
		$(INFRA_SCRIPTS)/k3d.sh up; \
	else \
		echo "Кластер доступний: $$(kubectl config current-context)"; \
	fi

status: ## Стан усіх локальних кластерів
	@for t in $(TOOLS); do echo "===== $$t ====="; $(INFRA_SCRIPTS)/$$t.sh status || true; done

clean-cluster: ## Видалити всі локальні кластери (і локальний intermediate CA)
	@for t in $(TOOLS); do $(INFRA_SCRIPTS)/$$t.sh down || true; done
	bash $(INFRA_SCRIPTS)/pki.sh rotate

# ==============================================================================
# Шар 2: Платформа (platform/)
# ==============================================================================
PLAT_SCRIPTS     := ./platform/scripts
CHARTS_DIR       := ./platform/charts
SMOKE_DIR        := ./platform/smoke-test/whoami
SSO_NAMESPACE    ?= $(shell yq -oy '.global.ssoNamespace' $(ENV_FILE))
GITOPS_NAMESPACE ?= $(shell yq -oy '.global.gitopsNamespace' $(ENV_FILE))
# Значення infra, потрібні чартам (у platform/envs їх немає — рівень infra)
PLATFORM_SET     = --set global.baseDomain=$(DOMAIN)
SSO_SET          = $(PLATFORM_SET) --set 'extraOidcClients[0].client_id=$(OIDC_CLIENT_ID)'
APP_SET          = $(PLATFORM_SET) --set image.repository=$(REGISTRY) --set oidc.clientId=$(OIDC_CLIENT_ID)
GIT_REPO_URL     ?= $(shell git remote get-url origin 2>/dev/null | sed -E 's|^git@github\.com:|https://github.com/|')
GIT_BRANCH       ?= $(shell git rev-parse --abbrev-ref HEAD 2>/dev/null || echo main)

export DOMAIN SSO_NAMESPACE GITOPS_NAMESPACE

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

manual: ensure-cluster helm-deps ## Розгорнути платформу (cert-manager, kube-pki, traefik, authelia, smoke-test)
	helm upgrade --install cert-manager $(CHARTS_DIR)/cert-manager --create-namespace --namespace cert-manager --wait
	bash $(INFRA_SCRIPTS)/pki.sh secret-yaml | kubectl apply -f -
	helm upgrade --install kube-pki $(CHARTS_DIR)/kube-pki --namespace cert-manager --wait -f $(ENV_FILE) $(PLATFORM_SET)
	kubectl wait --for=condition=Ready clusterissuer/kube-ca --timeout=60s
	helm upgrade --install traefik $(CHARTS_DIR)/traefik --create-namespace --namespace traefik --wait -f $(ENV_FILE) $(PLATFORM_SET)
	kubectl wait --for=condition=Ready certificate/platform-gateway-tls -n platform-gateway --timeout=120s
	$(MAKE) --no-print-directory local-secrets
	helm upgrade --install authelia $(CHARTS_DIR)/authelia --create-namespace --namespace $(SSO_NAMESPACE) --wait -f $(ENV_FILE) $(SSO_SET)
	helm upgrade --install whoami $(SMOKE_DIR) --create-namespace --namespace whoami -f $(ENV_FILE) $(PLATFORM_SET) --set route.sso.provider=traefik

manual-argocd: dev ## Платформа + Argo CD (OIDC) + GitOps kbot
	bash $(PLAT_SCRIPTS)/render-argocd-oidc.sh
	helm upgrade --install argocd $(CHARTS_DIR)/argocd --create-namespace --namespace $(GITOPS_NAMESPACE) --wait \
		-f $(ENV_FILE) $(PLATFORM_SET) \
		-f $(STATE_DIR)/argocd/oidc-values.yml \
		--set-file 'argo-cd.configs.secret.extra.oidc\.argocd\.clientSecret=$(STATE_DIR)/authelia/argocd_client_secret'
	bash $(PLAT_SCRIPTS)/secrets.sh local-kbot
	helm upgrade --install gitops platform/gitops/argocd --namespace $(GITOPS_NAMESPACE) \
		--set repoURL=$(GIT_REPO_URL) --set env=$(ENV) --set targetRevision=$(GIT_BRANCH) \
		--set-string 'helmParameters.global\.baseDomain=$(DOMAIN)' \
		--set-string 'helmParameters.image\.repository=$(REGISTRY)' \
		--set-string 'helmParameters.oidc\.clientId=$(OIDC_CLIENT_ID)'

manual-jenkins: ensure-cluster helm-repos ## Розгорнути Jenkins (M6.2) у k3d за Gateway API
	helm dependency update ./pipeline/jenkins-chart
	helm upgrade --install jenkins ./pipeline/jenkins-chart --create-namespace --namespace jenkins --wait -f $(ENV_FILE) $(PLATFORM_SET)
	@printf "Jenkins URL: https://jenkins.%s\nAdmin password: " "$(DOMAIN)"
	@kubectl -n jenkins get secret jenkins -o jsonpath='{.data.jenkins-admin-password}' | base64 -d; echo

lint: lint-app helm-deps ## Перевірити всі Helm-чарти та bash-скрипти
	helm lint $(SMOKE_DIR) -f $(ENV_FILE) $(PLATFORM_SET)
	helm lint $(CHARTS_DIR)/cert-manager
	helm lint $(CHARTS_DIR)/kube-pki -f $(ENV_FILE) $(PLATFORM_SET)
	helm lint $(CHARTS_DIR)/traefik -f $(ENV_FILE) $(PLATFORM_SET)
	helm lint $(CHARTS_DIR)/authelia -f $(ENV_FILE) $(SSO_SET) --skip-schema-validation
	helm lint $(CHARTS_DIR)/argocd -f $(ENV_FILE) $(PLATFORM_SET)
	helm lint platform/gitops/argocd --set repoURL=$(GIT_REPO_URL) --set env=$(ENV)
	@for f in $(INFRA_SCRIPTS)/*.sh $(PLAT_SCRIPTS)/*.sh; do bash -n $$f && echo "ok  $$f"; done

# ==============================================================================
# Local env: TF + Flux (infra/terraform/envs/local + platform/gitops/flux/local)
# Кластер з infra (k3d|kind) з OIDC apiserver; платформа — Flux з GitHub (гілка з variables.tf;
# GIT_BRANCH_TF — тимчасове перевизначення);
# kbot — з локального образу (local-app).
# ==============================================================================
DISTRO         ?= k3d
GIT_URL        ?= $(call infra,gitops,url)
GIT_PATH       ?= $(call infra,gitops,path)
GIT_BRANCH_TF  ?= $(call infra,gitops,branch)
TF_VARS         = -var distro=$(DISTRO) -var 'gitops={url="$(GIT_URL)",branch="$(GIT_BRANCH_TF)",path="$(GIT_PATH)"}'
TF_LOCAL       := infra/terraform/envs/local
TF_APPLY_FLAGS ?=
SSO_PROVIDER   ?= envoy
LOCAL_CONTEXT   = $(DISTRO)-$(CLUSTER_NAME)

export DISTRO SSO_PROVIDER

.PHONY: pki trust local-up local-down local-secrets local-app

##@ Local (TF + Flux)
pki: ## Перевірити/випустити intermediate CA у state/pki
	bash $(INFRA_SCRIPTS)/pki.sh ensure

trust: pki ## Довіра до root.pem у Windows (CurrentUser\Root) і WSL (sudo)
	bash $(INFRA_SCRIPTS)/pki.sh trust

local-up: oidc-config ## Кластер local (DISTRO=k3d|kind) + Cilium + Envoy + Flux, потім секрети
	bash $(INFRA_SCRIPTS)/preflight.sh
	tofu -chdir=$(TF_LOCAL) init -upgrade
	tofu -chdir=$(TF_LOCAL) apply $(TF_VARS) $(TF_APPLY_FLAGS)
	kubectl config use-context $(LOCAL_CONTEXT)
	$(MAKE) --no-print-directory local-secrets

local-down: ## Видалити кластер local і локальний intermediate CA (root лишається)
	tofu -chdir=$(TF_LOCAL) destroy $(TF_VARS) $(TF_APPLY_FLAGS)
	bash $(INFRA_SCRIPTS)/pki.sh rotate

local-secrets: ## Секрети Authelia і kbot з ./state у кластер (local без SOPS)
	bash $(PLAT_SCRIPTS)/secrets.sh local-sync

local-app: ## Зібрати локальний образ kbot, завантажити в кластер local і helm upgrade (без ghcr.io)
	bash $(INFRA_SCRIPTS)/local-app.sh

# ==============================================================================
# Dev env: TF (модулі з git) + Flux; kbot — OCI-чарт з ghcr.io.
# ==============================================================================
TF_DEV := infra/terraform/envs/dev
# Рекурсивний make для dev: прибираємо з оточення змінні, які батьківський make уже обчислив для ENV=local
# і експортував (export DOMAIN CLUSTER_NAME …) — інакше `?=` у дочірньому make їх не перевизначить.
DEV_MAKE = env -u DOMAIN -u CLUSTER_NAME -u SSO_NAMESPACE -u GITOPS_NAMESPACE $(MAKE) --no-print-directory ENV=dev

.PHONY: dev-up dev-down dev-secrets sops-age sops-encrypt

##@ Dev (TF + Flux, pull-модель)
dev-up: ## Кластер dev (k3d) + Cilium + Envoy + Flux, потім секрети
	$(DEV_MAKE) oidc-config
	bash $(INFRA_SCRIPTS)/preflight.sh
	tofu -chdir=$(TF_DEV) init -upgrade
	GITHUB_TOKEN=$$(gh auth token) tofu -chdir=$(TF_DEV) apply $(TF_APPLY_FLAGS)
	kubectl config use-context k3d-$$(yq -p hcl -oy '.variable.cluster.default.name' $(TF_DEV)/variables.tf)
	$(DEV_MAKE) dev-secrets

dev-down: ## Видалити кластер dev (GitHub deploy key + k3d + локальний state)
	@if tofu -chdir=$(TF_DEV) state list 2>/dev/null | grep -q 'github_repository_deploy_key.this'; then \
		GITHUB_TOKEN=$$(gh auth token) tofu -chdir=$(TF_DEV) destroy -target='module.platform.module.git[0].github_repository_deploy_key.this' -auto-approve $(TF_APPLY_FLAGS); \
	fi
	k3d cluster delete $$(yq -p hcl -oy '.variable.cluster.default.name' $(TF_DEV)/variables.tf)
	rm -f $(TF_DEV)/terraform.tfstate $(TF_DEV)/terraform.tfstate.backup

dev-secrets: ## Bootstrap SOPS age-ключа (решту секретів dev розшифровує Flux із Git)
	bash $(PLAT_SCRIPTS)/secrets.sh sops-age

sops: ## Оновити приватний age-ключ у flux-system/sops-age (FORCE=1 для перезапису)
	FORCE=1 bash $(PLAT_SCRIPTS)/secrets.sh sops-age

sops-gcp-kms: ## Покласти GSA JSON (cryptoKeyDecrypter) у flux-system/sops-gcp-kms через pipe
	bash $(PLAT_SCRIPTS)/secrets.sh sops-gcp-kms

encrypt: ## Зашифрувати будь-який Secret через SOPS (напр. make encrypt SRC=kbot/kbot [ENV=dev|stage])
	bash $(PLAT_SCRIPTS)/secrets.sh encrypt "$(ENV)" "$(SRC)" "$(OUT)"

# ==============================================================================
# Stage env: Hetzner Cloud (k3s) + Cilium + Envoy + Flux + SOPS (GCP KMS)
# ==============================================================================
TF_STAGE := infra/terraform/envs/stage

.PHONY: stage-up stage-down stage-secrets stage-kubeconfig

##@ Stage (Hetzner + TF + Flux + GCP KMS)
stage-up: ## Кластер stage на Hetzner + Cilium + Envoy + Flux (потребує HCLOUD_TOKEN і ssh-agent)
	tofu -chdir=$(TF_STAGE) init -upgrade
	GITHUB_TOKEN=$$(gh auth token) tofu -chdir=$(TF_STAGE) apply -var-file=vars.tfvars $(TF_APPLY_FLAGS)
	@echo "stage-up: кластер готовий. Поклади GSA JSON (cryptoKeyDecrypter) у кластер через: gcloud ... | make stage-secrets"

stage-down: ## Видалити кластер stage на Hetzner (VM + мережа + deploy key)
	GITHUB_TOKEN=$$(gh auth token) tofu -chdir=$(TF_STAGE) destroy -var-file=vars.tfvars $(TF_APPLY_FLAGS)

stage-secrets: ## Покласти GSA JSON (cryptoKeyDecrypter) у flux-system/sops-gcp-kms через pipe
	bash $(PLAT_SCRIPTS)/secrets.sh sops-gcp-kms

stage-kubeconfig: ## Вивести kubeconfig stage із OpenTofu output у state/stage/kubeconfig
	@mkdir -p $(STATE_DIR)/stage
	@tofu -chdir=$(TF_STAGE) output -raw kubeconfig > $(STATE_DIR)/stage/kubeconfig
	@chmod 600 $(STATE_DIR)/stage/kubeconfig
	@echo "export KUBECONFIG=$(abspath $(STATE_DIR)/stage/kubeconfig)"

print-%: ## Вивести значення змінної Makefile (напр. make print-ENV)
	@printf '%s\n' "$($*)"

# ==============================================================================
# Шар 3: Додаток та CI/CD-контракт (app/)
# ==============================================================================
APP_DIR         := ./app
APP             := kbot
APP_VALUES      ?= $(APP_DIR)/helm/values.yaml
PLATFORMS       ?= linux/amd64,linux/arm64
BUILD_PLATFORMS ?= linux/amd64,linux/arm64,darwin/arm64,windows/amd64
VERSION         ?= $(shell bash $(APP_DIR)/hack/version.sh 2>/dev/null || echo v0.0.0-dev)
CHART_VERSION   := $(patsubst v%,%,$(VERSION))
IMAGE           := $(REGISTRY)/$(APP):$(VERSION)

# Автовизначення контейнерного рушія (спільне з infra/local/scripts/common.sh; при винесенні app/ — фолбек на docker)
IMG_ENGINE  ?= $(or $(ENGINE),$(shell bash -c 'if [ -f $(INFRA_SCRIPTS)/common.sh ]; then { source $(INFRA_SCRIPTS)/common.sh; detect_engine; } >/dev/null 2>&1; printf "%s" "$$ENGINE"; else printf "docker"; fi'))
BUILD_CMD    = $(if $(filter docker,$(IMG_ENGINE)),docker buildx build,$(IMG_ENGINE) build)
BUILD_FLAGS ?=

.PHONY: lint-app format test build image push helm-package helm-bump print-version clean

##@ Шар 3: Додаток
lint-app: ## Перевірити Helm-чарт додатку 
	helm lint $(APP_DIR)/helm $(if $(wildcard $(ENV_FILE)),-f $(ENV_FILE)) $(APP_SET)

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

version: ## Вивести поточну VERSION
	@printf '%s\n' "$(VERSION)"

clean: ## Видалити зібрані артефакти (./state/dist) та локальний образ/manifest
	rm -rf $(DIST_DIR)
	@if [ "$(IMG_ENGINE)" = "docker" ]; then \
		docker rmi -f $(IMAGE) 2>/dev/null || true; \
	else \
		$(IMG_ENGINE) manifest rm $(IMAGE) 2>/dev/null || true; \
	fi
