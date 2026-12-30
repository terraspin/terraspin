package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/terraspin/terraspin/internal/ai"
	"github.com/terraspin/terraspin/internal/analyzer"
	"github.com/terraspin/terraspin/internal/config"
	"github.com/terraspin/terraspin/internal/formatter"
	"github.com/terraspin/terraspin/internal/integrations"
	"github.com/terraspin/terraspin/internal/parser"
)

var (
	version = "dev"
	commit  = "unknown"
	date    = "unknown"
)

func versionString() string {
	v := fmt.Sprintf("terraspin %s", version)
	if version == "dev" {
		if info, ok := debug.ReadBuildInfo(); ok {
			v += fmt.Sprintf(" (%s)", info.Main.Version)
		}
	} else {
		v += fmt.Sprintf(" commit=%s built=%s go=%s", commit, date, runtime.Version())
	}
	return v
}

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "serve":
			serveCmd(os.Args[2:])
			return
		case "diff":
			diffCmd(os.Args[2:])
			return
		case "version":
			fmt.Println(versionString())
			return
		}
	}

	var (
		format      = "text"
		failOn      = ""
		noAI        = false
		llmProvider = "claude"
		llmModel    = ""
		ollamaHost  = "http://localhost:11434"
		verbose     = false
		configPath  = ".terraspin.yml"
		postComment = false
	)
	flag.StringVar(&format, "format", "text", "output format: text|json|markdown")
	flag.StringVar(&failOn, "fail-on", "", "exit 1 if risk >= tier: critical|high|medium|low")
	flag.BoolVar(&noAI, "no-ai", false, "rule-based analysis only, skip LLM call")
	flag.StringVar(&llmProvider, "llm", "claude", "LLM provider: bedrock|claude|openai|ollama")
	flag.StringVar(&llmModel, "model", "", "LLM model name (provider default if empty)")
	flag.StringVar(&ollamaHost, "ollama-host", "http://localhost:11434", "Ollama host URL")
	flag.BoolVar(&verbose, "v", false, "show low-risk changes and complete dependent lists")
	flag.StringVar(&configPath, "config", ".terraspin.yml", "config file path")
	flag.BoolVar(&postComment, "post-comment", false, "post analysis as PR/MR comment")
	flag.Usage = printUsage
	flag.Parse()

	planFile := flag.Arg(0)

	cfg, err := config.Load(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		os.Exit(2)
	}

	flag.Visit(func(f *flag.Flag) {
		if f.Name == "llm" {
			if cfg.LLM == nil {
				cfg.LLM = config.DefaultConfig().LLM
			}
			cfg.LLM.Provider = llmProvider
		}
	})

	var data []byte
	if planFile != "" {
		data, err = os.ReadFile(planFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(2)
		}
	} else {
		stat, _ := os.Stdin.Stat()
		if (stat.Mode() & os.ModeCharDevice) == 0 {
			data, err = io.ReadAll(os.Stdin)
			if err != nil {
				fmt.Fprintf(os.Stderr, "error reading stdin: %v\n", err)
				os.Exit(2)
			}
		} else {
			printUsage()
			os.Exit(2)
		}
	}

	ast, err := parser.ParsePlan(data)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse error: %v\n", err)
		os.Exit(2)
	}

	ai.RedactSensitive(ast)

	score := analyzer.ScorePlan(ast)

	ruleMatches := config.EvaluateRules(cfg, ast)
	analyzer.ApplyCustomRules(score, ruleMatches)
	score.UnevaluatedRules = config.EvaluateUnevaluatedRules(cfg, ast)

	refs := analyzer.ParseDependencyRefs(data)
	blast := analyzer.AnalyzeBlastRadius(ast.Changes, refs)

	var narr *ai.Narrative
	if noAI {
		narr = buildRuleNarrative(ast, score, blast)
	} else {
		narr, err = buildLLMNarrative(ast, score, blast, cfg, llmModel, ollamaHost)
		if err != nil {
			fmt.Fprintf(os.Stderr, "LLM error: %v\n", err)
			os.Exit(2)
		}
	}

	color := false
	if format == "text" {
		if stdout, statErr := os.Stdout.Stat(); statErr == nil {
			color = terminalColorEnabled(stdout.Mode(), os.Getenv("NO_COLOR"), os.Getenv("TERM"), postComment)
		}
	}

	var output string
	switch format {
	case "json":
		out, err := formatter.FormatJSON(ast, score, blast, narr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "format error: %v\n", err)
			os.Exit(2)
		}
		output = out
	case "markdown":
		output = formatter.FormatMarkdown(ast, score, blast, narr)
	default:
		textNarr := narr
		if narr != nil && narr.Provider == "llm" {
			copy := *narr
			copy.Provider = llmProvider
			if cfg.LLM != nil && cfg.LLM.Provider != "" {
				copy.Provider = cfg.LLM.Provider
			}
			textNarr = &copy
		}
		output = formatter.FormatText(ast, score, blast, textNarr, verbose, color)
	}
	if format == "json" || format == "markdown" {
		fmt.Println(output)
	} else {
		fmt.Print(output)
	}

	if postComment {
		postToCI(score, formatter.FormatMarkdown(ast, score, blast, narr), narr)
	}

	notifySlack(cfg, score, narr)

	if failOn == "" && cfg.Risk != nil && cfg.Risk.FailOn != "" {
		failOn = cfg.Risk.FailOn
	}
	if failOn != "" {
		exitCode := checkFailOn(score.Overall.Tier, failOn)
		if exitCode != 0 {
			os.Exit(exitCode)
		}
	}
}

func terminalColorEnabled(mode os.FileMode, noColor, term string, postComment bool) bool {
	return !postComment && mode&os.ModeCharDevice != 0 && noColor == "" && term != "dumb"
}

func printUsage() {
	fmt.Fprintf(os.Stderr, `usage: terraspin [flags] <plan.json>
       terraform plan -json | terraspin [flags]
       terraspin serve [flags]
       terraspin version

Commands:
  diff                Compare two terraform plan outputs
  serve               Run as MCP server (Model Context Protocol)
  version             Print version

Flags (analyze):
  --format string      output format: text|json|markdown (default "text")
  --fail-on string     exit 1 if risk >= tier: critical|high|medium|low
  --no-ai              rule-based analysis only, skip LLM call
  --llm string         LLM provider: bedrock|claude|openai|ollama (default "claude")
  --model string       LLM model name (provider default if empty)
  --ollama-host string Ollama host URL (default "http://localhost:11434")
  -v                   show low-risk changes and complete dependent lists
  --config string      config file path (default ".terraspin.yml")
  --post-comment       post analysis as PR/MR comment

Flags (serve):
  --transport string   MCP transport: stdio|sse (default "stdio")
  --port int           SSE port (default 8080)
  --host string        SSE host (default "localhost")
`)
}

func buildRuleNarrative(ast *parser.PlanAST, score *analyzer.PlanScore, blast map[string]*analyzer.BlastRadius) *ai.Narrative {
	var criticalChanges []string
	var criticalFindings []string
	var recs []string
	for _, rs := range score.ResourceScores {
		if rs.Tier == analyzer.TierCritical || rs.Tier == analyzer.TierHigh {
			desc := fmt.Sprintf("%s → %s (score: %.1f)", rs.Address, rs.Action, rs.Score)
			criticalChanges = append(criticalChanges, desc)
			if br, ok := blast[rs.Address]; ok && br.TotalAffected > 0 {
				finding := fmt.Sprintf("[%s] %s → %s: Blast radius of %d dependent resources", strings.ToUpper(string(rs.Tier)), rs.Address, strings.ToUpper(string(rs.Action)), br.TotalAffected)
				if len(br.DirectDeps) > 0 {
					limit := min(len(br.DirectDeps), 5)
					names := make([]string, limit)
					for i, d := range br.DirectDeps[:limit] {
						names[i] = d.Address
					}
					finding += " (incl. " + strings.Join(names, ", ")
					if more := br.TotalAffected - limit; more > 0 {
						finding += fmt.Sprintf(" and %d more", more)
					}
					finding += ")"
				}
				criticalFindings = append(criticalFindings, finding)
				recs = append(recs, fmt.Sprintf("Verify %s is backed up and can be restored before applying — blast radius: %d resources", rs.Address, br.TotalAffected))
			} else {
				criticalFindings = append(criticalFindings, fmt.Sprintf("[%s] %s → %s: No direct blast radius detected, but review dependent resources manually", strings.ToUpper(string(rs.Tier)), rs.Address, strings.ToUpper(string(rs.Action))))
				recs = append(recs, fmt.Sprintf("Review %s before applying", rs.Address))
			}
		}
	}

	infraByCategory := map[string]int{}
	for _, rc := range ast.Changes {
		if rc.Action == parser.ActionNoOp || rc.Action == parser.ActionRead {
			continue
		}
		cat := analyzer.ResourceCategory(rc.Type)
		infraByCategory[cat]++
	}
	var infraParts []string
	for _, cat := range []string{"Database", "Networking", "Security", "Compute", "Storage", "DNS", "IAM", "LoadBalancer/CDN", "Container", "Serverless", "Messaging", "Kubernetes", "Other"} {
		if n, ok := infraByCategory[cat]; ok && n > 0 {
			infraParts = append(infraParts, fmt.Sprintf("%d %s", n, cat))
		}
	}
	infraSummary := strings.Join(infraParts, ", ")
	if infraSummary == "" {
		infraSummary = "no resources"
	}

	counts := ast.CountByAction()
	var rcParts []string
	for _, action := range []string{"create", "update", "delete", "replace"} {
		if c := counts[action]; c > 0 {
			rcParts = append(rcParts, fmt.Sprintf("%d %s", c, action))
		}
	}
	rcSummary := strings.Join(rcParts, ", ")
	if rcSummary == "" {
		rcSummary = "no changes"
	}

	affected := map[string]struct{}{}
	maxBlastAddr := ""
	maxBlast := 0
	for addr, br := range blast {
		if br.TotalAffected > 0 {
			for _, d := range br.DirectDeps {
				affected[d.Address] = struct{}{}
			}
			for _, d := range br.TransitiveDeps {
				affected[d.Address] = struct{}{}
			}
			if br.TotalAffected > maxBlast || (br.TotalAffected == maxBlast && (maxBlastAddr == "" || addr < maxBlastAddr)) {
				maxBlast = br.TotalAffected
				maxBlastAddr = addr
			}
		}
	}
	totalBlast := len(affected)
	blastSummary := "No cascading dependencies detected"
	if totalBlast > 0 {
		blastSummary = fmt.Sprintf("%d dependent resources may be affected across all changes", totalBlast)
		if maxBlast > 0 {
			blastSummary += fmt.Sprintf(". Largest blast: %s (%d downstream resources)", maxBlastAddr, maxBlast)
		}
	}

	affectedByTier := []ai.TierGroup{}
	for _, tier := range []analyzer.RiskTier{analyzer.TierCritical, analyzer.TierHigh, analyzer.TierMedium, analyzer.TierLow} {
		var addrs []string
		for _, rs := range score.ResourceScores {
			if rs.Tier == tier {
				addrs = append(addrs, rs.Address)
			}
		}
		if len(addrs) > 0 {
			affectedByTier = append(affectedByTier, ai.TierGroup{Tier: string(tier), Resources: addrs})
		}
	}

	var nextSteps []string
	switch score.Overall.Tier {
	case analyzer.TierCritical:
		nextSteps = []string{
			"1. DO NOT apply this plan to production without explicit approval from your team lead",
			"2. Review each CRITICAL finding above and ensure recovery plans are in place",
			"3. Take a state backup: terraform state pull > backup-$(date +%Y%m%d-%H%M%S).tfstate",
			"4. Apply in staging first if possible, then schedule production apply during a maintenance window",
		}
	case analyzer.TierHigh:
		nextSteps = []string{
			"1. Review high-risk changes above and verify they are expected",
			"2. Take a state backup before applying",
			"3. Verify health of dependent resources after apply",
		}
	default:
		nextSteps = []string{
			"1. Review changes above to confirm they match expectations",
			"2. Apply at your convenience; risk is moderate or low",
		}
	}

	return ai.BuildRuleBasedNarrative(
		string(score.Overall.Tier), score.Overall.Score, criticalChanges,
		infraSummary, rcSummary, blastSummary,
		criticalFindings, affectedByTier, recs, nextSteps,
	)
}

func buildLLMNarrative(ast *parser.PlanAST, score *analyzer.PlanScore, blast map[string]*analyzer.BlastRadius, cfg *config.Config, llmModel, ollamaHost string) (*ai.Narrative, error) {
	if cfg == nil || cfg.LLM == nil {
		return buildRuleNarrative(ast, score, blast), nil
	}

	provider := cfg.LLM.Provider
	changes := make([]ai.PlanChangeSummary, 0, len(score.ResourceScores))
	for _, rs := range score.ResourceScores {
		s := ai.PlanChangeSummary{
			Address: rs.Address,
			Action:  string(rs.Action),
			Tier:    string(rs.Tier),
		}
		if br, ok := blast[rs.Address]; ok && br.TotalAffected > 0 {
			s.BlastDesc = fmt.Sprintf("%d affected", br.TotalAffected)
		}
		changes = append(changes, s)
	}

	apiKey := ""
	if registered, ok := ai.Lookup(provider); ok {
		apiKey = os.Getenv(registered.KeyEnv())
	}
	model := llmModel
	if model == "" {
		model = cfg.LLM.ExplicitModel()
	}
	timeout, _ := time.ParseDuration(cfg.LLM.Timeout)

	counts := make(map[string]int)
	for k, v := range score.Counts {
		counts[string(k)] = v
	}

	prompt := ai.BuildAnalysisPrompt(changes, string(score.Overall.Tier), score.Overall.Score, counts)

	text, _, err := ai.Execute(context.Background(), ai.LLMOptions{
		Provider: provider, APIKey: apiKey, Model: model, Extra: map[string]string{"ollama_host": ollamaHost},
		Timeout: timeout, MaxRetries: cfg.LLM.MaxRetries,
	}, prompt)
	if err != nil {
		if cfg.LLM.FallbackToRules {
			fmt.Fprintf(os.Stderr, "warning: LLM error (%v), falling back to rule-based analysis\n", err)
			return buildRuleNarrative(ast, score, blast), nil
		}
		return nil, err
	}

	return ai.SanitizeNarrative(ai.ParseNarrativeFromLLM(text)), nil
}

func checkFailOn(tier analyzer.RiskTier, threshold string) int {
	levels := map[analyzer.RiskTier]int{
		analyzer.TierLow: 1, analyzer.TierMedium: 2,
		analyzer.TierHigh: 3, analyzer.TierCritical: 4,
	}
	if levels[tier] >= levels[analyzer.RiskTier(strings.ToLower(threshold))] {
		fmt.Fprintf(os.Stderr, "FAIL: plan risk %s meets --fail-on=%s threshold\n", tier, threshold)
		return 1
	}
	return 0
}

func markdownCommentBody(markdown string) string {
	if !strings.HasPrefix(markdown, "## 🌀 Terraspin Plan Analysis\n\n") {
		return markdown
	}
	_, report, ok := strings.Cut(strings.TrimPrefix(markdown, "## 🌀 Terraspin Plan Analysis\n\n"), "\n\n")
	if !ok {
		return markdown
	}
	lines := strings.Split(report, "\n")
	for i, line := range lines {
		if line != "### Risk" {
			continue
		}
		end := i + 1
		for end < len(lines) && !strings.HasPrefix(lines[end], "### ") {
			end++
		}
		if end == len(lines) {
			lines = lines[:i]
		} else {
			lines = append(lines[:i], lines[end:]...)
		}
		break
	}
	return strings.Join(lines, "\n")
}

func postToCI(score *analyzer.PlanScore, markdown string, narr *ai.Narrative) {
	output := markdownCommentBody(markdown)
	gh := integrations.NewGitHubClientFromEnv()
	if gh.Token != "" && gh.Repo != "" && gh.PRNum != 0 {
		tag := "<!-- terraspin -->"
		body := fmt.Sprintf("## 🌀 Terraspin Plan Analysis\n\n**Risk: %s (%.0f)**\n\n%s\n\n%s",
			string(score.Overall.Tier), score.Overall.Score,
			"<details><summary>Full report</summary>\n\n"+output+"\n\n</details>",
			tag)
		existingID, _ := gh.FindCommentByTag(tag)
		if existingID > 0 {
			if err := gh.UpdateComment(existingID, body); err != nil {
				fmt.Fprintf(os.Stderr, "warning: github update comment: %v\n", err)
			}
		} else {
			if _, err := gh.PostComment(body); err != nil {
				fmt.Fprintf(os.Stderr, "warning: github post comment: %v\n", err)
			}
		}
		return
	}

	gl := integrations.NewGitLabClientFromEnv()
	if gl.Token != "" && gl.PID != "" && gl.MRID != "" {
		body := fmt.Sprintf("## 🌀 Terraspin Plan Analysis\n\n**Risk: %s (%.0f)**\n\n%s",
			string(score.Overall.Tier), score.Overall.Score, output)
		if _, err := gl.PostNote(body); err != nil {
			fmt.Fprintf(os.Stderr, "warning: gitlab post note: %v\n", err)
		}
	}
}

func notifySlack(cfg *config.Config, score *analyzer.PlanScore, narr *ai.Narrative) {
	webhookURL := os.Getenv("SLACK_WEBHOOK_URL")
	if webhookURL == "" && cfg.Slack != nil {
		webhookURL = os.Getenv(cfg.Slack.WebhookURLEnv)
	}
	if webhookURL == "" {
		return
	}

	tier := string(score.Overall.Tier)
	notifyOn := []string{"critical", "high"}
	if cfg.Slack != nil && len(cfg.Slack.NotifyOn) > 0 {
		notifyOn = cfg.Slack.NotifyOn
	}
	shouldNotify := false
	for _, t := range notifyOn {
		if strings.EqualFold(t, tier) {
			shouldNotify = true
			break
		}
	}
	if !shouldNotify {
		return
	}

	summary := ""
	if narr != nil {
		summary = narr.Summary
	}
	rcCounts := map[string]int{}
	for _, rs := range score.ResourceScores {
		rcCounts[string(rs.Action)]++
	}

	sw := &integrations.SlackWebhook{WebhookURL: webhookURL}
	if err := sw.SendRiskNotification(tier, score.Overall.Score, summary, rcCounts); err != nil {
		fmt.Fprintf(os.Stderr, "warning: slack notification: %v\n", err)
	}
}
