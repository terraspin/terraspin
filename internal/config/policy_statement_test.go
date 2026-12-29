package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/terraspin/terraspin/internal/parser"
)

func TestPolicyStatementMatch(t *testing.T) {
	allow := Rule{Match: RuleMatch{PolicyStatement: &PolicyStatement{
		Path: "policy", Effect: "Allow", Principals: []string{"*", "AWS:*"}, Action: "*", Resource: "*",
	}}}
	awsPrincipal := Rule{Match: RuleMatch{PolicyStatement: &PolicyStatement{
		Path: "policy", Effect: "Allow", Principals: []string{"AWS:*"},
	}}}
	anyPrincipal := Rule{Match: RuleMatch{PolicyStatement: &PolicyStatement{
		Path: "policy", Effect: "Allow", Principals: []string{"*"},
	}}}

	for _, tc := range []struct {
		name       string
		rule       Rule
		statements any
		want       bool
	}{
		{"single statement with string fields", allow, map[string]any{"Effect": "Allow", "Principal": "*", "Action": "*", "Resource": "*"}, true},
		{"statement list with second matching", allow, []any{
			map[string]any{"Effect": "Deny", "Principal": "*", "Action": "*", "Resource": "*"},
			map[string]any{"Effect": "Allow", "Principal": "*", "Action": "*:*", "Resource": "*"},
		}, true},
		{"AWS principal scalar wildcard", awsPrincipal, map[string]any{"Effect": "Allow", "Principal": map[string]any{"AWS": "*"}}, true},
		{"AWS principal list wildcard after ARN", awsPrincipal, map[string]any{"Effect": "Allow", "Principal": map[string]any{"AWS": []any{"arn:aws:iam::111122223333:root", "*"}}}, true},
		{"all action and resource fields accept lists", allow, map[string]any{"Effect": "Allow", "Principal": "*", "Action": []any{"s3:GetObject", "*:*"}, "Resource": []any{"arn:aws:s3:::bucket/key", "*"}}, true},
		{"action wildcard accepts star-colon-star", allow, map[string]any{"Effect": "Allow", "Principal": "*", "Action": "*:*", "Resource": "*"}, true},
		{"scoped action is not wildcard", allow, map[string]any{"Effect": "Allow", "Principal": "*", "Action": "s3:*", "Resource": "*"}, false},
		{"scoped resource is not wildcard", allow, map[string]any{"Effect": "Allow", "Principal": "*", "Action": "*", "Resource": "arn:aws:s3:::bucket/*"}, false},
		{"deny does not satisfy allow", allow, map[string]any{"Effect": "Deny", "Principal": "*", "Action": "*", "Resource": "*"}, false},
		{"configured deny matches deny", Rule{Match: RuleMatch{PolicyStatement: &PolicyStatement{Path: "policy", Effect: "Deny", Principals: []string{"*"}}}}, map[string]any{"Effect": "Deny", "Principal": "*"}, true},
		{"direct wildcard is not AWS wildcard", awsPrincipal, map[string]any{"Effect": "Allow", "Principal": "*"}, false},
		{"AWS wildcard is not direct wildcard", anyPrincipal, map[string]any{"Effect": "Allow", "Principal": map[string]any{"AWS": "*"}}, false},
		{"principal list with ARN and wildcard", awsPrincipal, map[string]any{"Effect": "Allow", "Principal": map[string]any{"AWS": []any{"arn:aws:iam::111122223333:root", "*"}}}, true},
		{"condition does not suppress finding", Rule{Match: RuleMatch{PolicyStatement: &PolicyStatement{Path: "policy", Effect: "Allow", Principals: []string{"*"}}}}, map[string]any{"Effect": "Allow", "Principal": "*", "Condition": map[string]any{"StringEquals": map[string]any{"aws:SourceVpce": "vpce-synthetic"}}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resource := policyResource(parser.ActionUpdate, policyJSON(tc.statements), nil)
			if got := matchRule(tc.rule, resource, ""); got != tc.want {
				t.Fatalf("matchRule = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestPolicyStatementRequiresOneStatementToMatchAllConditions(t *testing.T) {
	rule := Rule{Match: RuleMatch{PolicyStatement: &PolicyStatement{
		Path: "policy", Effect: "Allow", Action: "*", Resource: "*",
	}}}
	resource := policyResource(parser.ActionUpdate, policyJSON([]any{
		map[string]any{"Effect": "Allow", "Action": "*", "Resource": "arn:aws:s3:::bucket/*"},
		map[string]any{"Effect": "Allow", "Action": "s3:GetObject", "Resource": "*"},
	}), nil)
	if matchRule(rule, resource, "") {
		t.Fatal("conditions split across statements must not match")
	}
}

func TestPolicyStatementIgnoresNotFields(t *testing.T) {
	for _, tc := range []struct {
		name      string
		rule      Rule
		statement map[string]any
	}{
		{"NotAction", Rule{Match: RuleMatch{PolicyStatement: &PolicyStatement{Path: "policy", Effect: "Allow", Action: "*"}}}, map[string]any{"Effect": "Allow", "NotAction": []any{"iam:*"}, "Resource": "*"}},
		{"NotResource", Rule{Match: RuleMatch{PolicyStatement: &PolicyStatement{Path: "policy", Effect: "Allow", Resource: "*"}}}, map[string]any{"Effect": "Allow", "Action": "*", "NotResource": "*"}},
		{"NotPrincipal", Rule{Match: RuleMatch{PolicyStatement: &PolicyStatement{Path: "policy", Effect: "Allow", Principals: []string{"AWS:*"}}}}, map[string]any{"Effect": "Allow", "Action": "*", "Resource": "*", "NotPrincipal": map[string]any{"AWS": "*"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resource := policyResource(parser.ActionUpdate, policyJSON(tc.statement), nil)
			if matchRule(tc.rule, resource, "") {
				t.Fatal("Not* fields must not count as matches")
			}
		})
	}
}

func TestPolicyStatementInvalidAndUnknownPoliciesDoNotMatch(t *testing.T) {
	rule := Rule{Match: RuleMatch{PolicyStatement: &PolicyStatement{Path: "policy", Effect: "Allow", Principals: []string{"*"}}}}
	for _, tc := range []struct {
		name  string
		value any
	}{
		{"missing", nil},
		{"empty", ""},
		{"null", "null"},
		{"nil value", nil},
		{"empty document", "{}"},
		{"empty statements", `{"Statement":[]}`},
		{"null statements", `{"Statement":null}`},
		{"unknown value", nil},
		{"malformed JSON", `{"Statement":`},
		{"wrong statement type", `{"Statement":"Allow"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resource := policyResource(parser.ActionUpdate, tc.value, nil)
			if tc.name == "missing" {
				resource.After = map[string]any{}
			}
			if matchRule(rule, resource, "") {
				t.Fatal("unknown or invalid policy matched")
			}
		})
	}
}

func TestPolicyStatementDeleteUsesBefore(t *testing.T) {
	rule := Rule{Match: RuleMatch{PolicyStatement: &PolicyStatement{Path: "policy", Effect: "Allow", Principals: []string{"*"}}}}
	statement := policyJSON(map[string]any{"Effect": "Allow", "Principal": "*"})
	resource := policyResource(parser.ActionDelete, nil, statement)
	resource.Before = map[string]any{"policy": statement}
	if !matchRule(rule, resource, "") {
		t.Fatal("delete must inspect before policy")
	}
	resource.Action = parser.ActionUpdate
	if matchRule(rule, resource, "") {
		t.Fatal("unknown after policy must not fall back to before")
	}
}

func TestPolicyStatementSupportsNestedPathAndLegacyCustomRules(t *testing.T) {
	resource := parser.ResourceChange{Type: "aws_example", Action: parser.ActionUpdate, After: map[string]any{
		"document": map[string]any{"policy": policyJSON(map[string]any{"Effect": "Allow", "Principal": "*"})},
		"label":    "production", "enabled": true,
	}}
	statementRule := Rule{Match: RuleMatch{PolicyStatement: &PolicyStatement{Path: "document.policy", Effect: "Allow", Principals: []string{"*"}}}}
	if !matchRule(statementRule, resource, "") {
		t.Fatal("nested policy path did not match")
	}
	legacyRule := Rule{Match: RuleMatch{AttributePath: "label", Contains: "prod", AttributePath2: "enabled", Value2: true}}
	if !matchRule(legacyRule, resource, "") {
		t.Fatal("legacy custom contains/value matching changed")
	}
}

func TestBuiltinPolicyStatementRules(t *testing.T) {
	rules, err := builtinRules()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]struct {
		severity   string
		path       string
		effect     string
		principals []string
		action     string
		resource   string
	}{
		"AWS-S3-002":  {"high", "policy", "Allow", []string{"*", "AWS:*"}, "", ""},
		"AWS-IAM-001": {"critical", "policy", "Allow", nil, "*", "*"},
		"AWS-IAM-002": {"critical", "assume_role_policy", "Allow", []string{"*"}, "", ""},
		"AWS-IAM-003": {"critical", "assume_role_policy", "Allow", []string{"AWS:*"}, "", ""},
	}
	for _, rule := range rules {
		expected, ok := want[rule.ID]
		if !ok {
			continue
		}
		if rule.Severity != expected.severity || rule.Match.PolicyStatement == nil {
			t.Fatalf("%s = %#v, want severity %s and policy_statement", rule.ID, rule, expected.severity)
		}
		got := rule.Match.PolicyStatement
		if got.Path != expected.path || got.Effect != expected.effect || !equalStrings(got.Principals, expected.principals) || got.Action != expected.action || got.Resource != expected.resource {
			t.Errorf("%s policy_statement = %#v, want %#v", rule.ID, got, expected)
		}
		delete(want, rule.ID)
	}
	if len(want) != 0 {
		t.Fatalf("missing built-in policy rules: %v", want)
	}
}

func TestLoadValidatesPolicyStatement(t *testing.T) {
	valid := `version: 1
builtin_rules: false
rules:
  - id: policy-rule
    severity: high
    match:
      resource_type_pattern: aws_example
      policy_statement:
        path: policy
        effect: Allow
        principals: ["*", "AWS:*"]
`
	if _, err := loadPolicyTestConfig(t, valid); err != nil {
		t.Fatalf("valid policy_statement rejected: %v", err)
	}
	for _, tc := range []struct {
		name    string
		content string
		want    string
	}{
		{"missing path", strings.Replace(valid, "        path: policy\n", "", 1), "policy_statement.path"},
		{"wildcard path", strings.Replace(valid, "path: policy", "path: policy[*]", 1), "policy_statement.path"},
		{"invalid path", strings.Replace(valid, "path: policy", "path: policy[", 1), "policy_statement.path"},
		{"invalid effect", strings.Replace(valid, "effect: Allow", "effect: allow", 1), "policy_statement.effect"},
		{"missing effect", strings.Replace(valid, "        effect: Allow\n", "", 1), "policy_statement.effect"},
		{"invalid principal", strings.Replace(valid, `principals: ["*", "AWS:*"]`, `principals: ["arn:aws:iam::111122223333:root"]`, 1), "policy_statement.principals"},
		{"no condition", strings.Replace(valid, "        principals: [\"*\", \"AWS:*\"]\n", "", 1), "policy_statement requires"},
		{"attribute path conflict", strings.Replace(valid, "      policy_statement:", "      attribute_path: name\n      policy_statement:", 1), "policy_statement cannot be combined with attribute_path"},
		{"attribute path 2 conflict", strings.Replace(valid, "      policy_statement:", "      attribute_path_2: name\n      policy_statement:", 1), "policy_statement cannot be combined with attribute_path_2"},
		{"port range conflict", strings.Replace(valid, "      policy_statement:", "      port_range:\n        from: a\n        to: b\n        protocol: c\n        port: 1\n        protocols: [tcp]\n      policy_statement:", 1), "policy_statement cannot be combined with port_range"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadPolicyTestConfig(t, tc.content)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want message containing %q", err, tc.want)
			}
		})
	}
}

func TestLoadPolicyStatementAllowsEitherConditionKind(t *testing.T) {
	for _, condition := range []string{"action: \"*\"", "resource: \"*\"", "principals: [\"AWS:*\"]"} {
		content := "version: 1\nbuiltin_rules: false\nrules:\n  - id: policy-rule\n    severity: high\n    match:\n      policy_statement:\n        path: policy\n        effect: Deny\n        " + condition + "\n"
		if _, err := loadPolicyTestConfig(t, content); err != nil {
			t.Errorf("condition %q rejected: %v", condition, err)
		}
	}
}

func loadPolicyTestConfig(t *testing.T, content string) (*Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".terraspin.yml")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return Load(path)
}

func policyResource(action parser.ChangeAction, policy any, before any) parser.ResourceChange {
	resource := parser.ResourceChange{Type: "aws_example", Action: action}
	if action != parser.ActionDelete {
		resource.After = map[string]any{"policy": policy}
	}
	if before != nil {
		resource.Before = map[string]any{"policy": before}
	}
	return resource
}

func policyJSON(statement any) string {
	data, err := json.Marshal(map[string]any{"Statement": statement})
	if err != nil {
		panic(err)
	}
	return string(data)
}

func getNestedValue(data map[string]any, rawPath string) any {
	path, err := ParsePath(rawPath)
	if err != nil {
		return nil
	}
	values := path.Resolve(data)
	if len(values) == 0 {
		return nil
	}
	return values[0]
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
