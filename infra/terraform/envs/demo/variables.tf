variable "hcloud_token" {
  type        = string
  default     = null
  sensitive   = true
  description = "Optional Hetzner Cloud API token (prefer HCLOUD_TOKEN env var)"
}

variable "cluster_name" {
  type        = string
  default     = "kbot-dev"
  description = "Cluster name"
}

variable "location" {
  type        = string
  default     = "fsn1"
  description = "Hetzner datacenter location (fsn1 [DE], nbg1 [DE], hel1 [FI], ash [US], hil [US], sin [SG])"
}

variable "server_type" {
  type        = string
  default     = "cx22"
  description = "Hetzner server type for control-plane node"
}

variable "agent_count" {
  type        = number
  default     = 0
  description = "Additional worker nodes (0 = single-node dev cluster)"
}

variable "ssh_public_key" {
  type        = string
  description = "SSH public key string injected into Hetzner nodes (e.g. from `ssh-add -L`, private key stays in ssh-agent)"
}

variable "allowed_ssh_cidrs" {
  type        = list(string)
  default     = ["0.0.0.0/0", "::/0"]
  description = "CIDRs allowed for SSH (22) and Kubernetes API (6443)"
}

variable "github_token" {
  type        = string
  default     = null
  sensitive   = true
  description = "Optional GitHub PAT (prefer GITHUB_TOKEN env var)"
}

variable "github_owner" {
  type        = string
  default     = "PerVenT"
  description = "GitHub user or organization owning the GitOps repo"
}

variable "github_repository" {
  type        = string
  default     = "kbot"
  description = "GitHub repository name for Flux GitOps"
}

variable "create_github_repo" {
  type        = bool
  default     = false
  description = "Set true to create a new GitOps repo; false attaches deploy key to existing repo"
}

variable "git_ref" {
  type        = string
  default     = "refs/heads/develop"
  description = "Git ref synced by FluxInstance"
}

variable "git_path" {
  type        = string
  default     = "platform/flux/dev"
  description = "Path inside the GitOps repo synced by FluxInstance"
}
