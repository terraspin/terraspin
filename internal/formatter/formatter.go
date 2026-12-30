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
	var sections []string
	appendSection := func(b *strings.Builder) {
		if section := strings.TrimSuffix(b.String(), "\n"); section != "" {
			sections = append(sections, section)
		}
	}

	counts := ast.CountByAction()
	tier := score.Overall.Tier
	if tier == "" {
		tier = analyzer.TierLow
	}
	header := renderHeader(tier, score.Overall.Score, actionSummary(counts), sideSummary(ast, score, blast), color)
	sections = append(sections, strings.TrimSuffix(header, "\n"))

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
		var resource strings.Builder
		renderResource(&resource, rs, findings, blast[rs.Address], verbose, color)
		appendSection(&resource)
	}
	if hiddenLow > 0 {
		unit := "changes"
		if hiddenLow == 1 {
			unit = "change"
		}
		var hidden strings.Builder
		writeWrappedStyled(&hidden, "  ", fmt.Sprintf("%d low-risk %s hidden, use -v to show", hiddenLow, unit), "  ", 78, func(value string) string { return dim(value, color) })
		appendSection(&hidden)
	}

	if groups := config.GroupUnevaluatedRules(score.UnevaluatedRules); len(groups) > 0 {
		var unevaluated strings.Builder
		writeTextLine(&unevaluated, "  not evaluated")
		for _, group := range groups {
			writeWrapped(&unevaluated, "    ", group.String(), "      ", 78)
		}
		appendSection(&unevaluated)
	}

	var next strings.Builder
	for i, step := range nextSteps(ast, score) {
		prefix := "        "
		if i == 0 {
			prefix = "  " + ansiColor("32", "next:", color) + " "
		}
		writeWrapped(&next, prefix, step, "        ", 78)
	}
	appendSection(&next)

	if narr != nil && narr.Provider != "" && narr.Provider != "rule-based" {
		var narrative strings.Builder
		writeTextLine(&narrative, "  AI analysis ("+cleanText(narr.Provider)+")")
		writeNarrativeField(&narrative, "Summary", narr.Summary)
		writeNarrativeField(&narrative, "Risk assessment", narr.RiskAssessment)
		if len(narr.Recommendations) > 0 {
			writeTextLine(&narrative, "  Recommendations")
			for _, recommendation := range narr.Recommendations {
				writeNarrativeLines(&narrative, "    - ", recommendation, "      ", 78)
			}
		}
		writeNarrativeField(&narrative, "Rollback strategy", narr.RollbackStrategy)
		appendSection(&narrative)
	}
	return strings.Join(sections, "\n\n") + "\n"
}

func renderHeader(tier analyzer.RiskTier, score float64, actions, summary string, color bool) string {
	art := tierArt(tier)
	side := make([]string, len(art))
	side[1] = tierStyle(tier, strings.ToUpper(string(tier)), color) + "  " + formatScore(score) + "/100   " + dim(tierMood(tier), color)
	filled, empty := scoreBarParts(score)
	side[2] = tierStyle(tier, filled, color) + dim(empty, color)
	side[4] = actions
	statLines := wrapText(summary, 48)
	nextLine := 0
	if len(statLines) > 0 {
		side[5] = statLines[0]
		nextLine = 1
	}
	for row := 6; row < len(side) && nextLine < len(statLines); row++ {
		side[row] = statLines[nextLine]
		nextLine++
	}

	var header strings.Builder
	for i, row := range art {
		if strings.TrimSpace(row) != "" {
			artRow := strings.TrimRight(row, " ")
			row = tierStyle(tier, artRow, color) + strings.Repeat(" ", max(0, 30-runeLen(artRow)))
		}
		if runeLen(row) < 30 {
			row += strings.Repeat(" ", 30-runeLen(row))
		}
		writeTextLine(&header, row+side[i])
	}
	for _, line := range statLines[nextLine:] {
		writeTextLine(&header, strings.Repeat(" ", 30)+line)
	}
	return header.String()
}

func tierArt(tier analyzer.RiskTier) []string {
	switch tier {
	case analyzer.TierLow:
		return []string{"", "", "      ▄   ▄██████▄", "      █  ▀██▄▄  ███", "      ▀█▄▄    ▄▄██▀", "         ▀▀▀▀▀▀▀▀"}
	case analyzer.TierMedium:
		return []string{"", "       ▄▄▀▀", "     ▄█  ▄██▀▀▀███▄", "     █▄  ██▄▄▄▄  ███", "     ▀█▄▄ ▀▀▀▀  ▄██▀", "       ▀▀██████▀▀▀"}
	case analyzer.TierHigh:
		return []string{"        ▄▄▄▄▄▄▄▄▄▄", "     ▄██▀▀▀    ▀▀▀██▄", "    ██▀  ▄██▀▀▀███▄ ▀█▄", "    ██   ██▄▄▄▄  ███ ██", "    ▀██▄  ▀▀▀▀  ▄██▀ █▀", "      ▀▀▀███████▀▀  ▀"}
	case analyzer.TierCritical:
		return []string{"        ▄▄▄▄▄▄▄▄▄▄▄▄", "     ▄██▀▀▀      ▀▀▀██▄▄", "   ▄██▀  ▄██▀▀▀███▄  ▀███", "   ███  ▀██▄▄▄▄  ███   ██", "    ▀██▄  ▀▀▀▀  ▄██▀  ▄██", "      ▀▀▀██████▀▀▀  ▄██▀", "        ▄▄▄▄▄▄▄▄▄█▀▀▀"}
	default:
		return tierArt(analyzer.TierHigh)
	}
}

func tierMood(tier analyzer.RiskTier) string {
	switch tier {
	case analyzer.TierLow:
		return "Spinning slowly."
	case analyzer.TierMedium:
		return "Picking up speed."
	case analyzer.TierHigh:
		return "Spinning fast."
	case analyzer.TierCritical:
		return "Out of control."
	default:
		return "Spinning fast."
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

func scoreBarParts(score float64) (filled, empty string) {
	count := int(math.Round(math.Max(0, math.Min(100, score)) * 44 / 100))
	return strings.Repeat("█", count), strings.Repeat("░", 44-count)
}

func formatScore(score float64) string {
	if math.Trunc(score) == score {
		return fmt.Sprintf("%.0f", score)
	}
	return fmt.Sprintf("%.1f", score)
}

func tierStyle(tier analyzer.RiskTier, value string, color bool) string {
	code := "33"
	switch tier {
	case analyzer.TierCritical:
		code = "31"
	case analyzer.TierHigh:
		code = "93"
	case analyzer.TierLow:
		code = "32"
	}
	return ansiColor(code, value, color)
}

func actionStyle(action, value string, color bool) string {
	code := map[string]string{"delete": "31", "replace": "93", "update": "33", "create": "32"}[action]
	return ansiColor(code, value, color)
}

func ansiColor(code, value string, color bool) string {
	if !color || code == "" || value == "" {
		return value
	}
	return "\x1b[" + code + "m" + value + "\x1b[0m"
}

func dim(value string, color bool) string {
	if color && value != "" {
		return "\x1b[2m" + value + "\x1b[0m"
	}
	return value
}

func bold(value string, color bool) string {
	if color && value != "" {
		return "\x1b[1m" + value + "\x1b[0m"
	}
	return value
}

func renderResource(b *strings.Builder, rs analyzer.ResourceRiskScore, findings []analyzer.Finding, blast *analyzer.BlastRadius, verbose, color bool) {
	address := cleanText(rs.Address)
	action := cleanText(string(rs.Action))
	risk := cleanText(string(rs.Tier)) + " " + formatScore(rs.Score)
	leftWidth := 11 + runeLen(address)
	actionField := actionStyle(action, fmt.Sprintf("%-9s", action), color)
	if leftWidth+runeLen(risk) <= 78 {
		padding := strings.Repeat(" ", 78-leftWidth-runeLen(risk))
		writeTextLine(b, "  "+actionField+bold(address, color)+padding+tierStyle(rs.Tier, risk, color))
	} else {
		writeTextLine(b, "  "+actionField+bold(address, color))
		writeTextLine(b, strings.Repeat(" ", 11)+tierStyle(rs.Tier, risk, color))
	}
	for _, finding := range findings {
		severity := cleanText(strings.ToLower(finding.Severity))
		label := tierStyle(analyzer.TierFromName(severity), severity, color) + strings.Repeat(" ", max(0, 9-runeLen(severity)))
		prefix := strings.Repeat(" ", 11) + label
		writeWrapped(b, prefix, finding.Message, strings.Repeat(" ", 20), 78)
		if finding.Remediation != "" {
			prefix := strings.Repeat(" ", 20) + ansiColor("32", "fix:", color) + " "
			writeWrapped(b, prefix, finding.Remediation, strings.Repeat(" ", 25), 78)
		}
		writeWrappedStyled(b, strings.Repeat(" ", 20), finding.RuleID, strings.Repeat(" ", 20), 78, func(value string) string { return dim(value, color) })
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
		labelField := label + strings.Repeat(" ", max(0, 9-runeLen(label)))
		writeWrapped(b, "           "+dim(labelField, color), value, strings.Repeat(" ", 20), 77)
	}
	if !verbose && shown < len(deps) {
		writeWrapped(b, strings.Repeat(" ", 20), fmt.Sprintf("and %d more, use -v to show", len(deps)-shown), strings.Repeat(" ", 20), 78)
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

func writeNarrativeField(b *strings.Builder, label, value string) {
	if cleanText(value) == "" {
		return
	}
	writeTextLine(b, "  "+label)
	writeNarrativeLines(b, "    ", value, "    ", 78)
}

func writeNarrativeLines(b *strings.Builder, prefix, value, continuation string, width int) {
	for i, sourceLine := range strings.Split(value, "\n") {
		linePrefix := prefix
		if i > 0 {
			linePrefix = continuation
		}
		if cleanText(sourceLine) == "" {
			writeTextLine(b, "")
			continue
		}
		writeWrapped(b, linePrefix, sourceLine, continuation, width)
	}
}

func writeWrapped(b *strings.Builder, prefix, value, continuation string, width int) {
	writeWrappedStyled(b, prefix, value, continuation, width, nil)
}

func writeWrappedStyled(b *strings.Builder, prefix, value, continuation string, width int, style func(string) string) {
	lines := wrapText(value, width-runeLen(prefix))
	for i, line := range lines {
		linePrefix := prefix
		if i > 0 {
			linePrefix = continuation
		}
		if style != nil {
			line = style(line)
		}
		writeTextLine(b, linePrefix+line)
	}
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
		switch r {
		case '\n', '\r', '\t':
			return ' '
		default:
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}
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
