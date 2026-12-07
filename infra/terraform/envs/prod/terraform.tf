terraform {
  required_version = ">= 1.8"

  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 6.35"
    }
  }

  # Перед першим локальним `tofu init` закоментуй блок backend,
  # а після створення GCS-бакета підстав своє ім'я бакета і виконай `tofu init -migrate-state`.
  backend "gcs" {
    bucket = "intensive-devops101"
    prefix = "envs/prod"
  }
}
