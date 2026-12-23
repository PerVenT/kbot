# Окремий довгоживучий state для GCP Cloud KMS (KeyRing у GCP не видаляється, тому винесений із envs/stage).
module "gcp_kms" {
  source = "github.com/PerVenT/tf//modules/gcp-kms?ref=v0.4.0"

  project_id   = var.project_id
  location     = var.location
  keyring_name = var.keyring_name
  key_name     = var.key_name
}
