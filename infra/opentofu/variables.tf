variable "aws_region" {
  description = "Primary cloud region for the DepotGrid control plane and depot bucket."
  type        = string
  default     = "eu-north-1"
}

variable "environment" {
  description = "Deployment environment identifier (staging or prod)."
  type        = string
  default     = "prod"
}

variable "vpc_cidr" {
  description = "CIDR range for the multi-AZ cluster VPC."
  type        = string
  default     = "10.42.0.0/16"
}

variable "kubernetes_version" {
  description = "Managed Kubernetes control-plane version."
  type        = string
  default     = "1.31"
}

variable "depot_chunk_expiration_days" {
  description = "Days before unreferenced multipart chunk uploads abort."
  type        = number
  default     = 3
}

variable "postgres_instance_class" {
  description = "Multi-AZ RDS PostgreSQL 16 instance class for the double-entry commerce ledger."
  type        = string
  default     = "db.t4g.medium"
}
