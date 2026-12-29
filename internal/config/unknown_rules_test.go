package config

import (
	"testing"

	"github.com/terraspin/terraspin/internal/parser"
)

func TestEvaluateUnevaluatedRulesForAttributePaths(t *testing.T) {
	builtinRules := false
	cfg := &Config{BuiltinRules: &builtinRules, Rules: []Rule{{
		ID: "custom-rule", Severity: "high", Match: RuleMatch{
			ResourceTypePattern: "aws_example", Action: "create", WorkspacePattern: "prod-*",
			AttributePath: "settings.enabled", Value: true,
		},
	}}}
	resource := parser.ResourceChange{
		Address: "aws_example.unknown", Type: "aws_example", Action: parser.ActionCreate,
		AfterUnknown: map[string]any{"settings": true},
	}
	ast := &parser.PlanAST{Workspace: "prod-east", Changes: []parser.ResourceChange{resource}}

	got := EvaluateUnevaluatedRules(cfg, ast)
	if len(got) != 1 || got[0].RuleID != "custom-rule" || got[0].Address != resource.Address || got[0].Path != "settings.enabled" {
		t.Fatalf("unevaluated rules = %#v", got)
	}
	if got[0].Message != "custom-rule could not be evaluated: settings.enabled is unknown until apply" {
		t.Fatalf("message = %q", got[0].Message)
	}

	for name, change := range map[string]parser.ResourceChange{
		"resource type mismatch": {Address: resource.Address, Type: "aws_other", Action: resource.Action, AfterUnknown: resource.AfterUnknown},
		"action mismatch":        {Address: resource.Address, Type: resource.Type, Action: parser.ActionUpdate, AfterUnknown: resource.AfterUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			if got := EvaluateUnevaluatedRules(cfg, &parser.PlanAST{Workspace: ast.Workspace, Changes: []parser.ResourceChange{change}}); len(got) != 0 {
				t.Fatalf("unevaluated rules = %#v, want none", got)
			}
		})
	}
	if got := EvaluateUnevaluatedRules(cfg, &parser.PlanAST{Workspace: "staging", Changes: []parser.ResourceChange{resource}}); len(got) != 0 {
		t.Fatalf("workspace mismatch reported: %#v", got)
	}
}

func TestEvaluateUnevaluatedRulesAttributePath2AndKnownFailure(t *testing.T) {
	builtinRules := false
	cfg := &Config{BuiltinRules: &builtinRules, Rules: []Rule{{
		ID: "two-paths", Severity: "high", Match: RuleMatch{
			ResourceTypePattern: "aws_example", AttributePath: "enabled", Value: true,
			AttributePath2: "port", Value2: 22,
		},
	}}}
	resource := parser.ResourceChange{
		Address: "aws_example.unknown", Type: "aws_example", Action: parser.ActionCreate,
		After: map[string]any{"enabled": true}, AfterUnknown: map[string]any{"port": true},
	}
	if got := EvaluateUnevaluatedRules(cfg, &parser.PlanAST{Changes: []parser.ResourceChange{resource}}); len(got) != 1 || got[0].Path != "port" {
		t.Fatalf("attribute_path_2 unknown = %#v", got)
	}

	resource.After["enabled"] = false
	if got := EvaluateUnevaluatedRules(cfg, &parser.PlanAST{Changes: []parser.ResourceChange{resource}}); len(got) != 0 {
		t.Fatalf("known failed condition reported: %#v", got)
	}
}

func TestEvaluateUnevaluatedRulesWildcardUnknownsAreCorrelatedByElement(t *testing.T) {
	builtinRules := false
	cfg := &Config{BuiltinRules: &builtinRules, Rules: []Rule{{
		ID: "public-ssh", Severity: "critical", Match: RuleMatch{
			ResourceTypePattern: "aws_security_group",
			AttributePath:       "ingress[*].cidr_blocks", Contains: "0.0.0.0/0",
			PortRange: &PortRange{From: "ingress[*].from_port", To: "ingress[*].to_port", Protocol: "ingress[*].protocol", Port: intPointer(22), Protocols: []string{"tcp"}},
		},
	}}}
	resource := parser.ResourceChange{
		Address: "aws_security_group.example", Type: "aws_security_group", Action: parser.ActionCreate,
		After: map[string]any{"ingress": []any{
			map[string]any{"cidr_blocks": []any{"10.0.0.0/8"}, "to_port": float64(22), "protocol": "tcp"},
			map[string]any{"cidr_blocks": []any{"0.0.0.0/0"}, "from_port": float64(80), "to_port": float64(80), "protocol": "tcp"},
		}},
		AfterUnknown: map[string]any{"ingress": []any{map[string]any{"from_port": true}, map[string]any{}}},
	}
	if got := EvaluateUnevaluatedRules(cfg, &parser.PlanAST{Changes: []parser.ResourceChange{resource}}); len(got) != 0 {
		t.Fatalf("unknown in a known-private element reported: %#v", got)
	}

	resource.After["ingress"].([]any)[0].(map[string]any)["cidr_blocks"] = []any{"0.0.0.0/0"}
	if got := EvaluateUnevaluatedRules(cfg, &parser.PlanAST{Changes: []parser.ResourceChange{resource}}); len(got) != 1 || got[0].Path != "ingress[*].from_port" {
		t.Fatalf("unknown in the public element = %#v", got)
	}
}

func TestEvaluateUnevaluatedRulesPortRangeAndPolicyStatement(t *testing.T) {
	portCfg := &Config{BuiltinRules: boolPointer(false), Rules: []Rule{{
		ID: "public-ssh", Severity: "critical", Match: RuleMatch{
			ResourceTypePattern: "aws_vpc_security_group_ingress_rule", AttributePath: "cidr_ipv4", Value: "0.0.0.0/0",
			PortRange: &PortRange{From: "from_port", To: "to_port", Protocol: "ip_protocol", Port: intPointer(22), Protocols: []string{"tcp"}},
		},
	}}}
	resource := parser.ResourceChange{
		Address: "aws_vpc_security_group_ingress_rule.unknown", Type: "aws_vpc_security_group_ingress_rule", Action: parser.ActionCreate,
		After:        map[string]any{"cidr_ipv4": "0.0.0.0/0", "to_port": float64(22), "ip_protocol": "tcp"},
		AfterUnknown: map[string]any{"from_port": true},
	}
	if got := EvaluateUnevaluatedRules(portCfg, &parser.PlanAST{Changes: []parser.ResourceChange{resource}}); len(got) != 1 || got[0].Path != "from_port" {
		t.Fatalf("port range unknown = %#v", got)
	}
	resource.After["cidr_ipv4"] = "10.0.0.0/8"
	if got := EvaluateUnevaluatedRules(portCfg, &parser.PlanAST{Changes: []parser.ResourceChange{resource}}); len(got) != 0 {
		t.Fatalf("known failed CIDR condition reported: %#v", got)
	}

	for _, tc := range []struct {
		path    string
		after   map[string]any
		unknown map[string]any
	}{
		{"cidr_ipv4", map[string]any{"from_port": float64(22), "to_port": float64(22), "ip_protocol": "tcp"}, map[string]any{"cidr_ipv4": true}},
		{"from_port", map[string]any{"cidr_ipv4": "0.0.0.0/0", "to_port": float64(22), "ip_protocol": "tcp"}, map[string]any{"from_port": true}},
		{"to_port", map[string]any{"cidr_ipv4": "0.0.0.0/0", "from_port": float64(22), "ip_protocol": "tcp"}, map[string]any{"to_port": true}},
		{"ip_protocol", map[string]any{"cidr_ipv4": "0.0.0.0/0", "from_port": float64(22), "to_port": float64(22)}, map[string]any{"ip_protocol": true}},
	} {
		t.Run(tc.path, func(t *testing.T) {
			candidate := parser.ResourceChange{
				Address: "aws_vpc_security_group_ingress_rule.unknown", Type: "aws_vpc_security_group_ingress_rule", Action: parser.ActionCreate,
				After: tc.after, AfterUnknown: tc.unknown,
			}
			got := EvaluateUnevaluatedRules(portCfg, &parser.PlanAST{Changes: []parser.ResourceChange{candidate}})
			if len(got) != 1 || got[0].Path != tc.path {
				t.Fatalf("unevaluated rules = %#v", got)
			}
		})
	}

	policyCfg := &Config{Version: 1}
	policy := parser.ResourceChange{
		Address: "aws_s3_bucket_policy.public", Type: "aws_s3_bucket_policy", Action: parser.ActionCreate,
		AfterUnknown: map[string]any{"policy": true},
	}
	got := EvaluateUnevaluatedRules(policyCfg, &parser.PlanAST{Changes: []parser.ResourceChange{policy}})
	if len(got) != 1 || got[0].RuleID != "AWS-S3-002" || got[0].Path != "policy" || got[0].Message != "AWS-S3-002 could not be evaluated: policy is unknown until apply" {
		t.Fatalf("policy unknown = %#v", got)
	}
}

func TestEvaluateUnevaluatedRulesListParentUnknown(t *testing.T) {
	builtinRules := false
	cfg := &Config{BuiltinRules: &builtinRules, Rules: []Rule{{
		ID: "list-rule", Severity: "high", Match: RuleMatch{ResourceTypePattern: "aws_example", AttributePath: "ingress[*].from_port", Value: 22},
	}}}
	resource := parser.ResourceChange{
		Address: "aws_example.unknown", Type: "aws_example", Action: parser.ActionCreate,
		AfterUnknown: map[string]any{"ingress": true},
	}
	if got := EvaluateUnevaluatedRules(cfg, &parser.PlanAST{Changes: []parser.ResourceChange{resource}}); len(got) != 1 || got[0].Path != "ingress[*].from_port" {
		t.Fatalf("unknown list parent = %#v", got)
	}
}

func TestEvaluateUnevaluatedRulesDoesNotReportKnownFinding(t *testing.T) {
	cfg := &Config{Version: 1}
	resource := parser.ResourceChange{
		Address: "aws_s3_bucket_policy.public", Type: "aws_s3_bucket_policy", Action: parser.ActionCreate,
		After:        map[string]any{"policy": `{"Statement":{"Effect":"Allow","Principal":"*"}}`},
		AfterUnknown: map[string]any{"policy": true},
	}
	if got := EvaluateUnevaluatedRules(cfg, &parser.PlanAST{Changes: []parser.ResourceChange{resource}}); len(got) != 0 {
		t.Fatalf("known finding also reported unevaluated: %#v", got)
	}
}

func boolPointer(value bool) *bool { return &value }
func intPointer(value int) *int    { return &value }
