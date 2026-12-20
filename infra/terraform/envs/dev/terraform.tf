terraform {
  required_version = ">= 1.13"

  # State — локальний файл (gitignored); у ньому приватний deploy key.
  required_providers {
    external = {
      source  = "hashicorp/external"
      version = ">= 2.4"
    }
    helm = {
      source  = "hashicorp/helm"
      version = ">= 3.3"
    }
    kubernetes = {
      source  = "hashicorp/kubernetes"
      version = ">= 3.6"
    }
    github = {
      source  = "integrations/github"
      version = ">= 6.13"
    }
    tls = {
      source  = "hashicorp/tls"
      version = ">= 4.4"
    }
  }
}
