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

resource "aws_vpc_security_group_ingress_rule" "range" {
  security_group_id = "sg-SYNTH_RANGE_21_22"
  cidr_ipv4         = "0.0.0.0/0"
  from_port         = 21
  to_port           = 22
  ip_protocol       = "tcp"
}
