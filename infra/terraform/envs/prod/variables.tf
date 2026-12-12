# prod env — ЄДИНЕ ДЖЕРЕЛО значень рівня infra (SSoT).
# Скрипти й Makefile читають їх: yq -p hcl '.variable.<група>.default.<ключ>'. Тому default — лише літерали.
# У tfvars — тільки секрети / значення облікового запису (див. vars.tfvars.example).

variable "cluster" {
  description = "Кластер: імʼя (містить імʼя середовища — видно в kube-контексті)"
  type        = object({ name = string })
  default     = { name = "kbot-prod" }

  validation {
    condition     = can(regex("^[a-z0-9-]+$", var.cluster.name))
    error_message = "cluster.name: лише [a-z0-9-]."
  }
}

variable "gke" {
  description = "GKE: локація, пул вузлів"
  type = object({
    location     = string
    pool_name    = string
    machine_type = string
    node_count   = number
    disk_size_gb = number
  })
  default = {
    location     = "us-central1-c"
    pool_name    = "main"
    machine_type = "e2-medium"
    node_count   = 2
    disk_size_gb = 30
  }
}

variable "dns" {
  description = "Базовий домен середовища (платформа отримує його з cluster-vars); споживач зʼявиться разом з GitOps у prod"
  type        = object({ base_domain = string })
  default     = { base_domain = "pervent.dev" }
}

# --- Значення облікового запису ---

variable "project_id" {
  type        = string
  description = "GCP project ID"
}
