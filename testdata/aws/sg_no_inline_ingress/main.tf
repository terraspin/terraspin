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

resource "aws_security_group" "no_inline_ingress" {
  name        = "SYNTH_sg_no_inline_ingress"
  description = "Synthetic security group without inline ingress"
  vpc_id      = "vpc-SYNTH_NO_INGRESS"
}
