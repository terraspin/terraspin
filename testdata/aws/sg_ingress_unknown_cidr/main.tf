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

resource "aws_eip" "synth" {
  domain = "vpc"
}

resource "aws_security_group" "unknown_cidr" {
  name        = "SYNTH_sg_ingress_unknown_cidr"
  description = "Synthetic security group with an unknown ingress CIDR"
  vpc_id      = "vpc-SYNTH_UNKNOWN_CIDR"

  ingress {
    from_port   = 22
    to_port     = 22
    protocol    = "tcp"
    cidr_blocks = ["${aws_eip.synth.public_ip}/32"]
  }
}
