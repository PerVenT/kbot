output "cluster_name" {
  value = module.k3s.name
}

output "config_host" {
  value = module.k3s.endpoint
}

output "nodes" {
  value = module.vm.nodes
}

output "kubeconfig" {
  value     = module.k3s.kubeconfig
  sensitive = true
}
