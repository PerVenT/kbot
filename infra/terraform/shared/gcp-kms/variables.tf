variable "project_id" {
  description = "GCP project ID для Cloud KMS"
  type        = string
  default     = "intensive-devops101"
}

variable "location" {
  description = "Локація KMS KeyRing"
  type        = string
  default     = "global"
}

variable "keyring_name" {
  description = "Ім'я KMS KeyRing (у GCP не видаляється)"
  type        = string
  default     = "sops"
}

variable "key_name" {
  description = "Ім'я CryptoKey для SOPS"
  type        = string
  default     = "sops-key"
}
