# AWS plan fixtures

These fixtures are generated offline from the official HashiCorp AWS provider with synthetic configuration and fake credentials. They never require an AWS account or an apply.

## Provenance

- Terraform: 1.16.6 (updated by scripts/gen-aws-fixtures.sh)
- AWS provider: 6.69.1 (pinned exactly in every scenario)
- Generation: `scripts/gen-aws-fixtures.sh` runs `init -backend=false`, `plan -refresh=false`, then removes the volatile `timestamp` and sorts JSON keys with `jq -S`.
- All scenario data uses `SYNTH_` names where identifiers are configurable. No account IDs, real ARNs, access keys, or machine paths are included.

## Scenarios

| Scenario | Provenance | Resources | Resource changes | Observed behavior |
| --- | --- | --- | ---: | --- |
| `ebs_encrypted` | GENERATED | EBS volume | 1 | encrypted is `true` |
| `ebs_unencrypted` | GENERATED | EBS volume | 1 | encrypted is `false` |
| `eks_private` | GENERATED | EKS cluster | 1 | endpoint public access is `false` |
| `eks_public_endpoint` | GENERATED | EKS cluster | 1 | public CIDR is `0.0.0.0/0` |
| `eks_public_restricted` | GENERATED | EKS cluster | 1 | public CIDR is `10.0.0.0/8` |
| `iam_allow_not_action` | GENERATED | IAM policy | 1 | `Allow` with `NotAction: ["iam:*"]` and `Resource: *`; `NotAction` is not evaluated by AWS-IAM-001 |
| `iam_deny_all` | GENERATED | IAM policy | 1 | `Deny` statement with `Action` and `Resource` wildcards |
| `iam_policy_heredoc` | GENERATED | IAM policy | 1 | heredoc policy with wildcard `Action` and `Resource` |
| `iam_scoped` | GENERATED | IAM policy | 1 | scoped S3 `GetObject` action and resource |
| `iam_split_statements` | GENERATED | IAM policy | 1 | `Action: *` and `Resource: *` are in separate statements |
| `iam_trust_any_principal` | GENERATED | IAM role | 1 | trust policy has `Principal: *` |
| `iam_trust_aws_wildcard` | GENERATED | IAM role | 1 | trust policy has `Principal: { AWS: * }` |
| `iam_trust_service` | GENERATED | IAM role | 1 | trust policy names the EC2 service principal |
| `iam_wildcard` | GENERATED | IAM policy, IAM role | 2 | no target AWS rule resource |
| `iam_wildcard_action_list` | GENERATED | IAM policy | 1 | `Allow` with `Action: ["*"]` and `Resource: *` |
| `kms_rotation_off` | GENERATED | KMS key | 1 | key rotation is `false` |
| `kms_rotation_on` | GENERATED | KMS key | 1 | key rotation is `true` |
| `rds_defaults` | GENERATED | RDS instance | 1 | `publicly_accessible=false`; `storage_encrypted` and `deletion_protection` are `null` |
| `rds_insecure` | GENERATED | RDS instance | 1 | public, unencrypted, no deletion protection |
| `rds_secure` | GENERATED | RDS instance | 1 | private, encrypted, deletion protection enabled |
| `rds_replace` | DERIVED | RDS instance | 1 | replacement derived from `rds_insecure` |
| `s3_destroy` | DERIVED | S3 bucket, public-access block, bucket policy | 3 | deletion derived from `s3_public` |
| `s3_pab_partial` | GENERATED | S3 bucket, public-access block | 2 | `block_public_policy=false`, `restrict_public_buckets=true` |
| `s3_policy_allow_conditioned` | GENERATED | S3 bucket policy | 1 | wildcard-principal allow guarded by an `aws:SourceVpce` condition |
| `s3_policy_aws_wildcard` | GENERATED | S3 bucket policy | 1 | allow with `Principal: { AWS: * }`, no condition |
| `s3_policy_deny_tls` | GENERATED | S3 bucket policy | 1 | `Deny` wildcard-principal statement plus a scoped allow |
| `s3_policy_restricted` | GENERATED | S3 bucket policy | 1 | allow scoped to a fixed AWS principal |
| `s3_policy_unknown_arn` | GENERATED | S3 bucket and policy | 2 | policy path is unknown until apply because it references the new bucket ARN; reports AWS-S3-002 as not evaluated |
| `s3_private` | GENERATED | S3 public-access block | 1 | all four block-public-access settings are `true` |
| `s3_public` | GENERATED | S3 bucket, public-access block, bucket policy | 3 | no target AWS rule resource |
| `sg_all_traffic_world` | GENERATED | security group | 1 | public protocol `-1` |
| `sg_clean` | GENERATED | security group | 1 | internal HTTPS only |
| `sg_ingress_rule_all_world` | GENERATED | security group ingress rule | 1 | public protocol `-1` |
| `sg_ingress_rule_clean` | GENERATED | security group ingress rule | 1 | internal TCP/443 only |
| `sg_ingress_rule_range_21_22` | GENERATED | security group ingress rule | 1 | TCP ports `21-22` from `0.0.0.0/0` |
| `sg_ingress_rule_range_world` | GENERATED | security group ingress rule | 1 | TCP ports `0-65535` from `0.0.0.0/0` |
| `sg_ingress_rule_rdp_world` | GENERATED | security group ingress rule | 1 | TCP port 3389 from `0.0.0.0/0` |
| `sg_ingress_rule_ssh_ipv6` | GENERATED | security group ingress rule | 1 | TCP port 22 from `::/0` |
| `sg_ingress_rule_ssh_world` | GENERATED | security group ingress rule | 1 | TCP port 22 from `0.0.0.0/0` |
| `sg_ingress_rule_udp_22` | GENERATED | security group ingress rule | 1 | UDP port 22 from `0.0.0.0/0` |
| `sg_ingress_unknown_cidr` | GENERATED | Elastic IP, security group | 2 | ingress CIDR depends on the new Elastic IP; AWS-SG-001 is not evaluated |
| `sg_no_inline_ingress` | GENERATED | security group | 1 | provider marks ingress unknown; one grouped not-evaluated line covers AWS-SG-001 through AWS-SG-004 |
| `sg_open_range_world` | GENERATED | security group | 1 | public TCP ingress on ports `0-65535` |
| `sg_open_rdp_world` | GENERATED | security group | 1 | public RDP on port 3389 |
| `sg_open_ssh_ipv6` | GENERATED | security group | 1 | public IPv6 SSH on port 22 |
| `sg_open_ssh_world` | GENERATED | security group | 1 | public SSH on port 22 |
| `sg_ssh_internal` | GENERATED | security group | 1 | public port 80 and internal SSH are separate ingress elements |

`Observed behavior` records plan attributes, not an AWS security claim. `rds_defaults` shows the provider values observed when the three security attributes are omitted: only explicit, known plan values can satisfy a built-in rule; `null` does not match `value: false`. Unknown required paths are reported using their nearest unknown ancestor without guessing attribute values; text output groups paths and rule IDs once per resource, while JSON keeps one entry per resource/rule pair. `s3_policy_unknown_arn` confirms that AWS-S3-002 is reported as not evaluated rather than guessed when its policy path is unknown. `rds_replace` is derived from `rds_insecure` by changing its resource action to replacement. `s3_destroy` is derived from `s3_public` by changing each resource action to deletion. Derived plans have no Terraform configuration or state.
