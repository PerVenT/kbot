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

# Layer 1a: Compute (Hyper-V VMs)
module "vm" {
  source = "github.com/PerVenT/tf//modules/vm-hyperv?ref=v0.3.0"

  cluster_name   = var.cluster.name
  switch_name    = var.hyperv.switch_name
  vlan_id        = var.hyperv.vlan_id
  base_vhdx_path = var.hyperv.base_vhdx_path
  vm_storage_dir = var.hyperv.vm_storage_dir
  nodes          = var.hyperv.nodes
  ssh_user       = var.hyperv.ssh_user
}

# Layer 1b: Kubernetes Distro
module "k3s" {
  source = "github.com/PerVenT/tf//modules/k3s?ref=v0.3.0"

  cluster_name  = var.cluster.name
  nodes         = module.vm.nodes
  ssh_user      = module.vm.ssh_user
  ssh_use_agent = true
  cilium_mode   = true
}

# Layer 2a: CNI (Cilium eBPF + L2 Announcements for local LoadBalancer IPs)
module "cilium" {
  source = "github.com/PerVenT/tf//modules/cni-cilium?ref=v0.3.0"

  k8s_service_host         = module.k3s.api_host
  operator_replicas        = length(var.hyperv.nodes) > 1 ? 2 : 1
  hubble_enabled           = true
  l2_announcements_enabled = true
}

# Layer 2b: Gateway API
module "gateway" {
  source     = "github.com/PerVenT/tf//modules/envoy-gateway?ref=v0.3.0"
  depends_on = [module.cilium]
}

# Layer 2c: Git Auth (SSH deploy key)
module "git" {
  source = "github.com/PerVenT/tf//modules/git-github?ref=v0.3.0"

  owner                = local.gh[0]
  repository           = local.gh[1]
  create_repository    = false
  deploy_key_title     = "flux-${var.cluster.name}"
  deploy_key_read_only = true
}

# Layer 2d: GitOps (Flux Operator + FluxInstance)
module "flux" {
  source     = "github.com/PerVenT/tf//modules/flux-operator?ref=v0.3.0"
  depends_on = [module.gateway]

  git_url              = module.git.ssh_url
  git_ref              = "refs/heads/${var.gitops.branch}"
  git_path             = var.gitops.path
  git_ssh_auth_enabled = true
  git_ssh_private_key  = module.git.ssh_private_key
  git_ssh_public_key   = module.git.ssh_public_key
  git_known_hosts      = module.git.known_hosts

  cluster_vars = local.cluster_vars
}
