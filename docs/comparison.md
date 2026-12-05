# Terraspin compared with other Terraform security tools

This page compares Terraspin v0.3.0 with Checkov, Trivy, tfsec, and OPA/Conftest. Each claim about another tool cites official documentation or repository metadata reviewed on 2026-12-05; sources are listed below the table. Cells marked "not covered" mean the sources reviewed on that date do not document the feature; they do not prove the feature is absent.

| | Terraspin v0.3.0 | Checkov | Trivy | tfsec | OPA/Conftest |
| --- | --- | --- | --- | --- | --- |
| Input | A `terraform show -json` plan document, from a file or stdin | Terraform source and Terraform plan JSON (`checkov -f tfplan.json`), plus CloudFormation, Kubernetes, Helm, ARM templates, Serverless, and AWS CDK | IaC directories (Terraform HCL, Dockerfile, Kubernetes, CloudFormation, and more), Terraform plan snapshots (`trivy config tfplan`), and Terraform plan JSON (`trivy config tfplan.json`) | Terraform source, analyzed statically | Any structured configuration data you write Rego tests against; Conftest parses HCL and other formats |
| Built-in Terraform security policies | 19 AWS rules: security groups, S3, IAM, RDS, EBS, KMS, EKS | Built-in policies across many clouds; the homepage reports hundreds of supported resource types | Built-in checks for Terraform, Docker, Kubernetes, CloudFormation, and more | Hundreds of built-in rules across AWS, Azure, GCP, and more providers | None built in; the policies are the Rego you write |
| Custom policies | YAML entries in `.terraspin.yml` (type globs, attribute paths, one `[*]` wildcard, no regex) | Python and YAML policies | Rego custom checks (`--config-check`) | JSON or YAML check files in `.tfsec/` | Rego |
| Risk output | Deterministic 0-100 score per change plus an overall tier (critical, high, medium, low) | Per-check pass/fail results with severity | Findings with severities such as LOW, MEDIUM, HIGH, CRITICAL | Findings with severities | Whatever the Rego tests return |
| Blast radius per plan | Per-resource affected-resource counts from root-module expression references | Not covered | Not covered | Not covered | Not covered |
| Diff two plans | Built-in `terraspin diff` command (added, removed, modified resources) | Not covered | Not covered | Not covered | Not covered |
| MCP server | Built-in `terraspin serve` (stdio or SSE) exposing five tools that read plan JSON: `analyze_plan`, `get_blast_radius`, `explain_change`, `get_risk_summary`, `suggest_rollback` | No first-party MCP server found in the sources reviewed; third-party wrappers exist (AWS Labs' terraform-mcp-server, deprecated by AWS Labs in favor of HashiCorp's official Terraform MCP server) | First-party plugin (`trivy plugin install mcp`); stdio, streamable HTTP, and SSE transports; filesystem, container image, and remote repository scans; the README does not document Terraform plan or plan JSON files as an input | No first-party MCP server found in the sources reviewed | No first-party MCP server found in the Conftest repository or OPA documentation; the OPA ecosystem lists a community OPA MCP project |
| Optional LLM narrative | Opt-in per run; the prompt carries plan summary metadata, not attribute values | A merged 2023 change added an `--openai-api-key` flag to enhance failed findings with OpenAI guidance; the current CLI reference does not list the flag | Not covered | Not covered | Not covered |

## About tfsec

tfsec's README contains a "tfsec to Trivy Migration" section that states: "tfsec will continue to remain available for the time being, although our engineering attention will be directed at Trivy going forward." The repository description is "Tfsec is now part of Trivy", and the GitHub API reported the repository as not archived on 2026-12-05. Aqua publishes a tfsec-to-Trivy migration guide.

## What the sources searched on 2026-12-05 document for Terraspin and not for the others

For each candidate differentiator, official documentation and repositories of Checkov and Trivy were searched on 2026-12-05:

- **Per-change 0-100 risk score.** Not found in Checkov or Trivy documentation; both report findings with per-check severities instead.
- **Blast radius per plan.** Not found in Checkov or Trivy documentation. Checkov's graph policies relate resources to each other, but no per-plan affected-resource report was found in the sources searched.
- **Built-in two-plan `diff` command.** Not found in Checkov or Trivy documentation.
- **MCP server.** Removed from this list: Trivy documents a first-party MCP plugin, so MCP support is not unique to Terraspin.
- **Optional LLM narrative.** Removed from this list: Checkov merged an OpenAI integration in 2023 that enhances failed findings, although the current CLI reference does not list its flag.

These are statements about the sources searched on 2026-12-05, not claims that no other tool could provide the features.

## When another tool is a better fit

- **Broader policy coverage across clouds and frameworks.** Checkov and Trivy ship built-in policies for many clouds and IaC frameworks; Terraspin's built-in set is 19 AWS rules.
- **Full programming-language policy logic.** OPA/Conftest (Rego) and Checkov (Python) express policies in a general language; Terraspin's YAML rules are deliberately limited to type globs, attribute paths, and one `[*]` wildcard.
- **Scanning Terraform source before planning.** Checkov, Trivy, and tfsec read HCL; Terraspin requires the plan JSON produced by `terraform show -json`.
- **Existing tfsec users.** Aqua's migration guide points tfsec users to Trivy.

Terraspin fits when the review input is `terraform show -json` output, when a per-change 0-100 score and blast radius should accompany policy findings, when AI assistants should analyze Terraform plan JSON through an MCP server, when two plans need diffing, or when an opt-in LLM narrative is wanted.

## Sources

All sources accessed on 2026-12-05.

Checkov:

- https://www.checkov.io/ (homepage: supported frameworks, hundreds of resource types, Python and YAML policies, CI/CD integration)
- https://www.checkov.io/7.Scan%20Examples/Terraform%20Plan%20Scanning.html (Terraform plan JSON scanning with `checkov -f tfplan.json`)
- https://www.checkov.io/2.Basics/CLI%20Command%20Reference.html (CLI flags; the `--openai-api-key` flag is not listed)
- https://github.com/bridgecrewio/checkov/pull/4782 (merged OpenAI integration for enhanced finding guidance)
- https://api.github.com/repos/bridgecrewio/checkov (repository metadata)

Trivy:

- https://aquasecurity.github.io/trivy/latest/docs/scanner/misconfiguration/ (built-in checks, `trivy config`, severity output)
- https://aquasecurity.github.io/trivy/latest/docs/coverage/iac/terraform/ (Terraform plan snapshot and plan JSON support, `--tf-vars`, plan JSON limitations)
- https://aquasecurity.github.io/trivy/latest/docs/scanner/misconfiguration/custom/ (Rego custom checks)
- https://github.com/aquasecurity/trivy-mcp (first-party MCP plugin: transports, scan types)
- https://www.aquasec.com/blog/security-that-speaks-your-language-trivy-mcp-server/ (Trivy MCP server announcement)
- https://api.github.com/repos/aquasecurity/trivy (repository metadata)

tfsec:

- https://github.com/aquasecurity/tfsec (README: migration to Trivy, built-in rules, features)
- https://aquasecurity.github.io/tfsec/latest/guides/configuration/custom-checks/ (JSON and YAML custom checks)
- https://api.github.com/repos/aquasecurity/tfsec (repository metadata)

OPA/Conftest:

- https://www.openpolicyagent.org/docs/latest/ (general-purpose policy engine, Rego, CNCF status)
- https://github.com/open-policy-agent/conftest (README: tests against structured configuration data)
- https://www.openpolicyagent.org/ecosystem/entry/opa-mcp (community OPA MCP project listed in the OPA ecosystem)

MCP server status (Checkov wrappers):

- https://github.com/awslabs/mcp/discussions/2615 (AWS Labs deprecation notice: terraform-mcp-server deprecated, replaced by HashiCorp's official server)
- https://github.com/awslabs/mcp/blob/main/docs/migration-terraform.md (migration guide from AWS Labs' terraform-mcp-server to HashiCorp's official Terraform MCP server)

Terraspin:

- This repository: README.md, docs/aws-rules.md, docs/architecture.md, docs/cli.md, docs/configuration.md, docs/security.md.
