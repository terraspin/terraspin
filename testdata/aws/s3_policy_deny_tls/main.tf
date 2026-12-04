terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "6.69.1"
    }
  }
}

provider "aws" {
  region                      = "us-east-1"
  access_key                  = "test"
  secret_key                  = "test"
  skip_credentials_validation = true
  skip_requesting_account_id  = true
  skip_metadata_api_check     = true
  skip_region_validation      = true
}

resource "aws_s3_bucket_policy" "deny_tls" {
  bucket = "synth-s3-deny-tls"
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect    = "Deny"
        Principal = "*"
        Action    = "s3:*"
        Resource  = "SYNTH_S3_DENY_TLS/*"
        Condition = {
          Bool = {
            "aws:SecureTransport" = false
          }
        }
      },
      {
        Effect    = "Allow"
        Principal = { AWS = "SYNTH_PRINCIPAL" }
        Action    = "s3:GetObject"
        Resource  = "SYNTH_S3_DENY_TLS/*"
      },
    ]
  })
}
