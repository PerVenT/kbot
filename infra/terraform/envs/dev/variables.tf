# dev env — ЄДИНЕ ДЖЕРЕЛО значень рівня infra (SSoT).
# Скрипти й Makefile читають їх: yq -p hcl '.variable.<група>.default.<ключ>'. Тому default — лише літерали.
# У tfvars — тільки секрети / значення облікового запису (див. vars.tfvars.example).

variable "cluster" {
  description = "Кластер: імʼя (містить імʼя середовища — видно в kube-контексті)"
  type        = object({ name = string })
  default     = { name = "kbot-dev" }

  validation {
    condition     = can(regex("^[a-z0-9-]+$", var.cluster.name))
    error_message = "cluster.name: лише [a-z0-9-]."
  }
}

variable "hyperv" {
  description = "Hyper-V: WinRM-підключення, мережа, сховище і вузли кластера"
  type = object({
    host           = string
    port           = number
    https          = bool
    user           = string
    switch_name    = string
    vlan_id        = optional(number)
    base_vhdx_path = string
    vm_storage_dir = string
    ssh_user       = string
    nodes = list(object({
      name          = string
      ip            = string
      role          = string
      cpus          = optional(number, 2)
      memory_mb     = optional(number, 2048)
      disk_size_gb  = optional(number, 30)
      mac_address   = optional(string, "")
      seed_iso_path = optional(string, "")
    }))
  })
  default = {
    host           = "192.168.128.1"
    port           = 5985
    https          = false
    user           = "PerVenT"
    switch_name    = "External"
    vlan_id        = null
    base_vhdx_path = "D:\\VMs\\images\\debian-13-genericcloud-amd64.vhdx"
    vm_storage_dir = "D:\\VMs\\kbot-dev"
    ssh_user       = "debian"
    nodes = [
      {
        name          = "cp-0"
        ip            = "192.168.128.20"
        role          = "server"
        cpus          = 2
        memory_mb     = 4096
        disk_size_gb  = 30
        mac_address   = "00155D800120"
        seed_iso_path = "D:\\VMs\\kbot-dev\\cp-0-seed.iso"
      }
    ]
  }
}

variable "dns" {
  description = "Базовий домен середовища (платформа отримує його з cluster-vars)"
  type        = object({ base_domain = string })
  default     = { base_domain = "dev.pervent.dev" }
}

variable "oidc" {
  description = "OIDC client id (audience); той самий client id отримують Authelia і kbot (cluster-vars)"
  type        = object({ client_id = string })
  default     = { client_id = "kbot" }
}

variable "gitops" {
  description = "Джерело FluxInstance (SSH deploy key; owner/repo виводяться з url)"
  type = object({
    url    = string
    branch = string
    path   = string
  })
  default = {
    url    = "https://github.com/PerVenT/kbot"
    branch = "develop"
    path   = "platform/gitops/flux/dev"
  }
}

variable "registry" {
  description = "Префікс образу kbot (<repository>/kbot)"
  type        = object({ kbot_image_repository = string })
  default     = { kbot_image_repository = "ghcr.io/pervent" }
}

# --- Секрети ---

variable "hyperv_password" {
  type        = string
  sensitive   = true
  description = "Windows Administrator password for Hyper-V WinRM (pass via TF_VAR_hyperv_password)"
}

variable "github_token" {
  type        = string
  default     = null
  sensitive   = true
  description = "Optional GitHub PAT (prefer GITHUB_TOKEN env var)"
}
