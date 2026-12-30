# Configuration

Create `.terraspin.yml` in your Terraform workspace. All sections are optional.

## Full reference

```yaml
version: 1

llm:
  provider: claude          # bedrock | claude | openai | ollama
  model: claude-sonnet-4-6  # provider model (required for bedrock unless --model is set)
  timeout: 30s              # timeout per provider attempt
  max_retries: 2            # additional retry attempts
  fallback_to_rules: true   # use rules after an LLM error

risk:
  fail_on: high             # exit code 1 if risk >= critical|high|medium|low

builtin_rules: true         # enable the embedded rules (default)
disable_rules: [AWS-SG-001] # disable selected embedded rule IDs

rules:
  - id: no-public-rds
    severity: critical
    description: "Database must not be publicly accessible"
    remediation: "Set publicly_accessible to false"
    match:
      resource_type_pattern: "*_db_instance"
      attribute_path: "publicly_accessible"
      value: true

  - id: prod-deletion-gate
    severity: critical
    description: "Deletions in production require manual approval"
    match:
      action: delete
      workspace_pattern: "prod-*"

slack:
  webhook_url_env: SLACK_WEBHOOK_URL
  notify_on: [critical, high]
```

## Analyze LLM behavior

| Situation | LLM request | Result |
| --- | --- | --- |
| No `.terraspin.yml` file | No | Rule-based narrative |
| Config file without `llm` | Yes, using documented defaults | LLM narrative when the provider succeeds; rule-based fallback on error |
| Config file with `llm` | Yes | Uses its `provider` value |
| `--llm` flag | Yes | Enables and selects the flag's provider, even without a config file |
| API key without config file or `--llm` | No | Rule-based narrative |
| `--llm` without an API key | No | Fails fast; fallback follows `fallback_to_rules`. |

The default config-file provider is `claude`. The `--model` flag is applied to the provider request; `llm.model` is used only when explicitly written in the config file. Claude and OpenAI require a non-empty API-key environment variable even when a gateway/proxy endpoint is configured. For an unauthenticated gateway/proxy, set the required variable to a non-secret placeholder value.

Bedrock has no model default: set `--model` or `llm.model` explicitly because model availability depends on the AWS account and region. It uses the AWS SDK default credential chain (environment variables, shared configuration and credentials files, IAM Identity Center, or role credentials) and its configured region (`AWS_REGION`, `AWS_DEFAULT_REGION`, or the selected profile). It does not use a static Terraspin API key. For local endpoint testing, set `AWS_ENDPOINT_URL_BEDROCK_RUNTIME`.

```yaml
llm:
  provider: bedrock
  model: us.anthropic.claude-3-5-sonnet-20240620-v1:0
  timeout: 30s
  max_retries: 2
  fallback_to_rules: true
```

### LLM config fields

| Field | Config default | Runtime status |
| --- | --- | --- |
| `provider` | `claude` | Applied when an `llm` block exists; valid values are `bedrock`, `claude`, `openai`, and `ollama`. |
| `model` | `claude-sonnet-4-6` | Applied only when explicitly written; `--model` takes precedence. Bedrock requires an explicit value and has no provider default. |
| `timeout` | `30s` | Applied per attempt; invalid Go durations fail config loading. |
| `max_retries` | `2` | Applied as additional attempts for network, timeout, HTTP 429, and 5xx errors. |
| `fallback_to_rules` | `true` | Applied: true falls back after warning; false exits with code 2. |

Retries use capped exponential backoff with jitter and honor `Retry-After` up to 10 seconds. The conservative maximum request time is `(max_retries + 1) × timeout + total retry waits`; using the 10-second wait cap per retry, the defaults are `(2 + 1) × 30s + 2 × 10s = 110s`. A request that succeeds earlier stops retrying sooner.

`terraspin diff` loads `.terraspin.yml` and uses its `llm` settings; `--llm` and `--model` override the configured provider and model. It only requests Claude or OpenAI when the matching API key is non-empty. Bedrock requires an explicit model plus AWS region and credentials.

## Data sent to LLM providers

Claude and OpenAI requests include a static system prompt plus the following plan-derived fields in their user prompt. Bedrock sends the same system prompt as a system text block and the user prompt as one user message. Ollama sends only the user prompt (no system field). They do not include raw `Before` or `After` attribute values today. This is observed behavior, not a long-term payload contract.

| Command | Plan-derived fields in the user prompt |
| --- | --- |
| Analyze | Overall risk tier and score; counts for critical/high/medium/low; per changed resource: address, tier, action, and affected-resource count when blast radius is nonzero. |
| Diff | Input labels; Terraform versions; added/removed/modified/unchanged summary; for each non-unchanged resource: address, type, status, and number of changed attributes. |

Values Terraform marks sensitive are redacted before analysis. Values not marked sensitive are not included in the current v0.1.x LLM prompt, but may still appear in local `diff` output. Resource addresses are sent and can contain internal naming information; treat them as untrusted input because address-based prompt injection is not mitigated yet. See [Limitations](#limitations).

## Built-in rules

Built-in rules are active by default, including without a `.terraspin.yml` file. Set `builtin_rules: false` to disable every built-in rule, or list IDs in `disable_rules` to disable individual rules. Unknown IDs fail validation and the error lists available built-in IDs. A custom rule cannot reuse a built-in ID.

Built-in AWS rules cover security groups, S3, IAM, RDS, EBS, KMS, and EKS. Disable individual rules by ID while leaving the remaining embedded rules active:

```yaml
disable_rules:
  - AWS-SG-002
```

`disable_rules` IDs must exist in the embedded rule pack; unknown IDs fail validation. See [Built-in AWS rules](aws-rules.md) for each check, remediation, and limitation.

## Rules

Each rule has:

| Field | Required | Description |
| --- | --- | --- |
| `id` | yes | Unique rule identifier |
| `severity` | yes | `critical`, `high`, `medium`, or `low` |
| `description` | yes | Human-readable explanation |
| `remediation` | no | Suggested fix shown with a finding |
| `match` | yes | Conditions (at least one required) |

Match conditions:

| Condition | Example | Description |
| --- | --- | --- |
| `resource_type_pattern` | `*_db_instance` | Glob match against resource type |
| `attribute_path` | `publicly_accessible` | Attribute path to inspect |
| `value` | `true` | Value to match at `attribute_path` |
| `attribute_path_2` | `engine` | Optional second dot-separated path; evaluated with the first condition |
| `value_2` | `postgres` | Value to match at `attribute_path_2` |
| `contains_2` | `prod` | Required substring or list member at `attribute_path_2`; takes precedence over `value_2` |
| `contains` | `prod` | Required substring or list member at `attribute_path` |
| `port_range` | see below | Match an inclusive port range and allowed protocol; cannot be combined with `attribute_path_2` |
| `policy_statement` | see below | Parse policy JSON and match conditions within one statement; cannot be combined with attribute paths or `port_range` |
| `action` | `delete` | Match by change action |
| `workspace_pattern` | `prod-*` | Glob match against terraform workspace name |

If a rule matches, the resource's risk tier escalates to the rule's severity; it never downgrades.

### Policy statements

`policy_statement` parses the JSON string at `path` and checks each `Statement` object (or each object in a `Statement` list) separately. Every configured condition must match the same statement. `effect` is required and must be `Allow` or `Deny`. At least one of `principals`, `action`, or `resource` is required. The path must be valid and cannot contain `[*]`; `policy_statement` cannot be combined with `attribute_path`, `attribute_path_2`, or `port_range`.

`principals` accepts only `"*"` (the statement's `Principal` is exactly `"*"`) and `"AWS:*"` (the statement's `Principal.AWS` contains exactly `"*"`). `Statement` can be an object or list; `Action`, `Resource`, and `Principal.AWS` can be a string or list. `action: "*"` matches an action value of `"*"` or `"*:*"`; `resource: "*"` matches only `"*"`. Other configured action/resource values match exactly.

Policy `Condition` blocks do not suppress a match. `NotAction`, `NotResource`, and `NotPrincipal` are not considered. Missing, null, empty, or malformed policy values do not match; unknown policy values are reported under `Not evaluated` when the known conditions still allow a match. For a deleted resource the rule reads the `before` value.

```yaml
match:
  resource_type_pattern: aws_iam_*policy
  policy_statement:
    path: policy
    effect: Allow
    action: "*"
    resource: "*"
```

### Attribute paths

Paths use dot-separated segments containing letters, digits, `_`, or `-`. A segment may end in a zero-based list index (`[0]`) or a list wildcard (`[*]`). A path can contain at most one wildcard.

A condition matches when any resolved value matches. `contains` and `contains_2` are substring checks for strings and exact string-membership checks for lists.

```yaml
match:
  attribute_path: tags.environment
  value: production
  attribute_path_2: tags.owner
  contains_2: platform
```

```yaml
rules:
  - id: public-ingress
    severity: critical
    description: Public ingress needs review
    match:
      resource_type_pattern: aws_security_group
      attribute_path: ingress[*].cidr_blocks
      contains: 0.0.0.0/0
```

Regex paths are not supported.

### Port ranges

`port_range` matches when the configured port is between `from` and `to` (inclusive) and the resource protocol is listed. Port values must be 0-65535; `protocols` must not be empty or contain `-1`. The `from`, `to`, and `protocol` fields must be valid, non-empty paths that either all omit `[*]` or all use the same wildcard prefix. If `attribute_path` is set, it must use the same wildcard form and prefix. Protocol numbers `6` and `17` are treated as `tcp` and `udp`; protocol `-1` never matches. Missing, null, empty, and unknown values do not match.

```yaml
match:
  resource_type_pattern: aws_security_group
  attribute_path: ingress[*].cidr_blocks
  contains: 0.0.0.0/0
  port_range:
    from: ingress[*].from_port
    to: ingress[*].to_port
    protocol: ingress[*].protocol
    port: 22
    protocols: [tcp]
```

For example, this custom rule checks public Lightsail SSH. All paths use the same `port_info[*]` element, so a public CIDR on a different port entry does not match:

```yaml
rules:
  - id: lightsail-public-ssh
    severity: critical
    description: Lightsail SSH is open to the internet.
    remediation: Restrict cidrs to trusted IP ranges.
    match:
      resource_type_pattern: aws_lightsail_instance_public_ports
      attribute_path: port_info[*].cidrs
      contains: 0.0.0.0/0
      port_range:
        from: port_info[*].from_port
        to: port_info[*].to_port
        protocol: port_info[*].protocol
        port: 22
        protocols: [tcp]
```

The narrower `from_port == 22` form (using `attribute_path_2` and `value_2: 22`) matches only ranges that start at port 22, so it misses a range such as `0-65535`. `port_range` matches any range containing TCP/22, including `0-65535`.

### Wildcard correlation

Wildcard paths in `attribute_path` and `port_range` must share the same prefix before `[*]`, so all port-range conditions match the same list element. The `port_range` condition cannot be combined with `attribute_path_2`. For legacy `attribute_path` and `attribute_path_2`, different wildcard prefixes, or a wildcard on only one path, are evaluated independently.

```yaml
rules:
  - id: sg-ssh-open-to-world
    severity: critical
    description: Public SSH ingress needs review
    match:
      resource_type_pattern: aws_security_group
      attribute_path: ingress[*].cidr_blocks
      contains: 0.0.0.0/0
      attribute_path_2: ingress[*].from_port
      value_2: 22
```

This rule does not match an ingress list where port 22 and `0.0.0.0/0` occur in different elements. With `port_range`, the CIDR, port endpoints, and protocol likewise must belong to the same ingress element.

## Risk config

| Field | Description |
| --- | --- |
| `fail_on` | `critical`, `high`, `medium`, or `low`. Overridden by `--fail-on`. |

## Slack config

| Field | Description |
| --- | --- |
| `webhook_url_env` | Environment variable containing the webhook URL |
| `notify_on` | Risk tiers that trigger a notification |
| `channel` | Reserved; not used at runtime |

Notifications fire when `SLACK_WEBHOOK_URL` (or the custom environment variable) is set and the overall plan risk matches one of `notify_on`.

## Limitations

- Redaction covers only Terraform-marked sensitive values. Unmarked `user_data`, tags, ARNs, and account IDs remain visible in `diff`; a list containing a sensitive element is redacted as one attribute.
- LLM retries cover network, timeout, HTTP 429, and 5xx errors only; there is no rate-limit scheduler beyond retry backoff.
- Resource addresses are included in LLM prompts and may reveal internal names. Address-based prompt injection is not mitigated.
- Automated tests lock Claude CLI `analyze` and `diff` payloads against synthetic attribute values, including the system field; treat the documented v0.1.x field list as version-specific.
- Claude and OpenAI fail before sending a request when their required API key is absent. Bedrock fails before the invoke request when its model, AWS region, or AWS credentials are unavailable. Ollama does not require a key.
- Rule paths allow one `[*]` wildcard but no regex. Only paths with the same wildcard prefix correlate; other wildcard conditions remain independent.
- The built-in AWS policy set contains 19 rules across security groups, S3, IAM, RDS, EBS, KMS, and EKS; see [Built-in AWS rules](aws-rules.md).
