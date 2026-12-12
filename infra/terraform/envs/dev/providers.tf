provider "hyperv" {
  user     = var.hyperv.user
  password = var.hyperv_password
  host     = var.hyperv.host
  port     = var.hyperv.port
  https    = var.hyperv.https
  insecure = true
}

provider "github" {
  owner = local.gh[0]
  token = var.github_token
}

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
