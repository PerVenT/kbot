variable "project_id" {
  type        = string
  description = "GCP project ID"
}

variable "location" {
  type        = string
  default     = "us-central1-c"
  description = "GCP zone or region"
}

variable "cluster_name" {
  type        = string
  default     = "kbot-dev"
  description = "Kubernetes cluster name"
}

variable "pool_name" {
  type        = string
  default     = "main"
  description = "Default worker node pool name"
}

variable "machine_type" {
  type        = string
  default     = "e2-medium"
  description = "Worker node machine type"
}

variable "node_count" {
  type        = number
  default     = 2
  description = "Number of worker nodes"
}

variable "disk_size_gb" {
  type        = number
  default     = 30
  description = "Boot disk size per node (GB)"
}
