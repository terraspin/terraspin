# FAQ

Short answers to common questions about Terraspin v0.4.0. Details and limits live in the linked documents.

## Can Terraspin risk-score a Terraform plan?

Yes. It reads a `terraform show -json` plan document and computes a deterministic 0-100 score per changed resource plus an overall tier: critical (85 and above), high (60-84), medium (30-59), low (below 30). The action type sets a base score (create 10, update 20, delete 75, replace 90) and the resource type applies a multiplier. See [Architecture](architecture.md).

## What is blast radius?

For each changed resource, Terraspin counts other resources whose root-module expression references depend on it and lists them in the output. It excludes `module.*` references, data sources, and `depends_on` relationships, so a low count does not guarantee safety. See [Architecture](architecture.md) and the README limitations.

## How do I fail CI on a high-risk plan?

`terraspin --no-ai --fail-on high plan.json` exits with code 1 when the overall tier is high or critical. Exit codes are `0` (success), `1` (threshold exceeded), `2` (input or parsing error), and `3` (MCP server error). `risk.fail_on` in `.terraspin.yml` sets the same gate; the `--fail-on` flag overrides it. See [CLI Reference](cli.md).

## How does Terraspin detect open security groups?

Eight built-in rules (AWS-SG-001 through AWS-SG-008) flag public TCP/22, TCP or UDP/3389, and all-protocol ingress from `0.0.0.0/0` or `::/0` on `aws_security_group` and `aws_vpc_security_group_ingress_rule`. Port rules check whether the requested port falls within the configured range and match only the intended protocols. See [Built-in AWS rules](aws-rules.md).

## Which policy checks exist for RDS, S3, and IAM?

RDS: `publicly_accessible` (high), `storage_encrypted` (high), `deletion_protection` (medium). S3: public-access block flags and wildcard-principal bucket policies (both high). IAM: wildcard `Action`/`Resource` in policies and wildcard trust principals (critical). All 19 rules, each with its limitations, are in [Built-in AWS rules](aws-rules.md).

## Can Terraspin run as an MCP server for plan analysis?

Yes. `terraspin serve` exposes five tools (`analyze_plan`, `get_blast_radius`, `explain_change`, `get_risk_summary`, `suggest_rollback`) over stdio by default, or over SSE with `--transport sse` (default `localhost:8080`). The SSE transport has no authentication; the [Security Model](security.md) recommends stdio. See [CLI Reference](cli.md).

## Can an LLM explain a plan, and what data is sent?

An LLM narrative is optional and off by default: no request is made without an `llm` config block or the `--llm` flag, and `--no-ai` guarantees a rule-based run. The prompt contains summary metadata (overall tier and score, counts, per-resource address, tier, action, and affected-resource count), not raw `Before`/`After` attribute values. Values Terraform marks sensitive are redacted before any LLM call. The exact payload fields are listed in [Configuration](configuration.md).

## How do I diff two plans?

`terraspin diff plan-a.json plan-b.json --label-a prod --label-b staging` compares two plan documents and reports added, removed, and modified resources. An LLM drift narrative is requested only when an LLM is configured for the diff command. See [CLI Reference](cli.md).

## How do I write custom rules?

Add entries under `rules` in `.terraspin.yml` with an `id`, `severity`, `description`, and `match` conditions (resource type glob, attribute paths with one `[*]` wildcard or literal list indexes, substring or list-member matches, policy statements, change action, or workspace pattern). A match escalates the resource to the rule's severity and never downgrades. Regular-expression paths are not supported. See [Configuration](configuration.md).

## What if a rule needs a value that is unknown in the plan?

Terraspin does not guess. If the resource type, action, and workspace match, no finding was produced, and no known condition rules out a match, the rule appears under `Not evaluated` using the nearest unknown ancestor path. JSON has one entry per resource/rule pair with unique, sorted `paths`; text, Markdown, and MCP group the paths and rule IDs into one line per resource. For `contains` list checks, a known matching element rules out a report even if another element is unknown. Text and Markdown omit the section when empty, and no attribute values are included. See [CLI Reference](cli.md).

## Does Terraspin report false positives?

Yes, and the known cases are documented in [Built-in AWS rules](aws-rules.md). Policy checks match conditions within one statement, but do not evaluate `Condition`; a wildcard-principal `Allow` can still trigger AWS-S3-002 even when a condition restricts it. Disable rules your organization accepts by ID with `disable_rules`.

## What happens to sensitive values in a plan?

Values Terraform marks sensitive are redacted before LLM calls and in `diff` output. Values that are not marked sensitive can remain visible in local `diff` output, and resource addresses are included in LLM prompts. See the [Security Model](security.md) for the verified boundaries.

## What does Terraspin not check?

The built-in rules inspect plan values only; they do not query AWS and do not read Terraform source. Resource types without a built-in rule, such as `aws_lightsail_*`, receive only the action base score and resource-type multiplier unless a custom rule matches; a low score does not mean the configuration was checked. Missing and `null` values do not match rules that expect an explicit value; unknown required paths are reported as not evaluated when known conditions still permit a match. Blast radius is an aid to review, not a complete dependency graph. See [Built-in AWS rules](aws-rules.md), the README limitations, and the [Security Model](security.md).
