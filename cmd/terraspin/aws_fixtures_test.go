package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/terraspin/terraspin/internal/parser"
)

func TestAWSFixturesParse(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	fixtures, err := filepath.Glob(filepath.Join(repoRoot, "testdata", "aws", "*", "plan.json"))
	if err != nil {
		t.Fatal(err)
	}
	wantChanges := map[string]int{
		"ebs_encrypted": 1, "ebs_unencrypted": 1,
		"eks_private": 1, "eks_public_endpoint": 1, "eks_public_restricted": 1,
		"iam_allow_not_action": 1, "iam_deny_all": 1, "iam_policy_heredoc": 1, "iam_scoped": 1, "iam_split_statements": 1, "iam_trust_any_principal": 1, "iam_trust_aws_wildcard": 1, "iam_trust_service": 1, "iam_wildcard": 2, "iam_wildcard_action_list": 1, "kms_rotation_off": 1, "kms_rotation_on": 1,
		"rds_defaults": 1, "rds_insecure": 1, "rds_replace": 1, "rds_secure": 1,
		"s3_destroy": 3, "s3_pab_partial": 2, "s3_policy_allow_conditioned": 1, "s3_policy_aws_wildcard": 1, "s3_policy_deny_tls": 1, "s3_policy_restricted": 1, "s3_policy_unknown_arn": 2, "s3_private": 1, "s3_public": 3,
		"sg_all_traffic_world": 1, "sg_clean": 1, "sg_ingress_rule_all_world": 1, "sg_ingress_rule_clean": 1, "sg_ingress_rule_range_21_22": 1, "sg_ingress_rule_range_world": 1, "sg_ingress_rule_rdp_world": 1, "sg_ingress_rule_ssh_ipv6": 1, "sg_ingress_rule_ssh_world": 1, "sg_ingress_rule_udp_22": 1, "sg_ingress_unknown_cidr": 2, "sg_no_inline_ingress": 1, "sg_open_rdp_world": 1,
		"sg_open_range_world": 1, "sg_open_ssh_ipv6": 1, "sg_open_ssh_world": 1, "sg_ssh_internal": 1,
	}
	if len(fixtures) != len(wantChanges) {
		t.Fatalf("fixtures = %d, want %d", len(fixtures), len(wantChanges))
	}

	plans := make(map[string]*parser.PlanAST, len(fixtures))
	for _, fixture := range fixtures {
		name := filepath.Base(filepath.Dir(fixture))
		data, err := os.ReadFile(fixture)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := parser.ParsePlan(data)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		if got, want := len(plan.Changes), wantChanges[name]; got != want {
			t.Errorf("%s changes = %d, want %d", name, got, want)
		}
		plans[name] = plan
	}

	if got := plans["sg_no_inline_ingress"].Changes[0].AfterUnknown["ingress"]; got != true {
		t.Fatalf("sg_no_inline_ingress after_unknown.ingress = %v, want true", got)
	}
	unknownCIDR := false
	for _, change := range plans["sg_ingress_unknown_cidr"].Changes {
		if change.Address != "aws_security_group.unknown_cidr" {
			continue
		}
		ingress, ok := change.AfterUnknown["ingress"].([]any)
		if ok && len(ingress) > 0 {
			block, ok := ingress[0].(map[string]any)
			unknownCIDR = ok && block["cidr_blocks"] == true
		}
	}
	if !unknownCIDR {
		t.Fatal("sg_ingress_unknown_cidr plan does not mark ingress.cidr_blocks unknown")
	}

	openSSH := plans["sg_open_ssh_world"].Changes[0].After["ingress"].([]any)
	if !hasIngress(openSSH, 22, "0.0.0.0/0") {
		t.Fatal("sg_open_ssh_world lacks public TCP/22 ingress")
	}
	if got := plans["rds_insecure"].Changes[0].AfterSensitive["password"]; got != true {
		t.Fatalf("rds_insecure password sensitivity = %v, want true", got)
	}
	if policy, ok := plans["iam_wildcard"].Changes[0].After["policy"].(string); !ok || !strings.Contains(policy, `"Action":"*"`) {
		t.Fatalf("iam wildcard policy = %q, want Action wildcard", policy)
	}
	if policy, ok := plans["iam_allow_not_action"].Changes[0].After["policy"].(string); !ok || !strings.Contains(policy, `"NotAction":["iam:*"]`) {
		t.Fatalf("iam allow NotAction policy = %q, want NotAction iam:*", policy)
	}

	binary := filepath.Join(t.TempDir(), "terraspin")
	build := exec.Command("go", "build", "-o", binary, ".")
	build.Dir = filepath.Join(repoRoot, "cmd", "terraspin")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v\n%s", err, output)
	}
	noIngress, err := exec.Command(binary, "--no-ai", filepath.Join(repoRoot, "testdata", "aws", "sg_no_inline_ingress", "plan.json")).CombinedOutput()
	if err != nil {
		t.Fatalf("run sg_no_inline_ingress: %v", err)
	}
	var unevaluatedLines []string
	for _, line := range strings.Split(string(noIngress), "\n") {
		if strings.Contains(line, "aws_security_group.no_inline_ingress:") || strings.Contains(line, "evaluated:") {
			unevaluatedLines = append(unevaluatedLines, strings.TrimSpace(line))
		}
	}
	wantLine := "aws_security_group.no_inline_ingress: ingress is unknown until apply; not evaluated: AWS-SG-001, AWS-SG-002, AWS-SG-003, AWS-SG-004"
	if got := strings.Join(unevaluatedLines, " "); got != wantLine {
		t.Fatalf("sg_no_inline_ingress lines = %v, joined %q; want %q", unevaluatedLines, got, wantLine)
	}

	secret := "SYNTH_DB_PASSWORD_DO_NOT_USE"
	for _, args := range [][]string{
		{"--no-ai", "--format", "json", filepath.Join(repoRoot, "testdata", "aws", "rds_insecure", "plan.json")},
		{"diff", "--no-ai", "--format", "json", filepath.Join(repoRoot, "testdata", "aws", "rds_insecure", "plan.json"), filepath.Join(repoRoot, "testdata", "aws", "rds_replace", "plan.json")},
	} {
		cmd := exec.Command(binary, args...)
		cmd.Env = append(os.Environ(), "ANTHROPIC_API_KEY=", "OPENAI_API_KEY=")
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run %q: %v\n%s", args, err, output)
		}
		if strings.Contains(string(output), secret) {
			t.Fatalf("output for %q contains sensitive value", args)
		}
	}
}

func hasIngress(ingress []any, port float64, cidr string) bool {
	for _, rule := range ingress {
		values, ok := rule.(map[string]any)
		if !ok || values["from_port"] != port {
			continue
		}
		for _, value := range values["cidr_blocks"].([]any) {
			if value == cidr {
				return true
			}
		}
	}
	return false
}
