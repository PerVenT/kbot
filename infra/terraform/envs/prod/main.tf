module "cluster" {
  source = "github.com/PerVenT/tf//modules/gke?ref=v0.1.1"

  project_id   = var.project_id
  location     = var.location
  cluster_name = var.cluster_name
  pool_name    = var.pool_name
  machine_type = var.machine_type
  node_count   = var.node_count
  disk_size_gb = var.disk_size_gb
}
