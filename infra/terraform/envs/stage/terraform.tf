terraform {
  required_version = ">= 1.8"

  required_providers {
    hcloud = {
      source  = "hetznercloud/hcloud"
      version = "~> 1.71"
    }
    ssh = {
      source  = "loafoe/ssh"
      version = "~> 2.7"
    }
    random = {
      source  = "hashicorp/random"
      version = "~> 3.6"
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
      version = "~> 6.6"
    }
    tls = {
      source  = "hashicorp/tls"
      version = "~> 4.0"
    }
    desec = {
      source  = "Valodim/desec"
      version = "~> 0.6.1"
    }
  }

  backend "gcs" {
    bucket = "intensive-devops101"
    prefix = "envs/stage"
  }
}
