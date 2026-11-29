# kbot — Unified 3-layer DevOps & Kubernetes monorepo
#   Cluster layer : make k3d | make kind | make minikube | make status
#   Platform layer: make dev | make dev-gitops | make lint
#   App layer     : make test | make linux | make arm | make macos | make windows | make image | make push | make clean

SHELL          := /usr/bin/env bash
INFRA_SCRIPTS  := ./infra/local/scripts
PLAT_SCRIPTS   := ./platform/scripts
CHARTS_DIR     := ./platform/charts
SMOKE_DIR      := ./platform/smoke-test/whoami
APP_DIR        := ./apps/kbot

# --- Cluster & Platform ---
CLUSTER_NAME       ?= kbot
NODES              ?= 3
NODE_CPUS          ?= 2
NODE_MEMORY_MB     ?= 2048
NAMESPACE          ?=
ENGINE             ?=
AUTO_INSTALL       ?= 1

ENV                ?= local
ENV_FILE           ?= platform/envs/$(ENV).yaml
DOMAIN             ?= $(shell awk '/^[[:space:]]*baseDomain:/ {print $$2; exit}' $(ENV_FILE))
AUTHELIA_NAMESPACE ?= authelia
ARGOCD_NAMESPACE   ?= argocd

# --- App (kbot) ---
APP        := kbot
REGISTRY   ?= ghcr.io/pervent
VERSION    ?= $(shell git describe --tags --abbrev=0 2>/dev/null || echo v0.0.0)-$(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
TARGETOS   ?= $(shell go env GOOS)
TARGETARCH ?= $(shell go env GOARCH)
IMAGE      := $(REGISTRY)/$(APP):$(VERSION)-$(TARGETARCH)
IMG_ENGINE ?= $(or $(ENGINE),docker)

export CLUSTER_NAME NODES NODE_CPUS NODE_MEMORY_MB NAMESPACE ENGINE AUTO_INSTALL DOMAIN AUTHELIA_NAMESPACE ARGOCD_NAMESPACE

TOOLS := minikube kind k3d

.DEFAULT_GOAL := help
.PHONY: help $(TOOLS) status cluster-clean lint helm-deps ensure-cluster dev dev-local dev-gitops \
        format test build linux arm macos windows image push clean

help: ## Показати цю довідку
	@awk 'BEGIN {FS = ":.*?## "} /^[a-zA-Z0-9_%-]+:.*?## / {printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

# ---------- Шар 1: Кластер ----------
minikube: ## Кластер minikube (3 ноди)
	@$(INFRA_SCRIPTS)/minikube.sh up

kind: ## Кластер kind (1 control-plane + 2 workers)
	@$(INFRA_SCRIPTS)/kind.sh up

k3d: ## Кластер k3d (1 server + 2 agents + Gateway API CRDs)
	@$(INFRA_SCRIPTS)/k3d.sh up

ensure-cluster: ## Перевірити кластер; якщо недоступний — автоматично підняти k3d
	@if ! kubectl cluster-info >/dev/null 2>&1; then \
		echo "Кластер не знайдено — піднімаю k3d..."; \
		$(INFRA_SCRIPTS)/k3d.sh up; \
	else \
		echo "Кластер доступний: $$(kubectl config current-context)"; \
	fi

status-%: ## Стан кластера (status-minikube | status-kind | status-k3d)
	@$(INFRA_SCRIPTS)/$*.sh status

status: ## Стан усіх локальних кластерів
	@for t in $(TOOLS); do echo "===== $$t ====="; $(INFRA_SCRIPTS)/$$t.sh status || true; done

delete-%: ## Видалити кластер (delete-minikube | delete-kind | delete-k3d)
	@$(INFRA_SCRIPTS)/$*.sh down

cluster-clean: ## Видалити всі три локальні кластери
	@for t in $(TOOLS); do $(INFRA_SCRIPTS)/$$t.sh down || true; done

# ---------- Шар 2: Платформа ----------
helm-deps: ## Завантажити залежності платформенних Helm-чартів
	@for c in cert-manager traefik authelia argocd; do \
		helm dependency build $(CHARTS_DIR)/$$c; \
	done

dev: dev-local ## Аліас для dev-local (перевіряє/піднімає k3d + платформу)

dev-local: ensure-cluster helm-deps ## Платформа (cert-manager, mesh-pki, traefik, authelia, smoke-test whoami)
	helm upgrade --install cert-manager $(CHARTS_DIR)/cert-manager --create-namespace --namespace cert-manager --wait
	helm upgrade --install mesh-pki $(CHARTS_DIR)/mesh-pki --namespace cert-manager --wait -f $(ENV_FILE)
	kubectl wait --for=condition=Ready clusterissuer/mesh --timeout=60s
	helm upgrade --install traefik $(CHARTS_DIR)/traefik --create-namespace --namespace traefik --wait -f $(ENV_FILE)
	kubectl wait --for=condition=Ready certificate/traefik-wildcard-tls -n traefik --timeout=60s
	bash $(PLAT_SCRIPTS)/authelia-secrets.sh
	helm upgrade --install authelia $(CHARTS_DIR)/authelia --create-namespace --namespace $(AUTHELIA_NAMESPACE) --wait -f $(ENV_FILE)
	helm upgrade --install whoami $(SMOKE_DIR) --create-namespace --namespace whoami -f $(ENV_FILE)

dev-gitops: dev-local ## Платформа + Argo CD (OIDC)
	bash $(PLAT_SCRIPTS)/render-argocd-oidc.sh
	helm upgrade --install argocd $(CHARTS_DIR)/argocd --create-namespace --namespace $(ARGOCD_NAMESPACE) --wait \
		-f $(ENV_FILE) \
		-f state/argocd/oidc-values.yml \
		--set-file 'argo-cd.configs.secret.extra.oidc\.argocd\.clientSecret=state/authelia/argocd_client_secret'

lint: ## Перевірити платформенні Helm-чарти та скрипти
	helm lint $(SMOKE_DIR) -f $(ENV_FILE)
	helm lint $(CHARTS_DIR)/cert-manager
	helm lint $(CHARTS_DIR)/mesh-pki -f $(ENV_FILE)
	helm lint $(CHARTS_DIR)/traefik -f $(ENV_FILE)
	helm lint $(CHARTS_DIR)/authelia -f $(ENV_FILE) --skip-schema-validation
	helm lint $(CHARTS_DIR)/argocd -f $(ENV_FILE)
	helm lint platform/gitops --set repoURL=https://github.com/PerVenT/kbot.git --set env=dev
	helm lint $(APP_DIR)/helm
	@for f in $(INFRA_SCRIPTS)/*.sh $(PLAT_SCRIPTS)/*.sh; do bash -n $$f && echo "ok  $$f"; done

# ---------- Шар 3: Додаток (kbot) ----------
format: ## Форматувати Go-код kbot
	cd $(APP_DIR) && gofmt -s -w .

test: ## Запустити Go-тести kbot
	cd $(APP_DIR) && go test -v ./...

build: ## Зібрати бінарник kbot під TARGETOS/TARGETARCH
	cd $(APP_DIR) && mkdir -p bin && \
		CGO_ENABLED=0 GOOS=$(TARGETOS) GOARCH=$(TARGETARCH) \
		go build -trimpath -ldflags "-s -w -X kbot/cmd.appVersion=$(VERSION)" \
		-o bin/$(APP)-$(VERSION)-$(TARGETOS)-$(TARGETARCH) .

linux: ## Збірка kbot під linux/amd64
	@$(MAKE) build TARGETOS=linux TARGETARCH=amd64

arm: ## Збірка kbot під linux/arm64
	@$(MAKE) build TARGETOS=linux TARGETARCH=arm64

macos: ## Збірка kbot під darwin/arm64
	@$(MAKE) build TARGETOS=darwin TARGETARCH=arm64

windows: ## Збірка kbot під windows/amd64
	cd $(APP_DIR) && mkdir -p bin && \
		CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
		go build -trimpath -ldflags "-s -w -X kbot/cmd.appVersion=$(VERSION)" \
		-o bin/$(APP)-$(VERSION)-windows-amd64.exe .

image: ## Зібрати контейнерний образ kbot під поточну архітектуру
	$(IMG_ENGINE) build --build-arg TARGETOS=linux --build-arg TARGETARCH=$(TARGETARCH) \
		--build-arg VERSION=$(VERSION) -t $(IMAGE) $(APP_DIR)

push: ## Запушити образ kbot у REGISTRY
	$(IMG_ENGINE) push $(IMAGE)

clean: ## Видалити локальні бінарники та зібраний образ kbot
	rm -rf $(APP_DIR)/bin/
	-$(IMG_ENGINE) rmi -f $(IMAGE)
