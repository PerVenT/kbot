output "cluster_name" {
  value = local.c.name
}

output "context" {
  description = "kube-контекст у ~/.kube/config"
  value       = "${var.distro}-${var.cluster.name}"
}

output "endpoint" {
  value = local.c.endpoint
}

output "kubeconfig" {
  value     = local.c.kubeconfig
  sensitive = true
}
