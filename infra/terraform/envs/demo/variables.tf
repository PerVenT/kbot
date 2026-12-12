# demo env — ЄДИНЕ ДЖЕРЕЛО значень рівня infra (SSoT).
# Скрипти й Makefile читають їх: yq -p hcl '.variable.<група>.default.<ключ>'. Тому default — лише літерали.
# У tfvars — тільки секрети / значення облікового запису (див. vars.tfvars.example).

variable "cluster" {
  description = "Кластер: імʼя (містить імʼя середовища — видно в kube-контексті)"
  type        = object({ name = string })
  default     = { name = "kbot-demo" }

  validation {
    condition     = can(regex("^[a-z0-9-]+$", var.cluster.name))
    error_message = "cluster.name: лише [a-z0-9-]."
  }
}

variable "hetzner" {
  description = "Hetzner Cloud: локація, тип сервера, кількість агентів, доступ SSH/API"
  type = object({
    location          = string
    server_type       = string
    agent_count       = number
    allowed_ssh_cidrs = list(string)
  })
  default = {
    location          = "fsn1"
    server_type       = "cx22"
    agent_count       = 0
    allowed_ssh_cidrs = ["0.0.0.0/0", "::/0"]
  }
}

variable "dns" {
  description = "Базовий домен середовища (платформа отримує його з cluster-vars)"
  type        = object({ base_domain = string })
  default     = { base_domain = "demo.pervent.dev" }
}

variable "oidc" {
  description = "OIDC client id (audience); той самий client id отримують Authelia і kbot (cluster-vars)"
  type        = object({ client_id = string })
  default     = { client_id = "kbot" }
}

variable "gitops" {
  description = "Джерело FluxInstance (SSH deploy key; owner/repo виводяться з url)"
  type = object({
    url               = string
    branch            = string
    path              = string
    create_repository = bool
  })
  default = {
    url               = "https://github.com/PerVenT/kbot"
    branch            = "develop"
    path              = "platform/gitops/flux/demo"
    create_repository = false
  }
}

variable "registry" {
  description = "Префікс образу kbot (<repository>/kbot)"
  type        = object({ kbot_image_repository = string })
  default     = { kbot_image_repository = "ghcr.io/pervent" }
}

# --- Секрети ---

variable "hcloud_token" {
  type        = string
  default     = null
  sensitive   = true
  description = "Optional Hetzner Cloud API token (prefer HCLOUD_TOKEN env var)"
}

variable "ssh_public_key" {
  type        = string
  description = "SSH public key injected into Hetzner nodes (e.g. from `ssh-add -L`, private key stays in ssh-agent)"
}

variable "github_token" {
  type        = string
  default     = null
  sensitive   = true
  description = "Optional GitHub PAT (prefer GITHUB_TOKEN env var)"
}
