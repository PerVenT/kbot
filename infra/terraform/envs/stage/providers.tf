provider "hcloud" {
  token = var.hcloud_token
}

provider "github" {
  owner = local.gh[0]
  token = var.github_token
}

# Токен читається автоматично зі змінної середовища DESEC_API_TOKEN
provider "desec" {}

provider "kubernetes" {
  host                   = module.k3s.endpoint
  cluster_ca_certificate = module.k3s.ca_certificate
  client_certificate     = module.k3s.client_certificate
  client_key             = module.k3s.client_key
}

provider "helm" {
  kubernetes = {
    host                   = module.k3s.endpoint
    cluster_ca_certificate = module.k3s.ca_certificate
    client_certificate     = module.k3s.client_certificate
    client_key             = module.k3s.client_key
  }
}
