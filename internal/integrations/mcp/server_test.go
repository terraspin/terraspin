package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	server "github.com/mark3labs/mcp-go/server"
	"github.com/terraspin/terraspin/internal/analyzer"
)

func TestNewServerUsesProvidedVersion(t *testing.T) {
	response := NewServer("v0.4.0").HandleMessage(t.Context(), []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`))
	result, ok := response.(mcp.JSONRPCResponse)
	if !ok {
		t.Fatalf("response = %T, want JSONRPCResponse", response)
	}
	initialized, ok := result.Result.(mcp.InitializeResult)
	if !ok {
		t.Fatalf("result = %T, want InitializeResult", result.Result)
	}
	if initialized.ServerInfo.Version != "v0.4.0" {
		t.Fatalf("server version = %q, want v0.4.0", initialized.ServerInfo.Version)
	}
}

func TestPlanFromArgs_returnsErrorOnMissingPlanJSON(t *testing.T) {
	_, _, _, err := planFromArgs(map[string]any{})
	if err == nil {
		t.Fatal("expected error for missing plan_json")
	}
	if !strings.Contains(err.Error(), "plan_json") {
		t.Errorf("error = %v, should mention plan_json", err)
	}
}

func TestPlanFromArgs_returnsErrorOnInvalidJSON(t *testing.T) {
	_, _, _, err := planFromArgs(map[string]any{"plan_json": "not json"})
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestPlanFromArgs_parsesValidPlan(t *testing.T) {
	planJSON := `{
		"format_version": "1.2",
		"terraform_version": "1.7.2",
		"resource_changes": [
			{
				"address": "aws_s3_bucket.logs",
				"mode": "managed",
				"type": "aws_s3_bucket",
				"name": "logs",
				"provider_name": "aws",
				"change": {
					"actions": ["create"],
					"before": null,
					"after": {"bucket": "my-logs"}
				}
			}
		]
	}`
	ast, score, blast, err := planFromArgs(map[string]any{"plan_json": planJSON})
	if err != nil {
		t.Fatal(err)
	}
	if ast.TerraformVersion != "1.7.2" {
		t.Errorf("version = %q", ast.TerraformVersion)
	}
	if len(ast.Changes) != 1 {
		t.Errorf("changes = %d, want 1", len(ast.Changes))
	}
	if score == nil || score.Overall.Tier != analyzer.TierLow {
		t.Errorf("score = %+v", score)
	}
	if blast == nil {
		t.Error("blast is nil")
	}
}

func TestHandleAnalyzePlan_returnsRiskOutput(t *testing.T) {
	planJSON := `{
		"format_version": "1.2",
		"terraform_version": "1.7.2",
		"resource_changes": [
			{
				"address": "aws_db_instance.primary",
				"mode": "managed",
				"type": "aws_db_instance",
				"name": "primary",
				"provider_name": "aws",
				"change": {
					"actions": ["delete"],
					"before": {"engine": "postgres"},
					"after": null
				}
			}
		]
	}`

	req := mcp.CallToolRequest{}
	req.Params.Arguments = map[string]any{
		"plan_json": planJSON,
	}

	result, err := handleAnalyzePlan(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if result == nil {
		t.Fatal("nil result")
	}
	if result.IsError {
		t.Fatal("result has error flag")
	}
	if len(result.Content) == 0 {
		t.Fatal("no content")
	}
	text := result.Content[0].(mcp.TextContent).Text
	if !strings.Contains(text, "1.7.2") {
		t.Error("missing terraform version")
	}
	if !strings.Contains(text, "CRITICAL") {
		t.Error("missing critical risk tier")
	}
	if !strings.Contains(text, "aws_db_instance.primary") {
		t.Error("missing resource address")
	}
}

func TestHandleGetBlastRadius_returnsForKnownResource(t *testing.T) {
	planJSON := `{
		"format_version": "1.2",
		"terraform_version": "1.0",
		"resource_changes": [
			{
				"address": "aws_db_instance.p",
				"mode": "managed",
				"type": "aws_db_instance",
				"name": "p",
				"provider_name": "aws",
				"change": {
					"actions": ["delete"],
					"before": {"x": "y"},
					"after": null
				}
			}
		]
	}`

	req := mcp.CallToolRequest{}
	req.Params.Arguments = map[string]any{
		"plan_json":        planJSON,
		"resource_address": "aws_db_instance.p",
	}

	result, err := handleGetBlastRadius(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	text := result.Content[0].(mcp.TextContent).Text
	if !strings.Contains(text, "aws_db_instance.p") {
		t.Error("missing resource address in output")
	}
}

func TestHandleGetBlastRadius_notFound(t *testing.T) {
	planJSON := `{"format_version": "1.2", "resource_changes": []}`

	req := mcp.CallToolRequest{}
	req.Params.Arguments = map[string]any{
		"plan_json":        planJSON,
		"resource_address": "nonexistent.resource",
	}

	result, err := handleGetBlastRadius(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	text := result.Content[0].(mcp.TextContent).Text
	if !strings.Contains(text, "not found") {
		t.Errorf("should say not found, got: %s", text)
	}
}

func TestHandleGetBlastRadius_missingAddress(t *testing.T) {
	planJSON := `{"format_version": "1.2"}`

	req := mcp.CallToolRequest{}
	req.Params.Arguments = map[string]any{
		"plan_json": planJSON,
	}

	result, err := handleGetBlastRadius(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError {
		t.Error("expected error for missing resource_address")
	}
}

func TestHandleExplainChange_returnsDetails(t *testing.T) {
	planJSON := `{
		"format_version": "1.2",
		"terraform_version": "1.0",
		"resource_changes": [
			{
				"address": "aws_s3_bucket.logs",
				"mode": "managed",
				"type": "aws_s3_bucket",
				"name": "logs",
				"provider_name": "aws",
				"change": {
					"actions": ["create"],
					"before": null,
					"after": {"bucket": "my-logs"}
				}
			}
		]
	}`

	req := mcp.CallToolRequest{}
	req.Params.Arguments = map[string]any{
		"plan_json":        planJSON,
		"resource_address": "aws_s3_bucket.logs",
	}

	result, err := handleExplainChange(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	text := result.Content[0].(mcp.TextContent).Text
	if !strings.Contains(text, "aws_s3_bucket.logs") {
		t.Error("missing address")
	}
	if !strings.Contains(text, "CREATED") && !strings.Contains(text, "CREATE") {
		t.Error("missing action")
	}
	if !strings.Contains(text, "created") {
		t.Error("missing create description")
	}
}

func TestHandleExplainChange_redactsSensitiveLists(t *testing.T) {
	planJSON := `{
		"format_version": "1.2",
		"terraform_version": "1.0",
		"resource_changes": [{
			"address": "example.test", "mode": "managed", "type": "example", "name": "test",
			"change": {
				"actions": ["update"],
				"before": {"tokens": ["synthetic-before"]},
				"after": {"tokens": ["synthetic-after"]},
				"before_sensitive": {"tokens": [true]},
				"after_sensitive": {"tokens": [true]}
			}
		}]
	}`
	req := mcp.CallToolRequest{}
	req.Params.Arguments = map[string]any{
		"plan_json":        planJSON,
		"resource_address": "example.test",
	}

	result, err := handleExplainChange(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	text := result.Content[0].(mcp.TextContent).Text
	if strings.Contains(text, "synthetic-before") || strings.Contains(text, "synthetic-after") {
		t.Fatal("MCP response contains a synthetic sensitive value")
	}
}

func TestHandleExplainChange_notFound(t *testing.T) {
	planJSON := `{"format_version": "1.2", "resource_changes": []}`

	req := mcp.CallToolRequest{}
	req.Params.Arguments = map[string]any{
		"plan_json":        planJSON,
		"resource_address": "does.not.exist",
	}

	result, err := handleExplainChange(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	text := result.Content[0].(mcp.TextContent).Text
	if !strings.Contains(text, "not found") {
		t.Errorf("should say not found, got: %s", text)
	}
}

func TestHandleGetRiskSummary_returnsJSON(t *testing.T) {
	planJSON := `{
		"format_version": "1.2",
		"terraform_version": "1.7.2",
		"resource_changes": [
			{
				"address": "a",
				"mode": "managed",
				"type": "aws_s3_bucket",
				"name": "a",
				"provider_name": "aws",
				"change": {
					"actions": ["delete"],
					"before": {"x": "y"},
					"after": null
				}
			}
		]
	}`

	req := mcp.CallToolRequest{}
	req.Params.Arguments = map[string]any{
		"plan_json": planJSON,
	}

	result, err := handleGetRiskSummary(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	text := result.Content[0].(mcp.TextContent).Text
	if !strings.Contains(text, "overall_risk") {
		t.Error("missing overall_risk in JSON summary")
	}
	if !strings.Contains(text, "overall_score") {
		t.Error("missing overall_score")
	}
	if !strings.Contains(text, "critical") {
		t.Error("missing risk tier")
	}
}

func TestMCPRollbackOutputsDoNotSuggestUnsafeRecovery(t *testing.T) {
	planJSON := `{"format_version":"1.2","resource_changes":[{"address":"aws_db_instance.p","mode":"managed","type":"aws_db_instance","name":"p","provider_name":"aws","change":{"actions":["delete"],"before":{"engine":"postgres"},"after":null}}]}`
	for name, handler := range map[string]server.ToolHandlerFunc{"analyze_plan": handleAnalyzePlan, "suggest_rollback": handleSuggestRollback} {
		req := mcp.CallToolRequest{}
		req.Params.Arguments = map[string]any{"plan_json": planJSON}
		result, err := handler(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		text := result.Content[0].(mcp.TextContent).Text
		for _, unsafe := range []string{"destroy -target", "previous.tfvars", "state push"} {
			if strings.Contains(text, unsafe) {
				t.Errorf("%s contains unsafe rollback suggestion %q", name, unsafe)
			}
		}
	}
}

func TestHandleSuggestRollback_hasRecoverySteps(t *testing.T) {
	planJSON := `{
		"format_version": "1.2",
		"terraform_version": "1.0",
		"resource_changes": [
			{
				"address": "aws_db_instance.p",
				"mode": "managed",
				"type": "aws_db_instance",
				"name": "p",
				"provider_name": "aws",
				"change": {
					"actions": ["delete"],
					"before": {"engine": "postgres"},
					"after": null
				}
			},
			{
				"address": "aws_s3_bucket.logs",
				"mode": "managed",
				"type": "aws_s3_bucket",
				"name": "logs",
				"provider_name": "aws",
				"change": {
					"actions": ["create"],
					"before": null,
					"after": {"bucket": "logs"}
				}
			}
		]
	}`

	req := mcp.CallToolRequest{}
	req.Params.Arguments = map[string]any{
		"plan_json": planJSON,
	}

	result, err := handleSuggestRollback(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	text := result.Content[0].(mcp.TextContent).Text
	if !strings.Contains(text, "Rollback Strategy") {
		t.Error("missing rollback header")
	}
	if !strings.Contains(text, "Reverting configuration does not restore deleted data") {
		t.Error("missing safe deleted-data recovery guidance")
	}
	if !strings.Contains(text, "aws_s3_bucket.logs") {
		t.Error("missing resource in create section")
	}
	if !strings.Contains(text, "Database Recovery") {
		t.Error("missing database recovery section")
	}
}

func TestHandleSuggestRollback_includesFailurePoint(t *testing.T) {
	planJSON := `{
		"format_version": "1.2",
		"resource_changes": [
			{
				"address": "aws_db_instance.p",
				"mode": "managed",
				"type": "aws_db_instance",
				"name": "p",
				"provider_name": "aws",
				"change": {
					"actions": ["delete"],
					"before": {"engine": "postgres"},
					"after": null
				}
			}
		]
	}`

	req := mcp.CallToolRequest{}
	req.Params.Arguments = map[string]any{
		"plan_json":     planJSON,
		"failure_point": "aws_db_instance.p",
	}

	result, err := handleSuggestRollback(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	text := result.Content[0].(mcp.TextContent).Text
	if !strings.Contains(text, "Failure point") {
		t.Error("missing failure point section")
	}
	if !strings.Contains(text, "aws_db_instance.p") {
		t.Error("missing failure point resource")
	}
}

func TestUnevaluatedRulesAppearInMCPResults(t *testing.T) {
	planJSON := `{"format_version":"1.2","resource_changes":[{"address":"aws_s3_bucket_policy.public","mode":"managed","type":"aws_s3_bucket_policy","name":"public","provider_name":"aws","change":{"actions":["create"],"before":null,"after":{},"after_unknown":{"policy":true}}}]}`
	for name, handler := range map[string]server.ToolHandlerFunc{
		"analyze_plan":     handleAnalyzePlan,
		"get_risk_summary": handleGetRiskSummary,
		"explain_change":   handleExplainChange,
	} {
		t.Run(name, func(t *testing.T) {
			req := mcp.CallToolRequest{}
			args := map[string]any{"plan_json": planJSON}
			if name == "explain_change" {
				args["resource_address"] = "aws_s3_bucket_policy.public"
			}
			req.Params.Arguments = args
			result, err := handler(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			text := result.Content[0].(mcp.TextContent).Text
			wantLine := "aws_s3_bucket_policy.public: policy is unknown until apply; not evaluated: AWS-S3-002"
			if !strings.Contains(text, wantLine) {
				t.Fatalf("MCP result missing unevaluated rule: %s", text)
			}
		})
	}
}

func TestAnalyzePlanGroupsUnevaluatedRules(t *testing.T) {
	planJSON := `{"format_version":"1.2","resource_changes":[{"address":"aws_security_group.web","mode":"managed","type":"aws_security_group","name":"web","provider_name":"aws","change":{"actions":["create"],"before":null,"after":{"ingress":[{"cidr_blocks":[null],"from_port":22,"to_port":22,"protocol":"tcp"},{"cidr_blocks":[null],"from_port":3389,"to_port":3389,"protocol":"tcp"},{"cidr_blocks":[null],"protocol":"-1"},{"ipv6_cidr_blocks":[null],"from_port":22,"to_port":22,"protocol":"tcp"}]},"after_unknown":{"ingress":[{"cidr_blocks":[true]},{"cidr_blocks":[true]},{"cidr_blocks":[true]},{"ipv6_cidr_blocks":[true]}]}}}]}`
	req := mcp.CallToolRequest{}
	req.Params.Arguments = map[string]any{"plan_json": planJSON}
	result, err := handleAnalyzePlan(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	text := result.Content[0].(mcp.TextContent).Text
	want := "aws_security_group.web: ingress[0].cidr_blocks[0], ingress[1].cidr_blocks[0], ingress[2].cidr_blocks[0], ingress[3].ipv6_cidr_blocks[0] are unknown until apply; not evaluated: AWS-SG-001, AWS-SG-002, AWS-SG-003, AWS-SG-004"
	if !strings.Contains(text, want) || strings.Count(text, "not evaluated:") != 1 {
		t.Fatalf("MCP result not grouped: %s", text)
	}
}

func TestPolicyFindingsAppearInMCPResults(t *testing.T) {
	planJSON := `{"format_version":"1.2","resource_changes":[{"address":"aws_security_group.open_ssh_world","mode":"managed","type":"aws_security_group","name":"open_ssh_world","provider_name":"aws","change":{"actions":["create"],"before":null,"after":{"ingress":[{"cidr_blocks":["0.0.0.0/0"],"from_port":22,"to_port":22,"protocol":"tcp"}]}}}]}`
	for name, handler := range map[string]server.ToolHandlerFunc{
		"analyze_plan":     handleAnalyzePlan,
		"get_risk_summary": handleGetRiskSummary,
		"explain_change":   handleExplainChange,
	} {
		t.Run(name, func(t *testing.T) {
			req := mcp.CallToolRequest{}
			args := map[string]any{"plan_json": planJSON}
			if name == "explain_change" {
				args["resource_address"] = "aws_security_group.open_ssh_world"
			}
			req.Params.Arguments = args
			result, err := handler(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			text := result.Content[0].(mcp.TextContent).Text
			if !strings.Contains(text, "AWS-SG-001") {
				t.Fatalf("MCP result missing policy finding: %s", text)
			}
		})
	}
}
