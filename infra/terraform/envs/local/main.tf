# local env: kind | k3d у Docker (WSL) → Cilium → Envoy Gateway → Flux (платформа з flux/local).
# kbot сюди НЕ входить: make local-app (локальний образ).
# Модулі — з сусіднього checkout tf-cluster; після тегу: github.com/PerVenT/tf//modules/<m>?ref=<тег>

# Значення середовища — у variables.tf (SSoT). auth-config рендерить make oidc-config (render-k8s-oidc.sh).
locals {
  pki_dir          = var.pki_dir != "" ? var.pki_dir : abspath("${path.root}/../../../../state/pki")
  auth_config_path = var.auth_config_path != "" ? var.auth_config_path : abspath("${path.root}/../../../../state/local/auth-config.yaml")

  cluster_inputs = {
    cluster_name               = var.cluster.name
    workers                    = var.cluster.workers
    pod_subnet                 = var.cluster.pod_subnet
    service_subnet             = var.cluster.service_subnet
    listen_address             = var.ingress.listen_address
    api_listen_address         = var.api.listen_address
    api_extra_sans             = concat(["api.${var.dns.base_domain}"], var.api.extra_sans)
    apiserver_auth_config_path = local.auth_config_path
  }

  # Значення infra, потрібні платформі → ConfigMap flux-system/cluster-vars (valuesFrom / postBuild)
  cluster_vars = {
    base_domain           = var.dns.base_domain
    lb_pool_svc           = var.network.lb_pool_svc
    lb_pool_app           = var.network.lb_pool_app
    oidc_client_id        = var.oidc.client_id
    kbot_image_repository = var.registry.kbot_image_repository
    git_url               = var.gitops.url
  }
}

# Layer 1: кластер 
module "k3d" {
  source = "../../../../../tf-cluster/modules/k3d"
  count  = var.distro == "k3d" ? 1 : 0

  cluster_name               = local.cluster_inputs.cluster_name
  workers                    = local.cluster_inputs.workers
  pod_subnet                 = local.cluster_inputs.pod_subnet
  service_subnet             = local.cluster_inputs.service_subnet
  listen_address             = local.cluster_inputs.listen_address
  api_listen_address         = local.cluster_inputs.api_listen_address
  api_extra_sans             = local.cluster_inputs.api_extra_sans
  apiserver_auth_config_path = local.cluster_inputs.apiserver_auth_config_path
}

module "kind" {
  source = "../../../../../tf-cluster/modules/kind"
  count  = var.distro == "kind" ? 1 : 0

  cluster_name               = local.cluster_inputs.cluster_name
  workers                    = local.cluster_inputs.workers
  pod_subnet                 = local.cluster_inputs.pod_subnet
  service_subnet             = local.cluster_inputs.service_subnet
  listen_address             = local.cluster_inputs.listen_address
  api_listen_address         = local.cluster_inputs.api_listen_address
  api_extra_sans             = local.cluster_inputs.api_extra_sans
  apiserver_auth_config_path = local.cluster_inputs.apiserver_auth_config_path
}

# Cluster Contract обраного дистрибутива. Поатрибутно: типи outputs k3d і kind різняться (cni_values),
# тому concat цілих обʼєктів не уніфікується.
locals {
  c = {
    name               = one(concat(module.k3d[*].name, module.kind[*].name))
    endpoint           = one(concat(module.k3d[*].endpoint, module.kind[*].endpoint))
    ca_certificate     = one(concat(module.k3d[*].ca_certificate, module.kind[*].ca_certificate))
    client_certificate = one(concat(module.k3d[*].client_certificate, module.kind[*].client_certificate))
    client_key         = one(concat(module.k3d[*].client_key, module.kind[*].client_key))
    api_host           = one(concat(module.k3d[*].api_host, module.kind[*].api_host))
    api_port           = one(concat(module.k3d[*].api_port, module.kind[*].api_port))
    kubeconfig         = one(concat(module.k3d[*].kubeconfig, module.kind[*].kubeconfig))
    cni_values         = jsondecode(one(concat([for m in module.k3d : jsonencode(m.cni_values)], [for m in module.kind : jsonencode(m.cni_values)])))
  }
}

# Layer 1.5: intermediate CA для cert-manager — ДО старту Flux (працює без CNI: лише API/etcd).
# Root у кластер не потрапляє: тільки ca.crt (публічний сертифікат root) для перевірки ланцюжка.
resource "kubernetes_namespace_v1" "cert_manager" {
  metadata {
    name = "cert-manager"
  }
  lifecycle {
    ignore_changes = [metadata[0].labels, metadata[0].annotations]
  }
}

resource "kubernetes_secret_v1" "kube_ca" {
  metadata {
    name      = "kube-ca"
    namespace = kubernetes_namespace_v1.cert_manager.metadata[0].name
  }
  type = "kubernetes.io/tls"
  data = {
    "tls.crt" = try(file("${local.pki_dir}/ca.pem"), "")
    "tls.key" = try(file("${local.pki_dir}/ca.key"), "")
    "ca.crt"  = try(file("${local.pki_dir}/root.pem"), "")
  }
}

# Layer 2: Cilium → Envoy Gateway → Flux (FluxInstance синхронізує gitops.path з gitops.branch)
module "platform" {
  source     = "../../../../../tf-cluster/modules/platform-bootstrap"
  depends_on = [kubernetes_secret_v1.kube_ca]

  cluster = {
    name       = local.c.name
    api_host   = local.c.api_host
    api_port   = local.c.api_port
    cni_values = local.c.cni_values
  }

  cni = {
    operator_replicas = 1
    hubble_enabled    = true
  }

  git = {
    auth = "none"
    url  = var.gitops.url
    ref  = "refs/heads/${var.gitops.branch}"
    path = var.gitops.path
  }

  flux = {
    cluster_vars = local.cluster_vars
  }
}
