output "crypto_key_id" {
  description = "URI ключа для .sops.yaml (gcp_kms)"
  value       = module.gcp_kms.crypto_key_id
}

output "service_account_email" {
  description = "GSA email (роль cryptoKeyDecrypter) для make stage-secrets"
  value       = module.gcp_kms.service_account_email
}
