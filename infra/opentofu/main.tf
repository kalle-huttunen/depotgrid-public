locals {
  name_prefix = "depotgrid-${var.environment}"
  az_suffixes = ["a", "b", "c"]
}

resource "aws_vpc" "cluster" {
  cidr_block           = var.vpc_cidr
  enable_dns_hostnames = true
  enable_dns_support   = true

  tags = {
    Name = "${local.name_prefix}-vpc"
  }
}

resource "aws_subnet" "private" {
  count             = length(local.az_suffixes)
  vpc_id            = aws_vpc.cluster.id
  cidr_block        = cidrsubnet(var.vpc_cidr, 4, count.index)
  availability_zone = "${var.aws_region}${local.az_suffixes[count.index]}"

  tags = {
    Name = "${local.name_prefix}-private-${local.az_suffixes[count.index]}"
  }
}

resource "aws_kms_key" "depot" {
  description             = "KMS key encrypting DepotGrid FastCDC object chunks and secrets"
  deletion_window_in_days = 30
  enable_key_rotation     = true
}

resource "aws_s3_bucket" "depot_chunks" {
  bucket_prefix = "${local.name_prefix}-chunks-"
}

resource "aws_s3_bucket_public_access_block" "depot_chunks" {
  bucket                  = aws_s3_bucket.depot_chunks.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_server_side_encryption_configuration" "depot_chunks" {
  bucket = aws_s3_bucket.depot_chunks.id

  rule {
    apply_server_side_encryption_by_default {
      kms_master_key_id = aws_kms_key.depot.arn
      sse_algorithm     = "aws:kms"
    }
  }
}

resource "aws_s3_bucket_lifecycle_configuration" "depot_chunks" {
  bucket = aws_s3_bucket.depot_chunks.id

  rule {
    id     = "abort-incomplete-chunk-uploads"
    status = "Enabled"

    filter {}

    abort_incomplete_multipart_upload {
      days_after_initiation = var.depot_chunk_expiration_days
    }
  }
}

resource "aws_cloudfront_origin_access_control" "depot_cdn" {
  name                              = "${local.name_prefix}-depot-oac"
  origin_access_control_origin_type = "s3"
  signing_behavior                  = "always"
  signing_protocol                  = "sigv4"
}

resource "aws_iam_role" "eks_control_plane" {
  name = "${local.name_prefix}-eks-control-plane"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Principal = { Service = "eks.amazonaws.com" }
      Action    = "sts:AssumeRole"
    }]
  })
}

resource "aws_eks_cluster" "main" {
  name     = local.name_prefix
  role_arn = aws_iam_role.eks_control_plane.arn
  version  = var.kubernetes_version

  vpc_config {
    subnet_ids              = aws_subnet.private[*].id
    endpoint_private_access = true
    endpoint_public_access  = false
  }
}

data "aws_iam_policy_document" "depot_presigner" {
  statement {
    sid       = "PresignFastCDCChunksOnly"
    effect    = "Allow"
    actions   = ["s3:GetObject", "s3:PutObject", "s3:ListBucket"]
    resources = [aws_s3_bucket.depot_chunks.arn, "${aws_s3_bucket.depot_chunks.arn}/chunks/*"]
  }

  statement {
    sid       = "UseDepotChunkKMS"
    effect    = "Allow"
    actions   = ["kms:Decrypt", "kms:GenerateDataKey"]
    resources = [aws_kms_key.depot.arn]
  }
}

resource "aws_iam_policy" "depot_presigner" {
  name   = "${local.name_prefix}-depot-presigner"
  policy = data.aws_iam_policy_document.depot_presigner.json
}

resource "aws_security_group" "ledger_postgres" {
  name        = "${local.name_prefix}-ledger-pg"
  description = "Restrict PostgreSQL 16 ledger ingress to private cluster subnets"
  vpc_id      = aws_vpc.cluster.id

  ingress {
    from_port   = 5432
    to_port     = 5432
    protocol    = "tcp"
    cidr_blocks = aws_subnet.private[*].cidr_block
  }
}

resource "aws_db_subnet_group" "ledger" {
  name       = "${local.name_prefix}-ledger-subnets"
  subnet_ids = aws_subnet.private[*].id
}

resource "aws_db_instance" "ledger" {
  identifier                      = "${local.name_prefix}-ledger"
  engine                          = "postgres"
  engine_version                  = "16"
  instance_class                  = var.postgres_instance_class
  allocated_storage               = 50
  max_allocated_storage           = 200
  storage_type                    = "gp3"
  storage_encrypted               = true
  kms_key_id                      = aws_kms_key.depot.arn
  db_name                         = "depotgrid"
  username                        = "depotgrid_admin"
  manage_master_user_password     = true
  master_user_secret_kms_key_id   = aws_kms_key.depot.arn
  multi_az                        = true
  db_subnet_group_name            = aws_db_subnet_group.ledger.name
  vpc_security_group_ids          = [aws_security_group.ledger_postgres.id]
  publicly_accessible             = false
  backup_retention_period         = 14
  deletion_protection             = true
  skip_final_snapshot             = false
  final_snapshot_identifier       = "${local.name_prefix}-ledger-final"
  copy_tags_to_snapshot           = true
  auto_minor_version_upgrade      = true
  enabled_cloudwatch_logs_exports = ["postgresql"]
}
