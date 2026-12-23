# Значення середовища — у variables.tf (SSoT); owner/repo GitOps виводяться з gitops.url
locals {
  gh = regex("github\\.com/([^/]+)/([^/.]+)", var.gitops.url)

  # Значення infra, потрібні платформі → ConfigMap flux-system/cluster-vars (valuesFrom / postBuild)
  cluster_vars = {
    base_domain           = var.dns.base_domain
    oidc_client_id        = var.oidc.client_id
    kbot_image_repository = var.registry.kbot_image_repository
    git_url               = var.gitops.url
  }
}

# Layer 1a: Compute (Hetzner Cloud VMs + private network + firewall)
module "vm" {
  source = "github.com/PerVenT/tf//modules/vm-hetzner?ref=v0.4.0"

  cluster_name      = var.cluster.name
  location          = var.hetzner.location
  server_type       = var.hetzner.server_type
  agent_count       = var.hetzner.agent_count
  ssh_public_key    = trimspace(var.ssh_public_key)
  allowed_ssh_cidrs = var.hetzner.allowed_ssh_cidrs
}

# Layer 1b: Kubernetes Distro (cloud-agnostic k3s over SSH via ssh-agent, prepared for Cilium eBPF)
module "k3s" {
  source = "github.com/PerVenT/tf//modules/k3s?ref=v0.4.0"

  cluster_name  = var.cluster.name
  nodes         = module.vm.nodes
  ssh_user      = module.vm.ssh_user
  ssh_use_agent = true
  cilium_mode   = true
}

# Layer 2a: CNI (Cilium eBPF with kube-proxy replacement)
module "cilium" {
  source = "github.com/PerVenT/tf//modules/cni-cilium?ref=v0.4.1"

  k8s_service_host  = module.k3s.api_host
  operator_replicas = var.hetzner.agent_count > 0 ? 2 : 1
  hubble_enabled    = true
}

# Layer 2b: Gateway API (dedicated Envoy Gateway)
module "envoy_gateway" {
  source     = "github.com/PerVenT/tf//modules/envoy-gateway?ref=v0.4.1"
  depends_on = [module.cilium]
}

# Layer 2c: Git Auth (SSH deploy key + optional repo creation)
module "git" {
  source = "github.com/PerVenT/tf//modules/git-github?ref=v0.4.1"

  owner                = local.gh[0]
  repository           = local.gh[1]
  create_repository    = var.gitops.create_repository
  deploy_key_title     = "flux-${var.cluster.name}"
  deploy_key_read_only = true
}

# Layer 2d: GitOps (Flux Operator + FluxInstance over SSH deploy key)
module "flux" {
  source     = "github.com/PerVenT/tf//modules/flux-operator?ref=v0.4.1"
  depends_on = [module.envoy_gateway]

  git_url              = module.git.ssh_url
  git_ref              = "refs/heads/${var.gitops.branch}"
  git_path             = var.gitops.path
  git_ssh_auth_enabled = true
  git_ssh_private_key  = module.git.ssh_private_key
  git_ssh_public_key   = module.git.ssh_public_key
  git_known_hosts      = module.git.known_hosts

  cluster_vars = local.cluster_vars
}

# Layer 1.5: DNS (*.stage.pervent.dev -> публічний IP Hetzner VM, автоматично при stage-up / stage-down)
module "dns" {
  source = "github.com/PerVenT/tf//modules/dns-desec?ref=v0.4.1"

  zone = var.dns.base_domain
  records = {
    wildcard = {
      name   = "*"
      type   = "A"
      values = [module.vm.nodes[0].public_ip]
    }
  }
}
