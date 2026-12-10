output "eks_cluster_name" {
  description = "Managed Kubernetes cluster name reconciled by Flux GitOps."
  value       = aws_eks_cluster.main.name
}

output "depot_chunks_bucket_id" {
  description = "Private S3 bucket storing content-addressed Zstd FastCDC chunks."
  value       = aws_s3_bucket.depot_chunks.id
}

output "depot_presigner_policy_arn" {
  description = "Least-privilege IAM policy bound exclusively to depot-service workload identity."
  value       = aws_iam_policy.depot_presigner.arn
}

output "ledger_postgres_endpoint" {
  description = "Private Multi-AZ PostgreSQL 16 endpoint backing the double-entry commerce ledger and transactional outbox."
  value       = aws_db_instance.ledger.endpoint
}
