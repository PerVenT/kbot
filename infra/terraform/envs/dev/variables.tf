# dev env — ЄДИНЕ ДЖЕРЕЛО значень рівня infra (SSoT).
# Скрипти й Makefile читають ці ж значення: yq -p hcl '.variable.<група>.default.<ключ>' (infra/dev/scripts/infra-vars.sh).
# Тому default — лише літерали (без інтерполяцій і функцій). У tfvars значення середовища не класти.

variable "cluster" {
  description = "Кластер: імʼя (kube-контекст <distro>-<name>, містить імʼя середовища), кількість worker/agent-нод і внутрішні мережі"
  type = object({
    name           = string
    workers        = number
    pod_subnet     = string
    service_subnet = string
  })
  default = {
    name           = "kbot-dev"
    workers        = 2
    pod_subnet     = "10.108.0.0/17"
    service_subnet = "10.108.128.0/18"
  }

  validation {
    condition     = can(regex("^[a-z0-9-]+$", var.cluster.name))
    error_message = "cluster.name: лише [a-z0-9-]."
  }
  validation {
    condition     = can(cidrhost(var.cluster.pod_subnet, 0)) && can(cidrhost(var.cluster.service_subnet, 0))
    error_message = "cluster.pod_subnet / service_subnet мають бути CIDR."
  }
}

variable "api" {
  description = "kube-apiserver: адреса публікації (0.0.0.0 — доступ з LAN; endpoint для TF лишається 127.0.0.1) і SAN понад api.<dns.base_domain> (той додається завжди), напр. LAN-IP машини"
  type = object({
    listen_address = string
    extra_sans     = list(string)
  })
  default = {
    listen_address = "0.0.0.0"
    extra_sans     = []
  }
}

variable "ingress" {
  description = "Адреса, на якій публікуються порти 80/443 (0.0.0.0 — з LAN: wildcard домену вказує на IP машини)"
  type        = object({ listen_address = string })
  default     = { listen_address = "0.0.0.0" }
}

variable "dns" {
  description = "Базовий домен середовища (issuer OIDC = https://auth.<base_domain>; платформа отримує його з cluster-vars)"
  type        = object({ base_domain = string })
  default     = { base_domain = "dev.pervent.dev" }
}

variable "network" {
  description = "LB-IPAM Cilium: пул для сервісів платформи і пул для застосунків (мітка platform.home.lab/lb-pool=app)"
  type = object({
    lb_pool_svc = string
    lb_pool_app = string
  })
  default = {
    lb_pool_svc = "10.108.242.0/24"
    lb_pool_app = "10.108.243.0/24"
  }

  validation {
    condition     = can(cidrhost(var.network.lb_pool_svc, 0)) && can(cidrhost(var.network.lb_pool_app, 0))
    error_message = "network.lb_pool_* мають бути CIDR."
  }
}

variable "oidc" {
  description = "Audience (client id) OIDC у kube-apiserver; той самий client id отримують Authelia і kbot (cluster-vars)"
  type = object({
      client_id = string
      ca        = string
    })
  default = {
      client_id = "kbot"
      ca        = "system"
    }
  validation {
      condition     = contains(["pki", "system"], var.oidc.ca)
      error_message = "oidc.ca: pki | system."
    }
}

variable "gitops" {
  description = "Джерело FluxInstance (публічний HTTPS, без кредів). Тимчасова гілка: make local-up GIT_BRANCH_TF=<гілка>"
  type = object({
    url    = string
    branch = string
    path   = string
  })
  default = {
    url    = "https://github.com/PerVenT/kbot"
    branch = "dev"
    path   = "platform/gitops/flux/dev"
  }
}

variable "registry" {
  description = "Звідки Flux бере kbot: образ (<repository>/kbot) і OCI-чарт"
  type = object({
    kbot_image_repository = string
    kbot_chart_url        = string
  })
  default = {
    kbot_image_repository = "ghcr.io/pervent"
    kbot_chart_url        = "oci://ghcr.io/pervent/charts/kbot"
  }
}

# --- Не дані середовища ---

variable "pki_dir" {
  type        = string
  default     = ""
  description = "Порожньо = <repo>/state/dev/auth-config.yaml"
}

variable "auth_config_path" {
  type        = string
  default     = ""
  description = "Порожньо = <repo>/state/dev/auth-config.yaml"
}
