output "cluster_name" {
  value = module.cluster.name
}

output "config_host" {
  value = module.cluster.endpoint
}

output "config_ca" {
  value     = module.cluster.ca_certificate
  sensitive = true
}

output "config_token" {
  value     = module.cluster.token
  sensitive = true
}
