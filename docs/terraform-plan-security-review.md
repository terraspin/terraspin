# How to review a Terraform plan for AWS security risks before apply

This guide shows how to use Terraspin v0.4.0 to review a `terraform show -json` plan for AWS security risks before `terraform apply`.

Last verified: 2026-12-30, Terraspin v0.4.0.

Every command below was run against the plan fixtures in this repository (`testdata/aws/` and `testdata/plan_blast_fanout.json`).

## What does Terraspin check?

Terraspin reads one input, a `terraform show -json` plan document, and reports a deterministic 0-100 risk score per change, an overall risk tier, and policy findings from 19 built-in AWS rules plus any custom rules in `.terraspin.yml`. The built-in rules cover security groups, S3, IAM, RDS, EBS, KMS, and EKS; the full catalog with remediations and known limitations is in [Built-in AWS rules](aws-rules.md).

```bash
git clone https://github.com/terraspin/terraspin
cd terraspin
terraspin --no-ai testdata/aws/sg_open_ssh_world/plan.json
```

The fixture plan opens SSH (port 22) to `0.0.0.0/0`. Terraspin scores it CRITICAL and reports the matching rule:

```text
        ▄▄▄▄▄▄▄▄▄▄▄▄
     ▄██▀▀▀      ▀▀▀██▄▄      CRITICAL  85/100   Out of control.
   ▄██▀  ▄██▀▀▀███▄  ▀███     █████████████████████████████████████░░░░░░░
   ███  ▀██▄▄▄▄  ███   ██
    ▀██▄  ▀▀▀▀  ▄██▀  ▄██     1 create
      ▀▀▀██████▀▀▀  ▄██▀      1 policy finding
        ▄▄▄▄▄▄▄▄▄█▀▀▀

  create   aws_security_group.open_ssh_world                       critical 85
           critical SSH is open to the internet.
                    fix: Restrict SSH access to trusted CIDR ranges.
                    AWS-SG-001

  next: fix the finding above and plan again
```

`--no-ai` guarantees a rule-based run: no LLM request is made. It does not disable configured Slack notifications or `--post-comment`; without either integration active, the command makes no network requests. Output is available as text, JSON, or Markdown with `--format`.

## How do I produce the plan JSON Terraspin reads?

Generate the plan and export it with `terraform show -json`; the file and stdin are both accepted. (`terraform plan -json` prints UI events, not the plan document Terraspin parses.)

```bash
terraform plan -out=plan.tfplan
terraform show -json plan.tfplan > plan.json
terraspin --no-ai plan.json
```

## How do I fail CI on a high-risk plan?

Pass `--fail-on` with the lowest tier you accept; Terraspin exits with code 1 when the overall risk meets or exceeds it. Set the same threshold in `.terraspin.yml` under `risk.fail_on` so the gate survives local runs (the flag overrides the config).

```bash
terraspin --no-ai --fail-on high testdata/aws/sg_open_ssh_world/plan.json
```

This fixture exits 1 and prints `FAIL: plan risk critical meets --fail-on=high threshold`. A plan without high-risk findings passes:

```bash
terraspin --no-ai --fail-on high testdata/aws/sg_clean/plan.json
```

Exit codes: `0` success, `1` `--fail-on` threshold exceeded, `2` input or parsing error, `3` MCP server error. To leave the analysis on a pull request, add `--post-comment`, which sends the complete Markdown-formatted report as a GitHub PR or GitLab MR comment using the standard CI token environment variables (`GITHUB_TOKEN`, or `GITLAB_TOKEN`/`CI_JOB_TOKEN`). The comment is always Markdown, regardless of `--format`; stdout still follows the selected format. See the [CLI Reference](cli.md#analyze-command-default).

## How do I add my own rule?

Add a `rules` entry to `.terraspin.yml` in the Terraform workspace. A matching custom rule escalates the resource to the rule's severity; it never downgrades.

```yaml
rules:
  - id: no-public-rds
    severity: critical
    description: Database must not be publicly accessible
    remediation: Set publicly_accessible to false
    match:
      resource_type_pattern: "*_db_instance"
      attribute_path: publicly_accessible
      value: true
```

```bash
cd <terraform-workspace>   # the directory that contains .terraspin.yml
terraspin --no-ai path/to/plan.json
```

With the file above in the working directory, `testdata/aws/rds_insecure/plan.json` reports `[CRITICAL] no-public-rds` next to the built-in RDS findings. Rule paths support dot-separated attributes, literal list indexes, and one `[*]` wildcard; regular expressions are not supported. Built-in rules can be disabled by ID with `disable_rules`; see [Configuration](configuration.md).

## How do I see what a change could break?

Blast radius counts resources whose root-module expression references depend on a changed resource, and lists them in the output. It excludes `module.*` references, data sources, and `depends_on` relationships, so treat it as an aid to review, not a complete dependency graph.

```bash
terraspin --no-ai testdata/plan_blast_fanout.json
```

In this fixture, the header reports 11 unique dependents across deleted resources. The `aws_db_instance.primary` row lists six direct dependents with `affects` and three transitive dependents with `then`.

## How do I let an AI assistant analyze plans?

Run the MCP server and register it in the assistant. It exposes five tools: `analyze_plan`, `get_blast_radius`, `explain_change`, `get_risk_summary`, and `suggest_rollback`.

```bash
terraspin serve
```

Claude Code configuration (see [CLI Reference](cli.md)):

```json
{
  "mcpServers": {
    "terraspin": {
      "command": "terraspin",
      "args": ["serve"]
    }
  }
}
```

The default transport is stdio, which opens no TCP listener. SSE is available with `--transport sse` and binds `localhost:8080` by default; it has no authentication, and the [Security Model](security.md) recommends stdio.

## What does it not check?

The built-in rules inspect plan values only; they do not query AWS and do not read Terraform source. Missing and `null` values do not match explicit expectations. Unknown required paths are reported as `Not evaluated` when the known conditions still allow a rule to match. IAM and S3 policy rules parse JSON and correlate configured fields within one statement, but do not evaluate `Condition`; `NotAction`, `NotResource`, and `NotPrincipal` are also outside their scope. [Built-in AWS rules](aws-rules.md) documents these limitations. Values Terraform does not mark sensitive can remain visible in `diff` output, and LLM prompts include resource addresses; see the [Security Model](security.md) for the verified boundaries.
