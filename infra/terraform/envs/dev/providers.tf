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

# Створює/видаляє deploy key для Flux. Токен — з оточення GITHUB_TOKEN (make dev-up/dev-down: gh auth token),
provider "github" {
  owner = local.gh[0]
}