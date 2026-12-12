provider "kubernetes" {
  host                   = local.c.endpoint
  cluster_ca_certificate = local.c.ca_certificate
  client_certificate     = local.c.client_certificate
  client_key             = local.c.client_key
}

provider "helm" {
  kubernetes = {
    host                   = local.c.endpoint
    cluster_ca_certificate = local.c.ca_certificate
    client_certificate     = local.c.client_certificate
    client_key             = local.c.client_key
  }
}

# git.auth = none → GitHub API не використовується, але модуль git-github оголошує провайдер
provider "github" {}
