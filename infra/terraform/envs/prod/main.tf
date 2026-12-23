module "cluster" {
  source = "github.com/PerVenT/tf//modules/gke?ref=v0.4.1"

  project_id   = var.project_id
  location     = var.gke.location
  cluster_name = var.cluster.name
  pool_name    = var.gke.pool_name
  machine_type = var.gke.machine_type
  node_count   = var.gke.node_count
  disk_size_gb = var.gke.disk_size_gb
}
