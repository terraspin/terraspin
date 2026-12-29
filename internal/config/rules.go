package config

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"github.com/terraspin/terraspin/internal/parser"
)

// EvaluateRules checks configured and built-in rules against a plan and returns matches.
func EvaluateRules(cfg *Config, ast *parser.PlanAST) []RuleMatchResult {
	if cfg == nil {
		return nil
	}
	type configuredRule struct {
		rule   Rule
		source string
	}
	var rules []configuredRule
	if cfg.builtinRulesEnabled() {
		builtins, err := builtinRules()
		if err == nil {
			disabled := make(map[string]bool, len(cfg.DisableRules))
			for _, id := range cfg.DisableRules {
				disabled[id] = true
			}
			for _, rule := range builtins {
				if !disabled[rule.ID] {
					rules = append(rules, configuredRule{rule: rule, source: "builtin"})
				}
			}
		}
	}
	for _, rule := range cfg.Rules {
		rules = append(rules, configuredRule{rule: rule, source: "custom"})
	}

	var results []RuleMatchResult
	for _, rc := range ast.Changes {
		if rc.Action == parser.ActionNoOp || rc.Action == parser.ActionRead {
			continue
		}
		for _, configured := range rules {
			if matchRule(configured.rule, rc, ast.Workspace) {
				results = append(results, RuleMatchResult{
					RuleID:      configured.rule.ID,
					Severity:    configured.rule.Severity,
					Description: configured.rule.Description,
					Remediation: configured.rule.Remediation,
					Source:      configured.source,
					Address:     rc.Address,
				})
			}
		}
	}
	return results
}

func matchRule(rule Rule, rc parser.ResourceChange, workspace string) bool {
	m := rule.Match

	if m.ResourceTypePattern != "" {
		matched, _ := filepath.Match(m.ResourceTypePattern, rc.Type)
		if !matched {
			return false
		}
	}
	if m.Action != "" && string(rc.Action) != m.Action {
		return false
	}
	if m.WorkspacePattern != "" {
		matched, _ := filepath.Match(m.WorkspacePattern, workspace)
		if !matched {
			return false
		}
	}
	if m.PortRange != nil {
		return matchesPortRange(rc.After, rc.Before, m)
	}
	if m.AttributePath != "" && m.AttributePath2 != "" && (m.Value2 != nil || m.Contains2 != "") {
		if matched, correlated := matchesCorrelatedAttributes(rc.After, rc.Before, m); correlated {
			return matched
		}
	}
	if m.AttributePath != "" && !matchesAttribute(rc.After, rc.Before, m.AttributePath, m.Value, m.Contains) {
		return false
	}
	if m.AttributePath2 != "" && (m.Value2 != nil || m.Contains2 != "") && !matchesAttribute(rc.After, rc.Before, m.AttributePath2, m.Value2, m.Contains2) {
		return false
	}
	return true
}

func matchesAttribute(after, before map[string]any, rawPath string, expected any, contains string) bool {
	path, err := ParsePath(rawPath)
	if err != nil {
		return false
	}
	values := path.Resolve(after)
	if len(values) == 0 {
		values = path.Resolve(before)
	}
	for _, value := range values {
		if attributeValueMatches(value, expected, contains) {
			return true
		}
	}
	return false
}

func matchesPortRange(after, before map[string]any, match RuleMatch) bool {
	portRange := match.PortRange
	if portRange == nil || portRange.Port == nil {
		return false
	}
	fromPath, err := ParsePath(portRange.From)
	if err != nil {
		return false
	}
	toPath, err := ParsePath(portRange.To)
	if err != nil {
		return false
	}
	protocolPath, err := ParsePath(portRange.Protocol)
	if err != nil {
		return false
	}
	var attributePath *Path
	if match.AttributePath != "" {
		path, err := ParsePath(match.AttributePath)
		if err != nil {
			return false
		}
		attributePath = &path
	}
	if after == nil {
		after = before
	}

	// Load validates that all port-range paths share this wildcard shape and prefix.
	if fromPath.wildcardPrefix != "" {
		toValues := toPath.ResolveIndexed(after)
		protocolValues := protocolPath.ResolveIndexed(after)
		var attributeValues []IndexedValue
		if attributePath != nil {
			attributeValues = attributePath.ResolveIndexed(after)
		}
		for _, from := range fromPath.ResolveIndexed(after) {
			to, ok := indexedValueAt(toValues, from.Index)
			if !ok {
				continue
			}
			protocol, ok := indexedValueAt(protocolValues, from.Index)
			if !ok {
				continue
			}
			if attributePath != nil {
				attribute, ok := indexedValueAt(attributeValues, from.Index)
				if !ok || !attributeValueMatches(attribute, match.Value, match.Contains) {
					continue
				}
			}
			if portRangeMatches(from.Value, to, protocol, *portRange.Port, portRange.Protocols) {
				return true
			}
		}
		return false
	}

	if attributePath != nil && !anyAttributeMatches(attributePath.Resolve(after), match.Value, match.Contains) {
		return false
	}
	fromValues, toValues, protocolValues := fromPath.Resolve(after), toPath.Resolve(after), protocolPath.Resolve(after)
	for _, from := range fromValues {
		for _, to := range toValues {
			for _, protocol := range protocolValues {
				if portRangeMatches(from, to, protocol, *portRange.Port, portRange.Protocols) {
					return true
				}
			}
		}
	}
	return false
}

func indexedValueAt(values []IndexedValue, index int) (any, bool) {
	for _, value := range values {
		if value.Index == index {
			return value.Value, true
		}
	}
	return nil, false
}

func anyAttributeMatches(values []any, expected any, contains string) bool {
	for _, value := range values {
		if attributeValueMatches(value, expected, contains) {
			return true
		}
	}
	return false
}

func portRangeMatches(from, to, protocol any, port int, protocols []string) bool {
	fromPort, ok := numericPort(from)
	if !ok {
		return false
	}
	toPort, ok := numericPort(to)
	if !ok || !portInRange(fromPort, toPort, port) {
		return false
	}
	actualProtocol, ok := normalizedProtocol(protocol)
	if !ok || actualProtocol == "-1" {
		return false
	}
	for _, allowed := range protocols {
		if expected, ok := normalizedProtocol(allowed); ok && actualProtocol == expected {
			return true
		}
	}
	return false
}

func numericPort(value any) (float64, bool) {
	port, ok := value.(float64)
	return port, ok && !math.IsNaN(port) && !math.IsInf(port, 0) && math.Trunc(port) == port
}

func portInRange(from, to float64, port int) bool {
	return from <= float64(port) && float64(port) <= to
}

func normalizedProtocol(value any) (string, bool) {
	protocol, ok := value.(string)
	if !ok || strings.TrimSpace(protocol) == "" {
		return "", false
	}
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case "6":
		return "tcp", true
	case "17":
		return "udp", true
	default:
		return strings.ToLower(strings.TrimSpace(protocol)), true
	}
}

func matchesCorrelatedAttributes(after, before map[string]any, match RuleMatch) (bool, bool) {
	first, err := ParsePath(match.AttributePath)
	if err != nil {
		return false, false
	}
	second, err := ParsePath(match.AttributePath2)
	if err != nil || first.wildcardPrefix == "" || first.wildcardPrefix != second.wildcardPrefix {
		return false, false
	}

	firstValues := resolveIndexed(first, after, before)
	secondValues := resolveIndexed(second, after, before)
	for _, firstValue := range firstValues {
		if !attributeValueMatches(firstValue.Value, match.Value, match.Contains) {
			continue
		}
		for _, secondValue := range secondValues {
			if firstValue.Index == secondValue.Index && attributeValueMatches(secondValue.Value, match.Value2, match.Contains2) {
				return true, true
			}
		}
	}
	return false, true
}

func resolveIndexed(path Path, after, before map[string]any) []IndexedValue {
	values := path.ResolveIndexed(after)
	if len(values) == 0 {
		values = path.ResolveIndexed(before)
	}
	return values
}

func attributeValueMatches(value, expected any, contains string) bool {
	if contains != "" {
		return containsValue(value, contains)
	}
	return expected == nil || valuesEqual(value, expected)
}

func containsValue(value any, expected string) bool {
	switch value := value.(type) {
	case string:
		return strings.Contains(value, expected)
	case []any:
		for _, element := range value {
			if text, ok := element.(string); ok && text == expected {
				return true
			}
		}
	}
	return false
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

// valuesEqual compares formatted values because YAML integers decode as int and JSON numbers as float64.
func valuesEqual(a, b any) bool {
	return fmt.Sprintf("%v", a) == fmt.Sprintf("%v", b)
}
