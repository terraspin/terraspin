# Built-in AWS rules

Terraspin evaluates these embedded rules by default. They inspect Terraform plan values only; they do not query AWS. A missing, `null`, or unknown value does not satisfy a rule that expects `false` or `true`.

| ID | Severity | Resource | What it checks | Why it matters | Remediation | Limitations |
| --- | --- | --- | --- | --- | --- | --- |
| AWS-SG-001 | critical | `aws_security_group` | An ingress element permits TCP/22 from `0.0.0.0/0`. | Public SSH increases exposure to brute-force and exploit attempts. | Restrict SSH access to trusted CIDR ranges. | IPv4 CIDRs only; source and port must be in the same ingress element. |
| AWS-SG-002 | critical | `aws_security_group` | An ingress element permits port 3389 from `0.0.0.0/0`. | Public RDP increases exposure to credential attacks and remote compromise. | Restrict RDP access to trusted CIDR ranges. | IPv4 CIDRs only; source and port must be in the same ingress element. |
| AWS-SG-003 | critical | `aws_security_group` | An ingress element permits protocol `-1` from `0.0.0.0/0`. | All-protocol ingress exposes every port and protocol. | Limit security group ingress to required protocols and trusted CIDR ranges. | IPv4 CIDRs only; source and protocol must be in the same ingress element. |
| AWS-SG-004 | critical | `aws_security_group` | An ingress element permits port 22 from `::/0`. | Public IPv6 SSH exposes the host to the internet. | Restrict SSH access to trusted IPv6 CIDR ranges. | IPv6 CIDRs only; source and port must be in the same ingress element. |
| AWS-SG-005 | critical | `aws_vpc_security_group_ingress_rule` | An ingress rule has `cidr_ipv4` `0.0.0.0/0` and `from_port` 22. | Public SSH exposes the host to the internet. | Restrict SSH to trusted IPv4 CIDR ranges. | Only `from_port` is checked, not `to_port` or `ip_protocol`. Does not cover `aws_security_group_rule`. |
| AWS-SG-006 | critical | `aws_vpc_security_group_ingress_rule` | An ingress rule has `cidr_ipv4` `0.0.0.0/0` and `from_port` 3389. | Public RDP exposes the host to the internet. | Restrict RDP to trusted IPv4 CIDR ranges. | Only `from_port` is checked, not `to_port` or `ip_protocol`. Does not cover `aws_security_group_rule`. |
| AWS-SG-007 | critical | `aws_vpc_security_group_ingress_rule` | Public IPv4 all-protocol rule. | All-protocol ingress exposes every port. | Limit ingress to required protocols and trusted IPv4 CIDR ranges. | Does not cover `aws_security_group_rule`. |
| AWS-SG-008 | critical | `aws_vpc_security_group_ingress_rule` | Public IPv6 SSH rule on port 22. | Public IPv6 SSH exposes the host to the internet. | Restrict SSH to trusted IPv6 CIDR ranges. | Does not cover `aws_security_group_rule`. |
| AWS-S3-001 | high | `aws_s3_bucket_public_access_block` | `block_public_policy` and `restrict_public_buckets` are both `false`. | Public bucket policies can expose data. | Enable block_public_policy and restrict_public_buckets. | Requires explicit known values; `block_public_acls` and `ignore_public_acls` are not checked. |
| AWS-S3-002 | high | `aws_s3_bucket_policy` | The compact policy JSON contains the substrings `"Principal":"*"` and `"Effect":"Allow"`. | A wildcard principal can expose bucket data. | Restrict the bucket policy principal. | JSON substring matching requires compact JSON; substrings are matched across the whole policy, not per statement. |
| AWS-IAM-001 | critical | `aws_iam_*policy` | The compact policy JSON contains the substrings `"Action":"*"` and `"Resource":"*"`. | Wildcard permissions bypass least privilege. | Scope IAM actions and resources. | JSON substring matching requires compact JSON; substrings are matched across the whole policy, not per statement, and the statement `Effect` is ignored; attachments do not match the glob. |
| AWS-IAM-002 | critical | `aws_iam_role` | Compact trust JSON permits every principal. | Any principal can assume the role. | Restrict trusted principals. | JSON substring matching requires compact JSON. |
| AWS-IAM-003 | critical | `aws_iam_role` | Compact trust JSON permits every AWS principal. | Any AWS principal can assume the role. | Restrict trusted AWS principals. | JSON substring matching requires compact JSON. |
| AWS-RDS-001 | high | `aws_db_instance` | `publicly_accessible` is `true`. | A public database endpoint increases network exposure. | Set `publicly_accessible` to `false` unless public database access is required. | Requires an explicit, known planned value. |
| AWS-RDS-002 | high | `aws_db_instance` | `storage_encrypted` is `false`. | Unencrypted storage increases data-at-rest risk. | Set `storage_encrypted` to `true` for the RDS instance. | Requires an explicit, known planned value. |
| AWS-RDS-003 | medium | `aws_db_instance` | `deletion_protection` is `false`. | A database can be deleted accidentally. | Set `deletion_protection` to `true` for the RDS instance. | Requires an explicit, known planned value. |
| AWS-EBS-001 | medium | `aws_ebs_volume` | `encrypted` is `false`. | Unencrypted volumes increase data-at-rest risk. | Set `encrypted` to `true` for the EBS volume. | Requires an explicit, known planned value. |
| AWS-KMS-001 | medium | `aws_kms_key` | `enable_key_rotation` is `false`. | Long-lived key material increases rotation risk. | Set `enable_key_rotation` to `true` for the KMS key. | Requires an explicit, known planned value. |
| AWS-EKS-001 | high | `aws_eks_cluster` | `vpc_config[0]` enables public access and permits `0.0.0.0/0`. | An unrestricted Kubernetes API endpoint increases control-plane exposure. | Restrict `public_access_cidrs` or disable `endpoint_public_access`. | Checks the first VPC config block and requires explicit, known values. |

## Known limitations

- Missing, `null`, and unknown attributes do not match explicit expected values.
- IAM and S3 policy checks use compact JSON substrings; non-compact JSON can evade detection.
- `s3_policy_deny_tls`: AWS-S3-002 triggers because the `Deny` statement contains `"Principal":"*"` and a separate scoped `Allow` statement contains `"Effect":"Allow"`; policy-wide substring matching does not correlate fields by statement.
- `s3_policy_allow_conditioned`: a wildcard-principal allow guarded by a `Condition` still triggers AWS-S3-002 because conditions are not inspected.
- `iam_deny_all`: an IAM policy whose only statement is `Deny` with `Action` `*` and `Resource` `*` still triggers AWS-IAM-001 because the statement `Effect` is ignored.
- `iam_split_statements`: `Action` `*` in one statement and `Resource` `*` in another still trigger AWS-IAM-001 because substrings are matched across the whole policy JSON.
- `s3_pab_partial`: `block_public_policy=false` with `restrict_public_buckets=true` does not trigger AWS-S3-001 because the rule requires both flags to be `false`.
- `s3_policy_aws_wildcard`: `Principal: { AWS: "*" }` does not trigger AWS-S3-002 because its encoded JSON is an object, not the literal `"Principal":"*"` substring.
- `iam_wildcard_action_list`: `Action: ["*"]` does not trigger AWS-IAM-001 because the rule searches for the literal `"Action":"*"` substring.
- `sg_ingress_rule_udp_22`: UDP port 22 from `0.0.0.0/0` triggers AWS-SG-005 because only `from_port` is checked, not `ip_protocol` or `to_port`.
- `sg_ingress_rule_range_world`: TCP ports `0-65535` from `0.0.0.0/0` trigger no rule because AWS-SG-007 only matches `ip_protocol` `-1`, while AWS-SG-005 and AWS-SG-006 require exact `from_port` values 22 and 3389.
- `sg_ingress_rule_range_21_22`: TCP ports `21-22` from `0.0.0.0/0` do not trigger AWS-SG-005 because it checks `from_port` for exact equality with 22, not whether the range includes port 22.
- `aws_security_group_rule` is not covered because ingress and egress need a third distinguishing condition.
- A rule has at most two conditions.

Disable a single rule with `disable_rules`, or disable all embedded rules with `builtin_rules: false`; see [Configuration](configuration.md#built-in-rules).
