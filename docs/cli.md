# CLI Reference

## Synopsis

```
terraspin [flags] <plan.json>
terraspin serve [flags]
terraspin diff <state-a> <state-b> [flags]
terraspin version
```

## Analyze command (default)

Reads a terraform plan JSON from a file or stdin and produces risk analysis.

```
terraspin [flags] <plan.json>
terraform plan -json | terraspin [flags]
```

### Flags

| Flag             | Default  | Description                                                 |
| ---------------- | -------- | ----------------------------------------------------------- |
| `--format`       | `text`   | Output format: `text`, `json`, `markdown`                   |
| `--fail-on`      | _(none)_ | Exit 1 if risk >= tier: `critical`, `high`, `medium`, `low` |
| `--no-ai`        | `false`  | Rule-based only, skip LLM call                              |
| `--llm`          | `claude` | LLM provider: `bedrock`, `claude`, `openai`, `ollama`    |
| `--model`        | _(none)_ | Model name (provider default if empty)                      |
| `--ollama-host`  | `http://localhost:11434` | Ollama host URL                                |
| `-v`             | `false`  | Show low-risk changes and complete dependent lists          |
| `--config`       | `.terraspin.yml` | Path to config file                                  |
| `--post-comment` | `false`  | Post analysis as a Markdown GitHub PR / GitLab MR comment  |

### Text output

Text is the default format. Its report places the overall tier and score, action counts, and impact summary beside the risk illustration, then lists changed resources, findings, dependents, and next steps. Lines wrap at 78 columns without splitting words or resource addresses; an individual long word or address can exceed that width. When a resource address leaves too little room, its tier and score move to the next line.

`-v` shows low-risk changes (normally summarized as a count) and the complete direct and transitive dependent lists (normally capped). Text output uses ANSI colors only when writing to an interactive terminal. Color is disabled for redirected output, `TERM=dumb`, and PR/MR comments; setting `NO_COLOR` to any non-empty value also disables it. JSON and Markdown output are not colorized.

`--post-comment` always sends a Markdown-formatted report, regardless of `--format`; `--format` controls stdout only. GitHub comments retain the Terraspin marker and collapsible details section.

### Policy findings

Matching policy rules are shown after the risk summary in text output, in a `Policy Findings` table in Markdown, and in the JSON `findings` array. Each finding includes its severity, rule ID, resource address, message, optional remediation, and source (`builtin` or `custom`). JSON always includes `findings`, using `[]` when nothing matches.

A rule that cannot be evaluated because a required `after_unknown` path is unknown is listed under `Not evaluated` in text and Markdown, and in JSON's always-present `unevaluated_rules` array. It is reported only when the resource type, action, and workspace match, no finding was produced, and no known condition rules out a match. Each JSON entry has one `rule_id`, one `address`, and a unique, sorted `paths` array; paths name the nearest unknown ancestor and no attribute values are included. Text, Markdown, and MCP output group unknown paths and rule IDs into one line per resource. For list-member (`contains`) checks, a known matching element rules out an unevaluated result even when another element is unknown. `analyze_plan` and `get_risk_summary` MCP tools include all findings and unevaluated rules; `explain_change` includes those for its selected resource. Empty text and Markdown output omit the section.

### Exit codes

| Code | Meaning                             |
| ---- | ----------------------------------- |
| 0    | Success                             |
| 1    | `--fail-on` threshold exceeded      |
| 2    | Input or parsing error              |
| 3    | MCP server error                    |

## Serve command (MCP server)

Runs Terraspin as a [Model Context Protocol](https://modelcontextprotocol.io) server for AI coding assistants (Claude Code, Copilot, Cursor).

```
terraspin serve [flags]
```

### Flags

| Flag          | Default     | Description                       |
| ------------- | ----------- | --------------------------------- |
| `--transport` | `stdio`     | MCP transport: `stdio` or `sse`  |
| `--port`      | `8080`      | SSE port                          |
| `--host`      | `localhost` | SSE host                          |

### Tools exposed

| Tool                 | Description                            |
| -------------------- | -------------------------------------- |
| `analyze_plan`       | Full plan analysis with risk scoring   |
| `get_blast_radius`   | Dependency graph for a resource        |
| `explain_change`     | Plain-English explanation of a change  |
| `get_risk_summary`   | Compact risk tier summary              |
| `suggest_rollback`   | Rollback steps for the current plan    |

### Claude Code config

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

## Diff command

Compares two terraform plan JSON files (different environments, states, or runs).

```
terraspin diff <plan_a.json> <plan_b.json> [flags]
```

### Flags

| Flag             | Default     | Description                                        |
| ---------------- | ----------- | -------------------------------------------------- |
| `--format`       | `text`      | Output format: `text`, `json`, `markdown`          |
| `--no-ai`        | `false`     | Rule-based only, skip LLM call                     |
| `--llm`          | `claude`    | LLM provider for drift narrative                   |
| `--model`        | _(none)_    | Model name                                         |
| `--ollama-host`  | `http://localhost:11434` | Ollama host URL                       |
| `--label-a`      | `plan-a`    | Label for the first plan                           |
| `--label-b`      | `plan-b`    | Label for the second plan                          |

### Example

```bash
terraspin diff prod-plan.json staging-plan.json --label-a prod --label-b staging
```

> A standalone GitHub Action is not currently published. In GitHub Actions, install or build the CLI and invoke `terraspin` directly.
