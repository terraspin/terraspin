# 🌀 Terraspin

Terraspin analyzes `terraform show -json` output and reports a risk score, blast radius, and policy findings.

[![Release](https://img.shields.io/github/v/release/terraspin/terraspin)](https://github.com/terraspin/terraspin/releases)
[![CI](https://img.shields.io/github/actions/workflow/status/terraspin/terraspin/ci.yml?branch=main)](https://github.com/terraspin/terraspin/actions/workflows/ci.yml)
[![License](https://img.shields.io/github/license/terraspin/terraspin)](LICENSE)
[![Go version](https://img.shields.io/github/go-mod/go-version/terraspin/terraspin)](go.mod)

![Terraspin terminal demo showing the public SSH risk score, AWS-SG-001 finding, and suggested fix](docs/assets/demo.webp)

- **Reads plans, not code** — the only input is `terraform show -json` output.
- **Reports what matters** — a 0–100 risk score per change, blast radius, and 19 built-in AWS rules.
- **No AWS calls, no silent uploads** — nothing is sent anywhere unless you enable an LLM provider or CI/Slack output.

## Install

`brew install terraspin/tap/terraspin`

## Quick start

```bash
git clone https://github.com/terraspin/terraspin
cd terraspin
terraspin --no-ai testdata/aws/sg_open_ssh_world/plan.json
```

## Features

- **Risk scoring** — deterministic 0–100 score per resource and overall tier (`critical`, `high`, `medium`, `low`)
- **Blast radius analysis** — traverses Terraform root-module expression references
- **Optional AI narrative** — Claude, OpenAI, Bedrock, or local Ollama when configured or selected with `--llm`
- **Policy rules** — embedded AWS checks and organization-specific policies in `.terraspin.yml`
- **CI integration** — `--fail-on`, PR/MR comments, and Slack notifications
- **MCP server** — run as a Model Context Protocol server for AI coding assistants
- **Formats** — text, JSON, and Markdown
- **Sensitive value redaction** — values Terraform marks sensitive are redacted before LLM calls and in `diff` output

## Limitations

- Redaction covers only values Terraform marks sensitive. Unmarked `user_data`, tags, ARNs, and account IDs remain visible; a list containing a sensitive element is redacted as one attribute.
- Blast radius uses expression references from the Terraform root module. It excludes `module.*`, data-source, and `depends_on` relationships.
- LLM calls use `llm.timeout` per attempt and retry network, timeout, HTTP 429, and 5xx failures. With default settings, the worst-case wait is about 110 seconds; successful requests stop sooner.
- Custom rules support literal list indexes and one `[*]` wildcard, but not regular-expression matching.
- Built-in AWS rules inspect plan values only; missing and `null` values do not match explicit expectations, while unknown required paths can be reported as not evaluated.

Terraspin includes built-in AWS rules for security groups, S3, IAM, RDS, EBS, KMS, and EKS. They are active by default and can be disabled per rule in configuration. See [Built-in AWS rules](docs/aws-rules.md) for checks, remediations, and limits.

## Install

### Homebrew

```bash
brew install terraspin/tap/terraspin
```

### Go

```bash
go install github.com/terraspin/terraspin/cmd/terraspin@latest
```

→ [Full installation guide](docs/installation.md)

## Quick start

```bash
# Deterministic analysis; no LLM request.
terraspin --no-ai plan.json

# Explicitly enable Claude for this run.
ANTHROPIC_API_KEY="..." terraspin --llm claude plan.json
```

→ [Getting started](docs/getting-started.md)

## AWS

Terraspin evaluates built-in checks for AWS security groups, S3, IAM, RDS, EBS, KMS, and EKS. See [the AWS rule catalog](docs/aws-rules.md) for the checks, remediations, and limitations.

```bash
terraform plan -out=plan.tfplan
terraform show -json plan.tfplan > plan.json
terraspin --no-ai plan.json
```

A public SSH rule produces this text output:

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

Disable an individual built-in rule in `.terraspin.yml`:

```yaml
disable_rules: [AWS-SG-001]
```

For an AWS-hosted LLM narrative, use `--llm bedrock --model <model-id>` with your AWS credential chain. [Bedrock setup and rule configuration](docs/configuration.md#analyze-llm-behavior)

→ [AWS quickstart](docs/aws-quickstart.md) · [Fixture demo](docs/demo.md)

## Documentation

| Document                                       | Content                                            |
| ---------------------------------------------- | -------------------------------------------------- |
| [Getting Started](docs/getting-started.md)     | First analysis, common workflows                   |
| [Installation](docs/installation.md)           | Go install and binary releases                     |
| [Configuration](docs/configuration.md)         | `.terraspin.yml` reference, rules, LLM, Slack      |
| [CLI Reference](docs/cli.md)                   | Commands, flags, exit codes, MCP server            |
| [Architecture](docs/architecture.md)           | Pipeline, risk scoring, AI narrative, blast radius |
| [Project Structure](docs/project-structure.md) | Directory layout, package responsibilities         |
| [Development](docs/development.md)             | Build, test, lint, conventions                     |
| [Security](SECURITY.md) and [Security Model](docs/security.md) | Reporting policy and current security boundaries |
| [Contributing](docs/contributing.md)           | Setup, PR process, design principles               |
| [AWS plan security review](docs/terraform-plan-security-review.md) | How to review a Terraform plan for AWS security risks before apply: what Terraspin checks, failing CI on high risk, custom rules, blast radius, and the MCP server |
| [FAQ](docs/faq.md)                             | Short answers on risk scoring, CI gates, policy checks, the MCP server, LLM narratives, plan diffs, false positives, and sensitive-value redaction |
| [Comparison with other tools](docs/comparison.md) | A sourced comparison of Terraspin with Checkov, Trivy, tfsec, and OPA/Conftest |

## How it works

```text
plan.json → ParsePlan() → RedactSensitive() → ScorePlan() → EvaluateRules()
                                                      ↓
                                          AnalyzeBlastRadius()
                                                      ↓
                           optional buildLLMNarrative() → BuildAnalysisPrompt() → ai.Execute()
                                                      ↓
                                          FormatText/JSON/Markdown → output
```

→ [Architecture overview](docs/architecture.md)

## License

MIT — see [LICENSE](LICENSE).
