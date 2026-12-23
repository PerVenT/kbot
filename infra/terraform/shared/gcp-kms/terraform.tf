terraform {
  required_version = ">= 1.8"

  required_providers {
    google = {
      source  = "hashicorp/google"
      version = ">= 8.12"
    }
  }

  backend "gcs" {
    bucket = "intensive-devops101"
    prefix = "shared/gcp-kms"
  }
}
