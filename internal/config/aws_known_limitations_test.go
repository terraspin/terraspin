package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type knownLimitation struct {
	FalsePositive []string `json:"false_positive"`
	FalseNegative []string `json:"false_negative"`
}

func TestKnownLimitationsMatchExpectedFindings(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	expectedData, err := os.ReadFile(filepath.Join(repoRoot, "testdata", "aws", "expected_findings.json"))
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string][]string{}
	if err := json.Unmarshal(expectedData, &expected); err != nil {
		t.Fatal(err)
	}
	limitationsData, err := os.ReadFile(filepath.Join(repoRoot, "testdata", "aws", "known_limitations.json"))
	if err != nil {
		t.Fatal(err)
	}
	limitations := map[string]knownLimitation{}
	if err := json.Unmarshal(limitationsData, &limitations); err != nil {
		t.Fatal(err)
	}

	rules, err := builtinRules()
	if err != nil {
		t.Fatal(err)
	}
	ruleIDs := map[string]bool{}
	for _, rule := range rules {
		ruleIDs[rule.ID] = true
	}

	for scenario, limitation := range limitations {
		got, ok := expected[scenario]
		if !ok {
			t.Errorf("%s is in known_limitations.json but missing from expected_findings.json", scenario)
			continue
		}
		if _, err := os.ReadFile(filepath.Join(repoRoot, "testdata", "aws", scenario, "plan.json")); err != nil {
			t.Errorf("%s has no plan.json: %v", scenario, err)
		}
		for _, id := range limitation.FalsePositive {
			if !ruleIDs[id] {
				t.Errorf("%s false_positive %q is not a built-in rule ID", scenario, id)
			}
			if !containsRuleID(got, id) {
				t.Errorf("%s false_positive %q is not in expected findings %v", scenario, id, got)
			}
		}
		for _, id := range limitation.FalseNegative {
			if !ruleIDs[id] {
				t.Errorf("%s false_negative %q is not a built-in rule ID", scenario, id)
			}
			if containsRuleID(got, id) {
				t.Errorf("%s false_negative %q is present in expected findings %v", scenario, id, got)
			}
		}
	}
}
