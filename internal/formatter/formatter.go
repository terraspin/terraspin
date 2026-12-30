package formatter

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"unicode"

	"github.com/terraspin/terraspin/internal/ai"
	"github.com/terraspin/terraspin/internal/analyzer"
	"github.com/terraspin/terraspin/internal/config"
	"github.com/terraspin/terraspin/internal/parser"
)

// FormatText renders the compact terminal report.
func FormatText(ast *parser.PlanAST, score *analyzer.PlanScore, blast map[string]*analyzer.BlastRadius, narr *ai.Narrative, verbose bool, colorOptions ...bool) string {
	color := len(colorOptions) > 0 && colorOptions[0]
	var b strings.Builder
	counts := ast.CountByAction()
	actions := actionSummary(counts)
	stats := sideSummary(ast, score, blast)
	tier := score.Overall.Tier
	if tier == "" {
		tier = analyzer.TierLow
	}
	art := tierArt(tier)
	side := make([]string, len(art))
	side[1] = tierStyle(tier, strings.ToUpper(string(tier)), color) + "  " + formatScore(score.Overall.Score) + "/100   " + dim(tierMood(tier), color)
	side[2] = tierStyle(tier, scoreBar(score.Overall.Score), color)
	side[3] = dim(actions, color)
	statLines := wrapText(stats, 48)
	if len(statLines) > 0 {
		side[4] = dim(statLines[0], color)
	}
	for i, row := range art {
		if len(row) < 30 {
			row += strings.Repeat(" ", 30-runeLen(row))
		}
		writeTextLine(&b, row+side[i])
	}
	for _, line := range statLines[1:] {
		writeTextLine(&b, strings.Repeat(" ", 30)+dim(line, color))
	}
	b.WriteByte('\n')

	findingsByAddress := make(map[string][]analyzer.Finding)
	for _, finding := range score.Findings {
		findingsByAddress[finding.Address] = append(findingsByAddress[finding.Address], finding)
	}
	hiddenLow := 0
	for _, rs := range score.ResourceScores {
		if rs.Action == parser.ActionNoOp || rs.Action == parser.ActionRead {
			continue
		}
		findings := findingsByAddress[rs.Address]
		if rs.Tier == analyzer.TierLow && len(findings) == 0 && !verbose {
			hiddenLow++
			continue
		}
		renderResource(&b, rs, findings, blast[rs.Address], verbose, color)
	}
	if hiddenLow > 0 {
		b.WriteByte('\n')
		unit := "changes"
		if hiddenLow == 1 {
			unit = "change"
		}
		writeWrapped(&b, "", fmt.Sprintf("%d low-risk %s hidden, use -v to show", hiddenLow, unit), "", 78, false)
	}

	if groups := config.GroupUnevaluatedRules(score.UnevaluatedRules); len(groups) > 0 {
		b.WriteByte('\n')
		writeTextLine(&b, "not evaluated")
		for _, group := range groups {
			writeWrapped(&b, "  ", group.String(), "  ", 78, false)
		}
	}

	steps := nextSteps(ast, score)
	b.WriteByte('\n')
	for i, step := range steps {
		prefix := "      "
		if i == 0 {
			prefix = "next: "
		}
		writeWrapped(&b, prefix, step, "        ", 78, false)
	}

	if narr != nil && narr.Provider != "" && narr.Provider != "rule-based" {
		b.WriteByte('\n')
		writeTextLine(&b, "AI analysis ("+cleanText(narr.Provider)+")")
		writeNarrativeField(&b, "Summary", narr.Summary, color)
		writeNarrativeField(&b, "Risk assessment", narr.RiskAssessment, color)
		if len(narr.Recommendations) > 0 {
			writeTextLine(&b, "  Recommendations")
			for _, recommendation := range narr.Recommendations {
				writeWrapped(&b, "    - ", recommendation, "      ", 78, color)
			}
		}
		writeNarrativeField(&b, "Rollback strategy", narr.RollbackStrategy, color)
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

func tierArt(tier analyzer.RiskTier) []string {
	switch tier {
	case analyzer.TierLow:
		return []string{"           ||", "           ||", "    .------''------.", "    '-._        _.-'", "        '-.  .-'", "           \\/", "  ------------------"}
	case analyzer.TierCritical:
		return []string{"            .-.", "            |  '-._", "      ______|      '-._", "     |______|       _.-'", "            |  _.-'", "", "  ----------'-'---------"}
	default:
		return []string{"                 //", "       _        //", "      / ''--.._//", "     /         ''--._", "     '-._        _.-'", "  ( (    \\  _.-'   ) )", "  --------\\/----------"}
	}
}

func tierMood(tier analyzer.RiskTier) string {
	switch tier {
	case analyzer.TierLow:
		return "Spinning steady."
	case analyzer.TierMedium:
		return "Wobbling."
	case analyzer.TierCritical:
		return "Fell over."
	default:
		return "Wobbling hard."
	}
}

func actionSummary(counts map[string]int) string {
	var actions []string
	for _, action := range []string{"delete", "replace", "update", "create"} {
		if counts[action] > 0 {
			actions = append(actions, fmt.Sprintf("%d %s", counts[action], action))
		}
	}
	if len(actions) == 0 {
		return "No changes"
	}
	return strings.Join(actions, "   ")
}

func sideSummary(ast *parser.PlanAST, score *analyzer.PlanScore, blast map[string]*analyzer.BlastRadius) string {
	dependents := make(map[string]struct{})
	for _, change := range ast.Changes {
		if change.Action != parser.ActionDelete && change.Action != parser.ActionReplace {
			continue
		}
		if br := blast[change.Address]; br != nil {
			for _, dep := range append(append([]analyzer.DependentResource{}, br.DirectDeps...), br.TransitiveDeps...) {
				dependents[dep.Address] = struct{}{}
			}
		}
	}
	var parts []string
	if n := len(dependents); n > 0 {
		parts = append(parts, fmt.Sprintf("%d %s affected", n, plural(n, "dependent", "dependents")))
	}
	if n := len(score.Findings); n > 0 {
		parts = append(parts, fmt.Sprintf("%d policy %s", n, plural(n, "finding", "findings")))
	}
	if n := len(score.UnevaluatedRules); n > 0 {
		parts = append(parts, fmt.Sprintf("%d %s not evaluated", n, plural(n, "rule", "rules")))
	}
	if len(parts) == 0 {
		return "No dependents, no findings."
	}
	return strings.Join(parts, " · ")
}

func plural(n int, singular, plural string) string {
	if n == 1 {
		return singular
	}
	return plural
}

func scoreBar(score float64) string {
	filled := int(math.Round(math.Max(0, math.Min(100, score)) * 44 / 100))
	return strings.Repeat("█", filled) + strings.Repeat("░", 44-filled)
}

func formatScore(score float64) string {
	if math.Trunc(score) == score {
		return fmt.Sprintf("%.0f", score)
	}
	return fmt.Sprintf("%.1f", score)
}

func tierStyle(tier analyzer.RiskTier, value string, color bool) string {
	if !color {
		return value
	}
	code := "33"
	switch tier {
	case analyzer.TierCritical:
		code = "31"
	case analyzer.TierHigh:
		code = "93"
	case analyzer.TierLow:
		code = "32"
	}
	return "\x1b[" + code + "m" + value + "\x1b[0m"
}

func dim(value string, color bool) string {
	if color {
		return "\x1b[2m" + value + "\x1b[0m"
	}
	return value
}

func bold(value string, color bool) string {
	if color {
		return "\x1b[1m" + value + "\x1b[0m"
	}
	return value
}

func renderResource(b *strings.Builder, rs analyzer.ResourceRiskScore, findings []analyzer.Finding, blast *analyzer.BlastRadius, verbose, color bool) {
	address := cleanText(rs.Address)
	action := cleanText(string(rs.Action))
	risk := cleanText(string(rs.Tier)) + " " + formatScore(rs.Score)
	leftWidth := 9 + runeLen(address)
	if leftWidth+runeLen(risk)+1 <= 78 {
		padding := strings.Repeat(" ", max(1, 78-leftWidth-runeLen(risk)))
		writeTextLine(b, fmt.Sprintf("%-9s%s%s%s", action, bold(address, color), padding, tierStyle(rs.Tier, risk, color)))
	} else {
		runes := []rune(address)
		capacity := 69
		chunk := min(capacity, len(runes))
		writeTextLine(b, fmt.Sprintf("%-9s%s", action, bold(string(runes[:chunk]), color)))
		runes = runes[chunk:]
		for len(runes) > 0 {
			chunk = min(66, len(runes))
			writeTextLine(b, strings.Repeat(" ", 12)+bold(string(runes[:chunk]), color))
			runes = runes[chunk:]
		}
		writeTextLine(b, strings.Repeat(" ", 12)+tierStyle(rs.Tier, risk, color))
	}
	for _, finding := range findings {
		severity := cleanText(strings.ToLower(finding.Severity))
		message := cleanText(finding.Message)
		prefix := strings.Repeat(" ", 11) + tierStyle(analyzer.TierFromName(severity), severity, color) + strings.Repeat(" ", max(1, 8-runeLen(severity)))
		writeWrapped(b, prefix, message, strings.Repeat(" ", 19), 78, color)
		if finding.Remediation != "" {
			writeWrapped(b, strings.Repeat(" ", 20)+"fix: ", finding.Remediation, strings.Repeat(" ", 25), 78, color)
		}
		writeWrapped(b, strings.Repeat(" ", 20), finding.RuleID, strings.Repeat(" ", 20), 78, false)
	}
	if blast != nil {
		renderDependents(b, "affects", blast.DirectDeps, verbose, color)
		renderDependents(b, "then", blast.TransitiveDeps, verbose, color)
	}
}

func renderDependents(b *strings.Builder, label string, deps []analyzer.DependentResource, verbose, color bool) {
	if len(deps) == 0 {
		return
	}
	type group struct {
		name  string
		items []string
	}
	var groups []group
	indices := make(map[string]int)
	for _, dep := range deps {
		name, address := dependentName(cleanText(dep.Address), cleanText(dep.Type))
		index, ok := indices[name]
		if !ok {
			index = len(groups)
			indices[name] = index
			groups = append(groups, group{name: name})
		}
		groups[index].items = append(groups[index].items, address)
	}
	shown := 0
	for _, group := range groups {
		limit := len(group.items)
		if !verbose {
			limit = min(limit, max(0, 10-shown))
		}
		if limit == 0 {
			continue
		}
		shown += limit
		value := group.name + ": " + strings.Join(group.items[:limit], ", ")
		writeWrapped(b, "           "+label+"  ", value, strings.Repeat(" ", 20), 78, color)
	}
	if !verbose && shown < len(deps) {
		writeWrapped(b, strings.Repeat(" ", 20), fmt.Sprintf("and %d more, use -v to show", len(deps)-shown), strings.Repeat(" ", 20), 78, color)
	}
}

func dependentName(address, typeName string) (label, name string) {
	if typeName == "" {
		return "unknown", address
	}
	needle := typeName + "."
	depth, quoted, escaped := 0, false, false
	for i := 0; i+len(needle) <= len(address); i++ {
		c := address[i]
		if quoted {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				quoted = false
			}
			continue
		}
		if depth > 0 && c == '"' {
			quoted = true
			continue
		}
		if c == '[' {
			depth++
			continue
		}
		if c == ']' && depth > 0 {
			depth--
			continue
		}
		if depth == 0 && (i == 0 || address[i-1] == '.') && strings.HasPrefix(address[i:], needle) {
			return address[:i+len(typeName)], address[i+len(needle):]
		}
	}
	return typeName, address
}

func nextSteps(ast *parser.PlanAST, score *analyzer.PlanScore) []string {
	counts := ast.CountByAction()
	if counts["delete"]+counts["replace"]+counts["update"]+counts["create"] == 0 {
		return []string{"nothing to apply"}
	}
	var steps []string
	var backupAddresses []string
	for _, change := range ast.Changes {
		if (change.Action == parser.ActionDelete || change.Action == parser.ActionReplace) && (analyzer.ResourceCategory(change.Type) == "Database" || analyzer.ResourceCategory(change.Type) == "Storage") {
			backupAddresses = append(backupAddresses, cleanText(change.Address))
		}
	}
	if len(backupAddresses) > 0 {
		steps = append(steps, "confirm a restorable backup of "+strings.Join(backupAddresses, ", "))
	}
	actions := make(map[string]parser.ChangeAction, len(ast.Changes))
	for _, change := range ast.Changes {
		actions[change.Address] = change.Action
	}
	findingCount := 0
	for _, finding := range score.Findings {
		action := actions[finding.Address]
		if action != parser.ActionDelete && action != parser.ActionNoOp && action != parser.ActionRead {
			findingCount++
		}
	}
	if findingCount == 1 {
		steps = append(steps, "fix the finding above and plan again")
	} else if findingCount > 1 {
		steps = append(steps, fmt.Sprintf("fix the %d findings above and plan again", findingCount))
	}
	if len(score.UnevaluatedRules) > 0 {
		steps = append(steps, "check the values marked not evaluated before applying")
	}
	if len(steps) == 0 && (score.Overall.Tier == analyzer.TierHigh || score.Overall.Tier == analyzer.TierCritical) {
		steps = append(steps, "review the high-risk changes above before applying")
	}
	if len(steps) == 0 {
		steps = append(steps, "no rule matched, review the diff as usual")
	}
	return steps
}

func writeNarrativeField(b *strings.Builder, label, value string, color bool) {
	value = cleanText(value)
	if value == "" {
		return
	}
	writeTextLine(b, "  "+label)
	writeWrapped(b, "    ", value, "    ", 78, color)
}

func writeWrapped(b *strings.Builder, prefix, value, continuation string, width int, color bool) {
	value = cleanText(value)
	lines := wrapText(value, width-runeLen(prefix))
	if len(lines) == 0 {
		return
	}
	writeTextLine(b, prefix+maybeDim(lines[0], color))
	for _, line := range lines[1:] {
		writeTextLine(b, continuation+maybeDim(line, color))
	}
}

func maybeDim(value string, enabled bool) string {
	if enabled {
		return dim(value, true)
	}
	return value
}

func wrapText(value string, width int) []string {
	if width < 1 {
		width = 1
	}
	words := strings.Fields(cleanText(value))
	var lines []string
	line := ""
	flush := func() {
		if line != "" {
			lines = append(lines, line)
			line = ""
		}
	}
	for _, word := range words {
		wordRunes := []rune(word)
		if len(wordRunes) > width {
			flush()
			for len(wordRunes) > width {
				lines = append(lines, string(wordRunes[:width]))
				wordRunes = wordRunes[width:]
			}
			word = string(wordRunes)
		}
		if line != "" && runeLen(line)+1+runeLen(word) > width {
			flush()
		}
		if line == "" {
			line = word
		} else {
			line += " " + word
		}
	}
	flush()
	return lines
}

func cleanText(value string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, value))
}

func runeLen(value string) int {
	count, escape, csi := 0, false, false
	for _, r := range value {
		if escape {
			escape = false
			csi = r == '['
			continue
		}
		if csi {
			if r >= '@' && r <= '~' {
				csi = false
			}
			continue
		}
		if r == '\x1b' {
			escape = true
			continue
		}
		count++
	}
	return count
}

func writeTextLine(b *strings.Builder, value string) {
	fmt.Fprintln(b, strings.TrimRight(value, " "))
}

// FormatJSON renders the analysis as structured JSON.
func FormatJSON(ast *parser.PlanAST, score *analyzer.PlanScore, blast map[string]*analyzer.BlastRadius, narr *ai.Narrative) (string, error) {
	findings := score.Findings
	if findings == nil {
		findings = []analyzer.Finding{}
	}
	unevaluatedRules := score.UnevaluatedRules
	if unevaluatedRules == nil {
		unevaluatedRules = []config.UnevaluatedRule{}
	}
	out := struct {
		TerraformVersion string                           `json:"terraform_version"`
		ResourceCounts   map[string]int                   `json:"resource_counts"`
		OverallRisk      analyzer.RiskScore               `json:"overall_risk"`
		ResourceRisks    []analyzer.ResourceRiskScore     `json:"resource_risks"`
		Findings         []analyzer.Finding               `json:"findings"`
		UnevaluatedRules []config.UnevaluatedRule         `json:"unevaluated_rules"`
		BlastRadii       map[string]*analyzer.BlastRadius `json:"blast_radii,omitempty"`
		Narrative        *ai.Narrative                    `json:"narrative,omitempty"`
	}{
		TerraformVersion: ast.TerraformVersion,
		ResourceCounts:   ast.CountByAction(),
		OverallRisk:      score.Overall,
		ResourceRisks:    score.ResourceScores,
		Findings:         findings,
		UnevaluatedRules: unevaluatedRules,
		BlastRadii:       blast,
		Narrative:        narr,
	}

	raw, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// FormatMarkdown renders the analysis as GitHub-flavored markdown.
func FormatMarkdown(ast *parser.PlanAST, score *analyzer.PlanScore, blast map[string]*analyzer.BlastRadius, narr *ai.Narrative) string {
	var b strings.Builder

	fmt.Fprintf(&b, "## 🌀 Terraspin Plan Analysis\n\n")
	fmt.Fprintf(&b, "**Terraform:** %s  ·  **Risk:** %s (%.0f)\n\n",
		ast.TerraformVersion, string(score.Overall.Tier), score.Overall.Score)

	counts := ast.CountByAction()
	fmt.Fprintf(&b, "| Action | Count |\n|--------|-------|\n")
	for _, action := range []string{"create", "update", "delete", "replace"} {
		if c := counts[action]; c > 0 {
			fmt.Fprintf(&b, "| %s | %d |\n", action, c)
		}
	}

	if len(score.Findings) > 0 {
		fmt.Fprintf(&b, "\n### Policy Findings\n\n| Severity | Rule | Resource | Message | Fix |\n|----------|------|----------|---------|-----|\n")
		for _, finding := range score.Findings {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", strings.ToUpper(finding.Severity), markdownCell(finding.RuleID), markdownCell(finding.Address), markdownCell(finding.Message), markdownCell(finding.Remediation))
		}
	}
	if groups := config.GroupUnevaluatedRules(score.UnevaluatedRules); len(groups) > 0 {
		fmt.Fprintf(&b, "\n### Not evaluated\n\n")
		for _, group := range groups {
			fmt.Fprintf(&b, "- %s\n", markdownCell(group.String()))
		}
	}

	if narr != nil {
		if narr.InfraSummary != "" {
			fmt.Fprintf(&b, "\n### Infrastructure Summary\n%s\n\n", narr.InfraSummary)
		}

		if narr.RiskScore != "" && narr.RiskLevel != "" {
			fmt.Fprintf(&b, "### Risk\n**Score:** %s  ·  **Level:** %s\n\n", narr.RiskScore, narr.RiskLevel)
		}

		if narr.ResourceChangeSummary != "" {
			fmt.Fprintf(&b, "### Resource Changes\n%s\n\n", narr.ResourceChangeSummary)
		}

		if narr.BlastRadiusSummary != "" {
			fmt.Fprintf(&b, "### Blast Radius\n%s\n\n", narr.BlastRadiusSummary)
		}

		if len(narr.CriticalFindings) > 0 {
			fmt.Fprintf(&b, "### ⚠ Critical Findings\n")
			for _, f := range narr.CriticalFindings {
				fmt.Fprintf(&b, "- %s\n", f)
			}
			fmt.Fprintln(&b)
		}

		if len(narr.AffectedByTier) > 0 {
			fmt.Fprintf(&b, "### Affected Resources by Severity\n")
			for _, g := range narr.AffectedByTier {
				fmt.Fprintf(&b, "- **[%s]** %s\n", strings.ToUpper(string(g.Tier)), strings.Join(g.Resources, ", "))
			}
			fmt.Fprintln(&b)
		}

		fmt.Fprintf(&b, "\n### Summary\n%s\n\n", narr.Summary)

		if len(narr.CriticalChanges) > 0 {
			fmt.Fprintf(&b, "### Critical Changes\n")
			for _, c := range narr.CriticalChanges {
				fmt.Fprintf(&b, "- %s\n", c)
			}
			fmt.Fprintln(&b)
		}
		if narr.RiskAssessment != "" {
			fmt.Fprintf(&b, "### Risk Assessment\n%s\n\n", narr.RiskAssessment)
		}
		if len(narr.Recommendations) > 0 {
			fmt.Fprintf(&b, "### Actionable Recommendations\n")
			for _, r := range narr.Recommendations {
				fmt.Fprintf(&b, "- [ ] %s\n", r)
			}
			fmt.Fprintln(&b)
		}
		if narr.RollbackStrategy != "" {
			fmt.Fprintf(&b, "### Rollback Strategy\n%s\n\n", narr.RollbackStrategy)
		}
		if len(narr.NextSteps) > 0 {
			fmt.Fprintf(&b, "### Next Steps\n")
			for _, s := range narr.NextSteps {
				fmt.Fprintf(&b, "%s\n", s)
			}
			fmt.Fprintln(&b)
		}
	}

	fmt.Fprintf(&b, "\n### Risk Breakdown\n\n")
	fmt.Fprintf(&b, "| Tier | Count |\n|------|-------|\n")
	for _, t := range []analyzer.RiskTier{analyzer.TierCritical, analyzer.TierHigh, analyzer.TierMedium, analyzer.TierLow} {
		fmt.Fprintf(&b, "| %s | %d |\n", t, score.Counts[t])
	}

	return b.String()
}

func markdownCell(value string) string {
	return strings.NewReplacer("|", "\\|", "\n", " ", "\r", " ").Replace(value)
}
