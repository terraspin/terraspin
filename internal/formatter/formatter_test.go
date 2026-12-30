package formatter

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/terraspin/terraspin/internal/ai"
	"github.com/terraspin/terraspin/internal/analyzer"
	"github.com/terraspin/terraspin/internal/config"
	"github.com/terraspin/terraspin/internal/parser"
)

func TestFormattersDoNotEmitUnsafeRollbackSuggestions(t *testing.T) {
	ast := &parser.PlanAST{}
	score := &analyzer.PlanScore{Overall: analyzer.RiskScore{Tier: analyzer.TierHigh, Score: 60}}
	narr := ai.BuildRuleBasedNarrative("high", 60, nil, "", "", "", nil, nil, nil, nil)

	text := FormatText(ast, score, nil, narr, false)
	markdown := FormatMarkdown(ast, score, nil, narr)
	jsonOutput, err := FormatJSON(ast, score, nil, narr)
	if err != nil {
		t.Fatal(err)
	}
	for format, output := range map[string]string{"text": text, "markdown": markdown, "JSON": jsonOutput} {
		for _, unsafe := range []string{"destroy -target", "previous.tfvars", "state push"} {
			if strings.Contains(output, unsafe) {
				t.Errorf("%s output contains unsafe rollback suggestion %q", format, unsafe)
			}
		}
	}
}

func TestFormatText_showsNarrative(t *testing.T) {
	ast := &parser.PlanAST{TerraformVersion: "1.0"}
	score := &analyzer.PlanScore{
		Overall: analyzer.RiskScore{Score: 50, Tier: analyzer.TierMedium},
		Counts:  map[analyzer.RiskTier]int{analyzer.TierMedium: 1},
		ResourceScores: []analyzer.ResourceRiskScore{
			{Address: "x", Score: 50, Tier: analyzer.TierMedium},
		},
	}
	narr := &ai.Narrative{
		Provider:         "claude",
		Summary:          "Plan summary text",
		RiskAssessment:   "This is risky because...",
		Recommendations:  []string{"Check RDS snapshot", "Verify backup"},
		RollbackStrategy: "Restore from state backup",
	}
	output := FormatText(ast, score, nil, narr, false)

	if !strings.Contains(output, narr.Summary) {
		t.Error("missing summary")
	}
	if !strings.Contains(output, narr.RiskAssessment) {
		t.Error("missing risk assessment")
	}
	if !strings.Contains(output, narr.Recommendations[0]) || !strings.Contains(output, narr.Recommendations[1]) {
		t.Error("missing recommendations")
	}
	if !strings.Contains(output, narr.RollbackStrategy) {
		t.Error("missing rollback strategy")
	}
}

func TestFormatText_verboseShowsMediumLow(t *testing.T) {
	ast := &parser.PlanAST{TerraformVersion: "1.0", Changes: []parser.ResourceChange{
		{Address: "low-resource", Type: "a", Action: parser.ActionUpdate},
		{Address: "med-resource", Type: "b", Action: parser.ActionUpdate},
	}}
	score := &analyzer.PlanScore{
		Overall: analyzer.RiskScore{Score: 40, Tier: analyzer.TierMedium},
		Counts:  map[analyzer.RiskTier]int{analyzer.TierMedium: 1, analyzer.TierLow: 1},
		ResourceScores: []analyzer.ResourceRiskScore{
			{Address: "med-resource", Score: 40, Tier: analyzer.TierMedium},
			{Address: "low-resource", Score: 20, Tier: analyzer.TierLow},
		},
	}

	normal := FormatText(ast, score, nil, nil, false)
	verbose := FormatText(ast, score, nil, nil, true)

	if strings.Contains(normal, "low-resource") {
		t.Error("low-risk resource visible without -v")
	}
	if strings.Contains(verbose, "low-risk change hidden") {
		t.Error("hidden low-risk count shown with -v")
	}
	if !strings.Contains(verbose, "low-resource") || !strings.Contains(verbose, "med-resource") {
		t.Error("verbose output missing resource addresses")
	}
}

func TestFormatText_showsBlastRadiusForCritical(t *testing.T) {
	ast := &parser.PlanAST{TerraformVersion: "1.0", Changes: []parser.ResourceChange{
		{Address: "aws_db_instance.p", Type: "aws_db_instance", Action: parser.ActionDelete},
	}}
	score := &analyzer.PlanScore{
		Overall: analyzer.RiskScore{Score: 90, Tier: analyzer.TierCritical},
		Counts:  map[analyzer.RiskTier]int{analyzer.TierCritical: 1},
		ResourceScores: []analyzer.ResourceRiskScore{
			{Address: "aws_db_instance.p", Score: 90, Tier: analyzer.TierCritical},
		},
	}
	blast := map[string]*analyzer.BlastRadius{
		"aws_db_instance.p": {
			RootAddress:   "aws_db_instance.p",
			DirectDeps:    []analyzer.DependentResource{{Address: "aws_lambda.api", Type: "aws_lambda_function"}},
			TotalAffected: 1,
		},
	}
	output := FormatText(ast, score, blast, nil, false)

	if !strings.Contains(output, "affects  aws_lambda_function: aws_lambda.api") {
		t.Error("missing grouped direct dependent")
	}
	if !strings.Contains(output, "aws_lambda.api") {
		t.Error("missing dependent in blast radius")
	}
}

func TestFormatTextCriticalFanoutExactLayout(t *testing.T) {
	ast := &parser.PlanAST{}
	score := &analyzer.PlanScore{Overall: analyzer.RiskScore{Tier: analyzer.TierCritical, Score: 100}}
	blast := map[string]*analyzer.BlastRadius{}
	for _, address := range []string{"aws_db_instance.primary", "aws_db_instance.alpha", "aws_db_instance.beta"} {
		ast.Changes = append(ast.Changes, parser.ResourceChange{Address: address, Type: "aws_db_instance", Action: parser.ActionDelete})
		score.ResourceScores = append(score.ResourceScores, analyzer.ResourceRiskScore{Address: address, Action: parser.ActionDelete, Tier: analyzer.TierCritical, Score: 100})
	}
	for i := range 11 {
		address := fmt.Sprintf("aws_instance.low%d", i)
		ast.Changes = append(ast.Changes, parser.ResourceChange{Address: address, Type: "aws_instance", Action: parser.ActionUpdate})
		score.ResourceScores = append(score.ResourceScores, analyzer.ResourceRiskScore{Address: address, Action: parser.ActionUpdate, Tier: analyzer.TierLow, Score: 10})
	}
	deps := func(prefix string, n int) []analyzer.DependentResource {
		result := make([]analyzer.DependentResource, n)
		for i := range result {
			result[i] = analyzer.DependentResource{Address: fmt.Sprintf("aws_lambda_function.%s%d", prefix, i), Type: "aws_lambda_function"}
		}
		return result
	}
	blast["aws_db_instance.primary"] = &analyzer.BlastRadius{
		DirectDeps: deps("direct", 6),
		TransitiveDeps: []analyzer.DependentResource{
			{Address: "aws_lambda_function.transitive0", Type: "aws_lambda_function"},
			{Address: "aws_lambda_function.transitive1", Type: "aws_lambda_function"},
			{Address: "aws_lambda_function.transitive2", Type: "aws_lambda_function"},
		},
	}
	blast["aws_db_instance.alpha"] = &analyzer.BlastRadius{DirectDeps: []analyzer.DependentResource{{Address: "aws_lambda_function.alpha_dependent", Type: "aws_lambda_function"}}}
	blast["aws_db_instance.beta"] = &analyzer.BlastRadius{DirectDeps: []analyzer.DependentResource{{Address: "aws_lambda_function.beta_dependent", Type: "aws_lambda_function"}}}

	want := "        ▄▄▄▄▄▄▄▄▄▄▄▄\n" +
		"     ▄██▀▀▀      ▀▀▀██▄▄      CRITICAL  100/100   Out of control.\n" +
		"   ▄██▀  ▄██▀▀▀███▄  ▀███     ████████████████████████████████████████████\n" +
		"   ███  ▀██▄▄▄▄  ███   ██\n" +
		"    ▀██▄  ▀▀▀▀  ▄██▀  ▄██     3 delete   11 update\n" +
		"      ▀▀▀██████▀▀▀  ▄██▀      11 dependents affected\n" +
		"        ▄▄▄▄▄▄▄▄▄█▀▀▀\n\n" +
		"  delete   aws_db_instance.primary                                critical 100\n" +
		"           affects  aws_lambda_function: direct0, direct1, direct2, direct3,\n" +
		"                    direct4, direct5\n" +
		"           then     aws_lambda_function: transitive0, transitive1,\n" +
		"                    transitive2\n\n" +
		"  delete   aws_db_instance.alpha                                  critical 100\n" +
		"           affects  aws_lambda_function: alpha_dependent\n\n" +
		"  delete   aws_db_instance.beta                                   critical 100\n" +
		"           affects  aws_lambda_function: beta_dependent\n\n" +
		"  11 low-risk changes hidden, use -v to show\n\n" +
		"  next: confirm a restorable backup of aws_db_instance.primary,\n" +
		"        aws_db_instance.alpha, aws_db_instance.beta\n"
	if got := FormatText(ast, score, blast, nil, false, false); got != want {
		t.Fatalf("full critical layout differs\nwant:\n%q\ngot:\n%q", want, got)
	}
}

func TestFormatTextLongWordsStayWhole(t *testing.T) {
	address := "aws_instance." + strings.Repeat("x", 90)
	message := strings.Repeat("word", 20)
	ast := &parser.PlanAST{Changes: []parser.ResourceChange{{Address: address, Type: "aws_instance", Action: parser.ActionUpdate}}}
	score := &analyzer.PlanScore{
		Overall:        analyzer.RiskScore{Tier: analyzer.TierHigh, Score: 60},
		ResourceScores: []analyzer.ResourceRiskScore{{Address: address, Action: parser.ActionUpdate, Tier: analyzer.TierHigh, Score: 60}},
		Findings:       []analyzer.Finding{{Address: address, Severity: "high", Message: message}},
	}
	out := FormatText(ast, score, nil, nil, false, false)
	if !strings.Contains(out, "  update   "+address+"\n           high 60") {
		t.Fatalf("long address should stay intact and move risk to its own row: %s", out)
	}
	if !strings.Contains(out, "high     "+message+"\n") {
		t.Fatalf("long finding word was split: %s", out)
	}
}

func TestFormatTextNarrativeKeepsOriginalLines(t *testing.T) {
	narr := &ai.Narrative{Provider: "claude", Summary: "1. First step.\n2. Second step.", RiskAssessment: "Line one\rline two\tline three\x00!"}
	out := FormatText(&parser.PlanAST{}, &analyzer.PlanScore{Overall: analyzer.RiskScore{Tier: analyzer.TierLow, Score: 20}}, nil, narr, false, false)
	for _, want := range []string{"  AI analysis (claude)\n", "    1. First step.\n    2. Second step.\n", "    Line one line two line three!\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing narrative lines %q in:\n%s", want, out)
		}
	}
}

func TestFormatJSON_validStructure(t *testing.T) {
	ast := &parser.PlanAST{TerraformVersion: "1.7.2", Changes: []parser.ResourceChange{
		{Address: "a", Type: "aws_s3_bucket", Action: parser.ActionCreate},
	}}
	score := &analyzer.PlanScore{
		Overall: analyzer.RiskScore{Score: 10, Tier: analyzer.TierLow},
		Counts:  map[analyzer.RiskTier]int{analyzer.TierLow: 1},
		ResourceScores: []analyzer.ResourceRiskScore{
			{Address: "a", Score: 10, Tier: analyzer.TierLow},
		},
	}
	output, err := FormatJSON(ast, score, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid([]byte(output)) {
		t.Fatal("output is not valid JSON")
	}
	var parsed struct {
		TerraformVersion string             `json:"terraform_version"`
		OverallRisk      analyzer.RiskScore `json:"overall_risk"`
		ResourceRisks    []json.RawMessage  `json:"resource_risks"`
	}
	if err := json.Unmarshal([]byte(output), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.TerraformVersion != "1.7.2" {
		t.Errorf("version = %q", parsed.TerraformVersion)
	}
	if parsed.OverallRisk.Score != 10 {
		t.Errorf("score = %.0f", parsed.OverallRisk.Score)
	}
	if len(parsed.ResourceRisks) != 1 {
		t.Errorf("resource_risks = %d", len(parsed.ResourceRisks))
	}
}

func TestFormatJSON_includesNarrative(t *testing.T) {
	ast := &parser.PlanAST{TerraformVersion: "1.0"}
	score := &analyzer.PlanScore{
		Overall: analyzer.RiskScore{Score: 10, Tier: analyzer.TierLow},
		Counts:  map[analyzer.RiskTier]int{},
	}
	narr := &ai.Narrative{Summary: "test narrative"}
	output, err := FormatJSON(ast, score, nil, narr)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output, `test narrative`) {
		t.Error("narrative not in JSON output")
	}
}

func TestFormatMarkdown_showsActionTable(t *testing.T) {
	ast := &parser.PlanAST{
		TerraformVersion: "1.7.2",
		Changes: []parser.ResourceChange{
			{Address: "a", Type: "aws_s3_bucket", Action: parser.ActionCreate},
			{Address: "b", Type: "aws_s3_bucket", Action: parser.ActionDelete},
		},
	}
	score := &analyzer.PlanScore{
		Overall: analyzer.RiskScore{Score: 75, Tier: analyzer.TierHigh},
		Counts:  map[analyzer.RiskTier]int{analyzer.TierHigh: 1},
		ResourceScores: []analyzer.ResourceRiskScore{
			{Address: "b", Score: 75, Tier: analyzer.TierHigh},
		},
	}
	narr := &ai.Narrative{
		Summary:          "markdown summary",
		RiskAssessment:   "markdown assessment",
		Recommendations:  []string{"action one"},
		CriticalChanges:  []string{"delete of b is critical"},
		RollbackStrategy: "restore from snapshot",
	}
	output := FormatMarkdown(ast, score, nil, narr)

	if !strings.HasPrefix(output, "## 🌀") {
		t.Error("missing header")
	}
	if !strings.Contains(output, "1.7.2") {
		t.Error("missing terraform version")
	}
	if !strings.Contains(output, "| create") || !strings.Contains(output, "| delete") {
		t.Error("missing action table")
	}
	if !strings.Contains(output, "markdown summary") {
		t.Error("missing narrative text")
	}
	if !strings.Contains(output, "Critical Changes") {
		t.Error("missing critical changes section")
	}
	if !strings.Contains(output, "| critical") {
		t.Error("missing risk breakdown table")
	}
}

func TestFormatText_showsHeaderAndRisk(t *testing.T) {
	ast := &parser.PlanAST{
		TerraformVersion: "1.7.2",
		Changes: []parser.ResourceChange{
			{Address: "a", Type: "aws_s3_bucket", Action: parser.ActionCreate},
			{Address: "b", Type: "aws_s3_bucket", Action: parser.ActionDelete},
		},
	}
	score := &analyzer.PlanScore{
		Overall: analyzer.RiskScore{Score: 85, Tier: analyzer.TierCritical},
		Counts:  map[analyzer.RiskTier]int{analyzer.TierCritical: 1},
		ResourceScores: []analyzer.ResourceRiskScore{
			{Address: "b", Action: parser.ActionDelete, Score: 85, Tier: analyzer.TierCritical},
		},
	}
	output := FormatText(ast, score, nil, nil, false)

	if !strings.Contains(output, "CRITICAL  85/100") {
		t.Error("missing risk badge")
	}
	if !strings.Contains(output, "1 delete") || !strings.Contains(output, "1 create") {
		t.Error("missing resource action counts")
	}
}

func TestFormattersGroupUnevaluatedRulesByResource(t *testing.T) {
	ast := &parser.PlanAST{TerraformVersion: "1.16.6"}
	score := &analyzer.PlanScore{UnevaluatedRules: []config.UnevaluatedRule{
		{RuleID: "AWS-S3-002", Address: "aws_s3_bucket_policy.public", Paths: []string{"policy"}},
		{RuleID: "AWS-S3-001", Address: "aws_s3_bucket_policy.public", Paths: []string{"policy", "region"}},
	}}
	wantLine := "aws_s3_bucket_policy.public: policy, region are unknown until apply; not evaluated: AWS-S3-001, AWS-S3-002"

	text := FormatText(ast, score, nil, nil, false)
	if !strings.Contains(text, "not evaluated\n") || !strings.Contains(text, "aws_s3_bucket_policy.public: policy, region are unknown until apply; not") || !strings.Contains(text, "evaluated: AWS-S3-001, AWS-S3-002") {
		t.Fatalf("text output missing grouped unevaluated rules: %s", text)
	}
	markdown := FormatMarkdown(ast, score, nil, nil)
	if !strings.Contains(markdown, "### Not evaluated") || !strings.Contains(markdown, wantLine) || strings.Count(markdown, "not evaluated:") != 1 {
		t.Fatalf("markdown output missing grouped unevaluated rules: %s", markdown)
	}

	jsonOutput, err := FormatJSON(ast, score, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		UnevaluatedRules []config.UnevaluatedRule `json:"unevaluated_rules"`
	}
	if err := json.Unmarshal([]byte(jsonOutput), &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.UnevaluatedRules) != 2 || parsed.UnevaluatedRules[0].RuleID != "AWS-S3-002" || len(parsed.UnevaluatedRules[0].Paths) != 1 || parsed.UnevaluatedRules[0].Paths[0] != "policy" || parsed.UnevaluatedRules[1].Paths[0] != "policy" || parsed.UnevaluatedRules[1].Paths[1] != "region" {
		t.Fatalf("JSON unevaluated_rules = %#v", parsed.UnevaluatedRules)
	}
}

func TestFormattersOmitEmptyUnevaluatedSectionAndKeepJSONArray(t *testing.T) {
	ast := &parser.PlanAST{}
	score := &analyzer.PlanScore{}
	if text := FormatText(ast, score, nil, nil, false); strings.Contains(text, "not evaluated\n") {
		t.Fatalf("text shows empty unevaluated section: %s", text)
	}
	if markdown := FormatMarkdown(ast, score, nil, nil); strings.Contains(markdown, "Not evaluated") {
		t.Fatalf("markdown shows empty unevaluated section: %s", markdown)
	}
	jsonOutput, err := FormatJSON(ast, score, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]json.RawMessage
	if err := json.Unmarshal([]byte(jsonOutput), &parsed); err != nil {
		t.Fatal(err)
	}
	if got := string(parsed["unevaluated_rules"]); got != "[]" {
		t.Fatalf("unevaluated_rules = %s, want []", got)
	}
}

func TestFormattersShowPolicyFindings(t *testing.T) {
	ast := &parser.PlanAST{TerraformVersion: "1.7.2", Changes: []parser.ResourceChange{{Address: "aws_security_group.open_ssh_world", Type: "aws_security_group", Action: parser.ActionCreate}}}
	score := &analyzer.PlanScore{
		Overall:        analyzer.RiskScore{Score: 85, Tier: analyzer.TierCritical},
		Counts:         map[analyzer.RiskTier]int{analyzer.TierCritical: 1},
		ResourceScores: []analyzer.ResourceRiskScore{{Address: "aws_security_group.open_ssh_world", Action: parser.ActionCreate, Tier: analyzer.TierCritical, Score: 85}},
		Findings:       []analyzer.Finding{{RuleID: "AWS-SG-001", Severity: "critical", Address: "aws_security_group.open_ssh_world", Message: "SSH is open to the internet.", Remediation: "Restrict SSH access."}},
	}

	text := FormatText(ast, score, nil, nil, false)
	if !strings.Contains(text, "AWS-SG-001") || !strings.Contains(text, "SSH is open to the internet.") || !strings.Contains(text, "fix: Restrict SSH access.") {
		t.Fatalf("text output missing finding: %s", text)
	}

	markdown := FormatMarkdown(ast, score, nil, nil)
	if !strings.Contains(markdown, "### Policy Findings") || !strings.Contains(markdown, "| Severity | Rule | Resource | Message | Fix |") || !strings.Contains(markdown, "AWS-SG-001") {
		t.Fatalf("markdown output missing finding: %s", markdown)
	}

	jsonOutput, err := FormatJSON(ast, score, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Findings []analyzer.Finding `json:"findings"`
	}
	if err := json.Unmarshal([]byte(jsonOutput), &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Findings) != 1 || parsed.Findings[0].RuleID != "AWS-SG-001" {
		t.Fatalf("JSON findings = %#v", parsed.Findings)
	}
}

func TestTierArtExact(t *testing.T) {
	cases := []struct {
		tier analyzer.RiskTier
		want []string
	}{
		{analyzer.TierLow, []string{"", "", "      ▄   ▄██████▄", "      █  ▀██▄▄  ███", "      ▀█▄▄    ▄▄██▀", "         ▀▀▀▀▀▀▀▀"}},
		{analyzer.TierMedium, []string{"", "       ▄▄▀▀", "     ▄█  ▄██▀▀▀███▄", "     █▄  ██▄▄▄▄  ███", "     ▀█▄▄ ▀▀▀▀  ▄██▀", "       ▀▀██████▀▀▀"}},
		{analyzer.TierHigh, []string{"        ▄▄▄▄▄▄▄▄▄▄", "     ▄██▀▀▀    ▀▀▀██▄", "    ██▀  ▄██▀▀▀███▄ ▀█▄", "    ██   ██▄▄▄▄  ███ ██", "    ▀██▄  ▀▀▀▀  ▄██▀ █▀", "      ▀▀▀███████▀▀  ▀"}},
		{analyzer.TierCritical, []string{"        ▄▄▄▄▄▄▄▄▄▄▄▄", "     ▄██▀▀▀      ▀▀▀██▄▄", "   ▄██▀  ▄██▀▀▀███▄  ▀███", "   ███  ▀██▄▄▄▄  ███   ██", "    ▀██▄  ▀▀▀▀  ▄██▀  ▄██", "      ▀▀▀██████▀▀▀  ▄██▀", "        ▄▄▄▄▄▄▄▄▄█▀▀▀"}},
	}
	for _, tc := range cases {
		t.Run(string(tc.tier), func(t *testing.T) {
			if got := tierArt(tc.tier); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("tierArt(%s) = %#v, want %#v", tc.tier, got, tc.want)
			}
		})
	}
}

func TestFormatTextTierHeaderBarAndScorePrecision(t *testing.T) {
	cases := []struct {
		tier  analyzer.RiskTier
		score float64
		mood  string
	}{
		{analyzer.TierLow, 25, "Spinning slowly."},
		{analyzer.TierMedium, 45, "Picking up speed."},
		{analyzer.TierHigh, 84.6, "Spinning fast."},
		{analyzer.TierCritical, 100, "Out of control."},
	}
	for _, tc := range cases {
		t.Run(string(tc.tier), func(t *testing.T) {
			out := FormatText(&parser.PlanAST{}, &analyzer.PlanScore{Overall: analyzer.RiskScore{Tier: tc.tier, Score: tc.score}}, nil, nil, false, false)
			lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
			if len(lines) < len(tierArt(tc.tier)) {
				t.Fatalf("illustration has %d lines, want %d: %s", len(lines), len(tierArt(tc.tier)), out)
			}
			right := func(row int) string {
				runes := []rune(lines[row])
				if len(runes) <= 30 {
					return ""
				}
				return strings.TrimSpace(string(runes[30:]))
			}
			badge := strings.ToUpper(string(tc.tier))
			if !strings.Contains(right(1), badge) || !strings.Contains(right(1), formatScore(tc.score)+"/100") || !strings.Contains(right(1), tc.mood) {
				t.Errorf("tier, score, and mood not on side row 1: %q", lines[1])
			}
			if got := runeLen(lines[1][:strings.Index(lines[1], badge)]); got != 30 {
				t.Errorf("header begins at rune %d, want 30", got)
			}
			if got := right(2); !strings.HasPrefix(got, "█") || runeLen(got) != 44 {
				t.Errorf("bar not on side row 2: %q", lines[2])
			}
			if right(3) != "" {
				t.Errorf("side row 3 must be blank, got %q", lines[3])
			}
			if !strings.Contains(right(4), "No changes") || !strings.Contains(right(5), "No dependents, no findings.") {
				t.Errorf("actions and summary not on side rows 4 and 5: %q / %q", lines[4], lines[5])
			}
		})
	}
}

func TestFormatTextActionOrderAndNoChanges(t *testing.T) {
	ast := &parser.PlanAST{Changes: []parser.ResourceChange{
		{Address: "create.r", Action: parser.ActionCreate},
		{Address: "update.r", Action: parser.ActionUpdate},
		{Address: "replace.r", Action: parser.ActionReplace},
		{Address: "delete.r", Action: parser.ActionDelete},
	}}
	score := &analyzer.PlanScore{Overall: analyzer.RiskScore{Tier: analyzer.TierHigh, Score: 60}, ResourceScores: []analyzer.ResourceRiskScore{
		{Address: "create.r", Action: parser.ActionCreate, Tier: analyzer.TierLow},
		{Address: "update.r", Action: parser.ActionUpdate, Tier: analyzer.TierMedium},
		{Address: "replace.r", Action: parser.ActionReplace, Tier: analyzer.TierHigh},
		{Address: "delete.r", Action: parser.ActionDelete, Tier: analyzer.TierCritical},
	}}
	out := FormatText(ast, score, nil, nil, false, false)
	positions := []int{strings.Index(out, "1 delete"), strings.Index(out, "1 replace"), strings.Index(out, "1 update"), strings.Index(out, "1 create")}
	for i, pos := range positions {
		if pos < 0 {
			t.Errorf("action summary missing ordered action %d: %s", i, out)
		}
		if i > 0 && pos < positions[i-1] {
			t.Errorf("action summary is not in required order: %s", out)
		}
	}
	empty := FormatText(&parser.PlanAST{}, &analyzer.PlanScore{}, nil, nil, false, false)
	if !strings.Contains(empty, "No changes") || !strings.Contains(empty, "next: nothing to apply") {
		t.Fatalf("empty plan output missing no-change copy: %s", empty)
	}
}

func TestFormatTextVisibilityAndLowFindings(t *testing.T) {
	ast := &parser.PlanAST{Changes: []parser.ResourceChange{
		{Address: "high.first", Action: parser.ActionUpdate},
		{Address: "low.finding", Action: parser.ActionCreate},
		{Address: "low.hidden", Action: parser.ActionCreate},
		{Address: "noop.resource", Action: parser.ActionNoOp},
		{Address: "read.resource", Action: parser.ActionRead},
	}}
	score := &analyzer.PlanScore{Overall: analyzer.RiskScore{Tier: analyzer.TierHigh, Score: 60}, ResourceScores: []analyzer.ResourceRiskScore{
		{Address: "high.first", Action: parser.ActionUpdate, Tier: analyzer.TierHigh, Score: 60},
		{Address: "low.finding", Action: parser.ActionCreate, Tier: analyzer.TierLow, Score: 10},
		{Address: "low.hidden", Action: parser.ActionCreate, Tier: analyzer.TierLow, Score: 10},
	}, Findings: []analyzer.Finding{{Address: "low.finding", RuleID: "LOW-001", Severity: "low", Message: "Keep this low-risk finding."}}}
	normal := FormatText(ast, score, nil, nil, false, false)
	if !strings.Contains(normal, "high.first") || !strings.Contains(normal, "low.finding") || strings.Contains(normal, "low.hidden") {
		t.Fatalf("normal output has incorrect visibility: %s", normal)
	}
	if !strings.Contains(normal, "1 low-risk change hidden, use -v to show") {
		t.Fatalf("hidden low-risk count missing: %s", normal)
	}
	if strings.Index(normal, "high.first") > strings.Index(normal, "low.finding") {
		t.Fatalf("resource input order changed: %s", normal)
	}
	if strings.Contains(normal, "noop.resource") || strings.Contains(normal, "read.resource") {
		t.Fatalf("no-op/read change shown: %s", normal)
	}
	verbose := FormatText(ast, score, nil, nil, true, false)
	if !strings.Contains(verbose, "low.hidden") {
		t.Fatalf("verbose output omitted low-risk resource: %s", verbose)
	}
}

func TestFormatTextGroupsAndCapsDependents(t *testing.T) {
	address := `module.app.aws_lambda_function.worker["key.with.dot"]`
	ast := &parser.PlanAST{Changes: []parser.ResourceChange{
		{Address: "aws_db_instance.primary", Type: "aws_db_instance", Action: parser.ActionDelete},
		{Address: "aws_db_instance.alpha", Type: "aws_db_instance", Action: parser.ActionReplace},
	}}
	score := &analyzer.PlanScore{Overall: analyzer.RiskScore{Tier: analyzer.TierCritical, Score: 100}, ResourceScores: []analyzer.ResourceRiskScore{
		{Address: "aws_db_instance.primary", Action: parser.ActionDelete, Tier: analyzer.TierCritical, Score: 100},
		{Address: "aws_db_instance.alpha", Action: parser.ActionReplace, Tier: analyzer.TierHigh, Score: 90},
	}}
	direct := make([]analyzer.DependentResource, 0, 12)
	for i := range 11 {
		direct = append(direct, analyzer.DependentResource{Address: fmt.Sprintf("aws_lambda_function.direct%d", i), Type: "aws_lambda_function"})
	}
	direct = append(direct, analyzer.DependentResource{Address: address, Type: "aws_lambda_function"})
	blast := map[string]*analyzer.BlastRadius{
		"aws_db_instance.primary": {
			DirectDeps:     direct,
			TransitiveDeps: []analyzer.DependentResource{{Address: "module.app.aws_sqs_queue.later[\"a.b\"]", Type: "aws_sqs_queue"}},
		},
		"aws_db_instance.alpha": {DirectDeps: []analyzer.DependentResource{{Address: "aws_lambda_function.direct0", Type: "aws_lambda_function"}}},
	}
	out := FormatText(ast, score, blast, nil, false, false)
	for _, want := range []string{"affects  aws_lambda_function:", "then     module.app.aws_sqs_queue:", "and 2 more, use -v to show"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing dependency display %q: %s", want, out)
		}
	}
	if strings.Contains(out, address) {
		t.Fatal("the 12th direct dependent should be hidden without -v")
	}
	verbose := FormatText(ast, score, blast, nil, true, false)
	if !strings.Contains(verbose, `module.app.aws_lambda_function: worker["key.with.dot"]`) || !strings.Contains(verbose, `module.app.aws_sqs_queue: later["a.b"]`) || strings.Contains(verbose, "use -v to show") {
		t.Fatalf("verbose dependencies missing or capped: %s", verbose)
	}
}

func TestFormatTextUnevaluatedAndNextSteps(t *testing.T) {
	ast := &parser.PlanAST{Changes: []parser.ResourceChange{{Address: "aws_instance.low", Type: "aws_instance", Action: parser.ActionUpdate}}}
	score := &analyzer.PlanScore{Overall: analyzer.RiskScore{Tier: analyzer.TierLow, Score: 20}, ResourceScores: []analyzer.ResourceRiskScore{{Address: "aws_instance.low", Action: parser.ActionUpdate, Tier: analyzer.TierLow, Score: 20}}, UnevaluatedRules: []config.UnevaluatedRule{{Address: "aws_instance.low", RuleID: "AWS-EC2-001", Paths: []string{"instance_type"}}}}
	out := FormatText(ast, score, nil, nil, false, false)
	if strings.Contains(out, "aws_instance.low ") {
		t.Fatal("low-risk resource with only an unevaluated rule should remain hidden")
	}
	if !strings.Contains(out, "not evaluated\n") || !strings.Contains(out, "aws_instance.low: instance_type is unknown until apply; not evaluated:") || !strings.Contains(out, "AWS-EC2-001") || !strings.Contains(out, "next: check the values marked not evaluated before applying") {
		t.Fatalf("unevaluated rule or next step missing: %s", out)
	}
	if strings.Index(out, "not evaluated\n") > strings.Index(out, "next:") {
		t.Fatalf("unevaluated section is after next steps: %s", out)
	}
}

func TestFormatTextNextStepsForBackupFindingsAndEmptyPlans(t *testing.T) {
	ast := &parser.PlanAST{Changes: []parser.ResourceChange{
		{Address: "aws_db_instance.primary", Type: "aws_db_instance", Action: parser.ActionDelete},
		{Address: "aws_s3_bucket.logs", Type: "aws_s3_bucket", Action: parser.ActionDelete},
		{Address: "aws_security_group.web", Type: "aws_security_group", Action: parser.ActionUpdate},
	}}
	score := &analyzer.PlanScore{Overall: analyzer.RiskScore{Tier: analyzer.TierCritical, Score: 100}, ResourceScores: []analyzer.ResourceRiskScore{
		{Address: "aws_db_instance.primary", Action: parser.ActionDelete, Tier: analyzer.TierCritical, Score: 100},
		{Address: "aws_s3_bucket.logs", Action: parser.ActionDelete, Tier: analyzer.TierCritical, Score: 100},
		{Address: "aws_security_group.web", Action: parser.ActionUpdate, Tier: analyzer.TierHigh, Score: 60},
	}, Findings: []analyzer.Finding{{Address: "aws_security_group.web", RuleID: "SG-1", Severity: "high", Message: "Finding one."}}}
	out := FormatText(ast, score, nil, nil, false, false)
	for _, want := range []string{"confirm a restorable backup of aws_db_instance.primary", "aws_s3_bucket.logs", "fix the finding above and plan again"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing next step %q: %s", want, out)
		}
	}
	if strings.Contains(out, "plan is safe") || strings.Contains(out, "no risk") {
		t.Fatalf("output makes a safety claim: %s", out)
	}
	noBackup := FormatText(&parser.PlanAST{Changes: []parser.ResourceChange{{Address: "aws_security_group.deleted", Type: "aws_security_group", Action: parser.ActionDelete}}}, &analyzer.PlanScore{Overall: analyzer.RiskScore{Tier: analyzer.TierHigh, Score: 60}, ResourceScores: []analyzer.ResourceRiskScore{{Address: "aws_security_group.deleted", Action: parser.ActionDelete, Tier: analyzer.TierHigh, Score: 60}}}, nil, nil, false, false)
	if strings.Contains(noBackup, "confirm a restorable backup") || !strings.Contains(noBackup, "review the high-risk changes above before applying") {
		t.Fatalf("security group deletion has inappropriate backup guidance: %s", noBackup)
	}
	noChanges := FormatText(&parser.PlanAST{}, &analyzer.PlanScore{Overall: analyzer.RiskScore{Tier: analyzer.TierCritical, Score: 100}, Findings: []analyzer.Finding{{RuleID: "X", Severity: "critical", Message: "x"}}, UnevaluatedRules: []config.UnevaluatedRule{{RuleID: "Y", Address: "x"}}}, nil, nil, false, false)
	if strings.Contains(noChanges, "fix the") || !strings.Contains(noChanges, "next: nothing to apply") {
		t.Fatalf("empty plan must replace all other next steps: %s", noChanges)
	}
}

func TestFormatTextLLMNarrativeWrappingSanitizationAndLongAddress(t *testing.T) {
	address := "aws_db_instance." + strings.Repeat("x", 90)
	ast := &parser.PlanAST{Changes: []parser.ResourceChange{{Address: address, Type: "aws_db_instance", Action: parser.ActionUpdate}}}
	score := &analyzer.PlanScore{
		Overall:          analyzer.RiskScore{Tier: analyzer.TierHigh, Score: 84.6},
		ResourceScores:   []analyzer.ResourceRiskScore{{Address: address, Action: parser.ActionUpdate, Tier: analyzer.TierHigh, Score: 84.6}},
		Findings:         []analyzer.Finding{{Address: address, RuleID: "AWS-DB-001", Severity: "high", Message: strings.Repeat("界 description ", 8) + "\x1b[31m\t", Remediation: "fix\x00 this"}},
		UnevaluatedRules: []config.UnevaluatedRule{{Address: address, RuleID: "AWS-DB-002", Paths: []string{"unknown\x00path"}}},
	}
	narr := &ai.Narrative{Provider: "claude", Summary: "LLM summary with\x1b[31m controls", RiskAssessment: "Assessment text", Recommendations: []string{"Recommendation text"}, RollbackStrategy: "Rollback text"}
	out := FormatText(ast, score, nil, narr, false, false)
	for _, want := range []string{"AI analysis (claude)", "LLM summary with[31m controls", "Assessment text", "Recommendation text", "Rollback text", "84.6"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output: %s", want, out)
		}
	}
	if strings.ContainsAny(out, "\x1b\x00\t") {
		t.Fatalf("control character leaked: %q", out)
	}
	if !strings.Contains(out, address) || !strings.Contains(out, "           high 84.6") {
		t.Fatalf("long address was split or risk was lost: %s", out)
	}
	for i, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		for _, r := range line {
			if r < 0x20 || r == 0x7f {
				t.Errorf("line %d contains control rune %U", i+1, r)
			}
		}
		if got := len([]rune(line)); got > 78 && !strings.Contains(line, address) {
			t.Errorf("line %d has %d runes (>78) without an overlong address: %q", i+1, got, line)
		}
		if strings.TrimRight(line, " \t") != line {
			t.Errorf("line %d has trailing whitespace: %q", i+1, line)
		}
	}
	if strings.Contains(out, "rule-based") || strings.Contains(out, "Actionable recommendations") {
		t.Fatalf("legacy rule-based analysis was rendered: %s", out)
	}
}

func TestFormatTextStripsPlanAndConfigControls(t *testing.T) {
	address := "aws_lambda_function.web\x1b[31m"
	ast := &parser.PlanAST{Changes: []parser.ResourceChange{{Address: address, Type: "aws_lambda_function", Action: parser.ActionCreate}}}
	score := &analyzer.PlanScore{
		Overall:          analyzer.RiskScore{Tier: analyzer.TierLow, Score: 10},
		ResourceScores:   []analyzer.ResourceRiskScore{{Address: address, Action: parser.ActionCreate, Tier: analyzer.TierLow, Score: 10}},
		Findings:         []analyzer.Finding{{Address: address, RuleID: "RULE-1", Severity: "low", Message: "line one\nline two"}},
		UnevaluatedRules: []config.UnevaluatedRule{{Address: address, RuleID: "RULE-2", Paths: []string{"ingress\x00ports"}}},
	}
	out := FormatText(ast, score, nil, nil, false, false)
	if strings.ContainsAny(out, "\x1b\x00\t\r") || !strings.Contains(out, "aws_lambda_function.web[31m") || !strings.Contains(out, "line one line two") || !strings.Contains(out, "ingressports") {
		t.Fatalf("control characters were not removed from input: %q", out)
	}
}

func TestFormatTextHighRDSUpdateWithoutFindings(t *testing.T) {
	ast := &parser.PlanAST{Changes: []parser.ResourceChange{{Address: "aws_db_instance.primary", Type: "aws_db_instance", Action: parser.ActionUpdate}}}
	score := &analyzer.PlanScore{Overall: analyzer.RiskScore{Tier: analyzer.TierHigh, Score: 60}, ResourceScores: []analyzer.ResourceRiskScore{{Address: "aws_db_instance.primary", Action: parser.ActionUpdate, Tier: analyzer.TierHigh, Score: 60}}}
	out := FormatText(ast, score, nil, nil, false, false)
	if !strings.Contains(out, "update   aws_db_instance.primary") || !strings.Contains(out, "high 60") || !strings.Contains(out, "No dependents, no findings.") || !strings.Contains(out, "review the high-risk changes above before applying") {
		t.Fatalf("high-risk RDS update without findings rendered incorrectly: %s", out)
	}
	if strings.Contains(out, "policy finding") {
		t.Fatalf("unexpected policy finding: %s", out)
	}
}

func TestFormatTextPluralFindingNextStep(t *testing.T) {
	ast := &parser.PlanAST{Changes: []parser.ResourceChange{{Address: "aws_security_group.web", Type: "aws_security_group", Action: parser.ActionUpdate}}}
	score := &analyzer.PlanScore{
		Overall:        analyzer.RiskScore{Tier: analyzer.TierHigh, Score: 60},
		ResourceScores: []analyzer.ResourceRiskScore{{Address: "aws_security_group.web", Action: parser.ActionUpdate, Tier: analyzer.TierHigh, Score: 60}},
		Findings:       []analyzer.Finding{{Address: "aws_security_group.web", RuleID: "SG-1", Severity: "high", Message: "First."}, {Address: "aws_security_group.web", RuleID: "SG-2", Severity: "high", Message: "Second."}},
	}
	out := FormatText(ast, score, nil, nil, false, false)
	if !strings.Contains(out, "2 policy findings") || !strings.Contains(out, "fix the 2 findings above and plan again") {
		t.Fatalf("plural finding copy is incorrect: %s", out)
	}
}

func TestFormatTextColorDoesNotChangeLayout(t *testing.T) {
	ast := &parser.PlanAST{Changes: []parser.ResourceChange{{Address: "aws_db_instance.p", Type: "aws_db_instance", Action: parser.ActionDelete}}}
	score := &analyzer.PlanScore{Overall: analyzer.RiskScore{Tier: analyzer.TierCritical, Score: 90}, ResourceScores: []analyzer.ResourceRiskScore{{Address: "aws_db_instance.p", Action: parser.ActionDelete, Tier: analyzer.TierCritical, Score: 90}}}
	plain := FormatText(ast, score, nil, nil, false, false)
	colored := FormatText(ast, score, nil, nil, false, true)
	if !strings.Contains(colored, "\x1b[31mdelete") || !strings.Contains(colored, "\x1b[31m") || !strings.Contains(colored, "\x1b[2m") || !strings.Contains(colored, "\x1b[1maws_db_instance.p\x1b[0m") {
		t.Fatalf("ANSI tier, action, dim, or bold address styling missing: %q", colored)
	}
	if got := stripANSI(colored); got != plain {
		t.Fatalf("color changed layout\nplain:\n%s\ncolored without ANSI:\n%s", plain, got)
	}
	for _, tc := range []struct {
		tier analyzer.RiskTier
		code string
	}{{analyzer.TierCritical, "31"}, {analyzer.TierHigh, "93"}, {analyzer.TierMedium, "33"}, {analyzer.TierLow, "32"}} {
		out := FormatText(&parser.PlanAST{}, &analyzer.PlanScore{Overall: analyzer.RiskScore{Tier: tc.tier, Score: 30}}, nil, nil, false, true)
		if !strings.Contains(out, tc.code+"m") {
			t.Errorf("%s output missing ANSI color %s: %q", tc.tier, tc.code, out)
		}
	}
}

func TestFormatTextColorRoles(t *testing.T) {
	for _, tier := range []analyzer.RiskTier{analyzer.TierLow, analyzer.TierMedium, analyzer.TierHigh, analyzer.TierCritical} {
		colored := renderHeader(tier, 50, "1 update", "Summary", true)
		for _, row := range tierArt(tier) {
			if row = strings.TrimRight(row, " "); row != "" && !strings.Contains(colored, tierStyle(tier, row, true)) {
				t.Errorf("%s spiral row is not entirely tier-colored: %q", tier, row)
			}
		}
	}
	ast := &parser.PlanAST{Changes: []parser.ResourceChange{
		{Address: "aws_db_instance.primary", Type: "aws_db_instance", Action: parser.ActionDelete},
		{Address: "aws_instance.replace", Type: "aws_instance", Action: parser.ActionReplace},
		{Address: "aws_instance.update", Type: "aws_instance", Action: parser.ActionUpdate},
		{Address: "aws_instance.create", Type: "aws_instance", Action: parser.ActionCreate},
		{Address: "aws_instance.hidden", Type: "aws_instance", Action: parser.ActionUpdate},
	}}
	score := &analyzer.PlanScore{
		Overall: analyzer.RiskScore{Tier: analyzer.TierCritical, Score: 60},
		ResourceScores: []analyzer.ResourceRiskScore{
			{Address: "aws_db_instance.primary", Action: parser.ActionDelete, Tier: analyzer.TierCritical, Score: 60},
			{Address: "aws_instance.replace", Action: parser.ActionReplace, Tier: analyzer.TierHigh, Score: 80},
			{Address: "aws_instance.update", Action: parser.ActionUpdate, Tier: analyzer.TierMedium, Score: 50},
			{Address: "aws_instance.create", Action: parser.ActionCreate, Tier: analyzer.TierMedium, Score: 20},
			{Address: "aws_instance.hidden", Action: parser.ActionUpdate, Tier: analyzer.TierLow, Score: 10},
		},
		Findings: []analyzer.Finding{{Address: "aws_instance.update", RuleID: "RULE-1", Severity: "high", Message: "Finding message.", Remediation: "Fix content."}},
	}
	blast := map[string]*analyzer.BlastRadius{"aws_db_instance.primary": {DirectDeps: []analyzer.DependentResource{{Address: "aws_lambda_function.direct", Type: "aws_lambda_function"}}, TransitiveDeps: []analyzer.DependentResource{{Address: "aws_sqs_queue.later", Type: "aws_sqs_queue"}}}}
	narr := &ai.Narrative{Provider: "test", Summary: "Narrative text."}
	out := FormatText(ast, score, blast, narr, false, true)
	for _, want := range []string{
		"\x1b[31mdelete", "\x1b[93mreplace", "\x1b[33mupdate", "\x1b[32mcreate",
		"\x1b[31m████", "\x1b[2m░", "\x1b[2mOut of control.",
		"\x1b[93mhigh\x1b[0m", "\x1b[32mfix:\x1b[0m Fix content.",
		"\x1b[1maws_db_instance.primary\x1b[0m", "\x1b[2mRULE-1\x1b[0m", "\x1b[2maffects  \x1b[0maws_lambda_function:",
		"\x1b[2mthen     \x1b[0maws_sqs_queue:", "\x1b[32mnext:\x1b[0m", "\x1b[2m1 low-risk change hidden, use -v to show\x1b[0m",
		"    Narrative text.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing color role %q in %q", want, out)
		}
	}
	if strings.Contains(out, "\x1b[2mFinding message.") || strings.Contains(out, "\x1b[2mFix content.") || strings.Contains(out, "\x1b[2mNarrative text.") {
		t.Fatalf("normal text was dimmed: %q", out)
	}
}

func TestFormatTextHeaderSummaryOverflow(t *testing.T) {
	for _, tier := range []analyzer.RiskTier{analyzer.TierLow, analyzer.TierMedium, analyzer.TierHigh, analyzer.TierCritical} {
		for _, tc := range []struct{ words, lines int }{{8, 2}, {15, 3}} {
			t.Run(fmt.Sprintf("%s/%d-lines", tier, tc.lines), func(t *testing.T) {
				summary := strings.TrimSpace(strings.Repeat("summary ", tc.words))
				stats := wrapText(summary, 48)
				if len(stats) != tc.lines {
					t.Fatalf("test summary wrapped into %d lines, want %d", len(stats), tc.lines)
				}
				header := renderHeader(tier, 60, "1 update", summary, false)
				rows := strings.Split(strings.TrimSuffix(header, "\n"), "\n")
				artRows := len(tierArt(tier))
				if tier == analyzer.TierLow || tier == analyzer.TierMedium {
					if rows[0] != "" || rows[1] == "" {
						t.Fatalf("%s should begin with exactly one blank row:\n%s", tier, header)
					}
				} else if rows[0] == "" {
					t.Fatalf("%s unexpectedly begins with a blank row:\n%s", tier, header)
				}
				remaining := max(0, artRows-6)
				wantRows := artRows + max(0, tc.lines-1-remaining)
				if len(rows) != wantRows {
					t.Fatalf("header has %d rows, want %d:\n%s", len(rows), wantRows, header)
				}
				for i, want := range stats {
					row := 5 + i
					if row < artRows {
						runes := []rune(rows[row])
						if len(runes) <= 30 || strings.TrimSpace(string(runes[30:])) != want {
							t.Errorf("summary line %d not beside the remaining art row %d: %q", i+1, row, rows[row])
						}
					} else if !strings.HasPrefix(rows[row], strings.Repeat(" ", 30)) || strings.TrimPrefix(rows[row], strings.Repeat(" ", 30)) != want {
						t.Errorf("summary line %d not continued below art at column 31: %q", i+1, rows[row])
					}
				}
				previousBlank := false
				for i, row := range rows {
					if strings.TrimRight(row, " ") != row {
						t.Errorf("row %d has trailing spaces: %q", i+1, row)
					}
					blank := row == ""
					if blank && previousBlank {
						t.Fatalf("consecutive leading blank rows:\n%s", header)
					}
					previousBlank = blank
				}
			})
		}
	}
}

func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '[' {
			i += 2
			for i < len(s) && (s[i] < '@' || s[i] > '~') {
				i++
			}
			if i < len(s) {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}
