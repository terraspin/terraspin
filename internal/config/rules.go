package config

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"

	"github.com/terraspin/terraspin/internal/parser"
)

type configuredRule struct {
	rule   Rule
	source string
}

func rulesFor(cfg *Config) []configuredRule {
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
	return rules
}

// EvaluateRules checks configured and built-in rules against a plan and returns matches.
func EvaluateRules(cfg *Config, ast *parser.PlanAST) []RuleMatchResult {
	if cfg == nil {
		return nil
	}
	rules := rulesFor(cfg)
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

// EvaluateUnevaluatedRules reports rules whose matching conditions depend on unknown plan paths.
func EvaluateUnevaluatedRules(cfg *Config, ast *parser.PlanAST) []UnevaluatedRule {
	if cfg == nil {
		return []UnevaluatedRule{}
	}
	rules := rulesFor(cfg)
	results := []UnevaluatedRule{}
	for _, rc := range ast.Changes {
		if rc.Action == parser.ActionNoOp || rc.Action == parser.ActionRead {
			continue
		}
		for _, configured := range rules {
			rule := configured.rule
			if !matchesRuleMetadata(rule, rc, ast.Workspace) || matchRule(rule, rc, ast.Workspace) {
				continue
			}
			paths := uniqueStrings(unknownRulePaths(rule, rc))
			sort.Strings(paths)
			if len(paths) != 0 {
				results = append(results, UnevaluatedRule{RuleID: rule.ID, Address: rc.Address, Paths: paths})
			}
		}
	}
	return results
}

func matchesRuleMetadata(rule Rule, rc parser.ResourceChange, workspace string) bool {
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
	return true
}

func matchRule(rule Rule, rc parser.ResourceChange, workspace string) bool {
	m := rule.Match
	if !matchesRuleMetadata(rule, rc, workspace) {
		return false
	}
	if m.PolicyStatement != nil {
		return matchesPolicyStatement(m.PolicyStatement, rc)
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

type pathEvaluation struct {
	values  map[int][]any
	unknown map[int][]unknownPathValue
}

type unknownPath struct {
	index int
	path  string
	whole bool
}

type unknownPathValue struct {
	path  string
	whole bool
}

func unknownRulePaths(rule Rule, resource parser.ResourceChange) []string {
	match := rule.Match
	if policy := match.PolicyStatement; policy != nil {
		if resource.Action == parser.ActionDelete {
			return nil
		}
		path, err := ParsePath(policy.Path)
		if err == nil {
			var paths []string
			for _, unknown := range resolveUnknownPaths(path, resource.AfterUnknown) {
				paths = append(paths, unknown.path)
			}
			return uniqueStrings(paths)
		}
		return nil
	}
	if match.PortRange != nil {
		return unknownPortRangePaths(match, resource)
	}
	if match.AttributePath != "" && match.AttributePath2 != "" && (match.Value2 != nil || match.Contains2 != "") {
		first, firstErr := ParsePath(match.AttributePath)
		second, secondErr := ParsePath(match.AttributePath2)
		if firstErr == nil && secondErr == nil && first.wildcardPrefix != "" && first.wildcardPrefix == second.wildcardPrefix {
			return correlatedUnknownPaths(first, second, match, resource)
		}
	}

	var paths []string
	for _, condition := range []struct {
		path     string
		expected any
		contains string
		active   bool
	}{
		{match.AttributePath, match.Value, match.Contains, match.AttributePath != ""},
		{match.AttributePath2, match.Value2, match.Contains2, match.AttributePath2 != "" && (match.Value2 != nil || match.Contains2 != "")},
	} {
		if !condition.active {
			continue
		}
		path, err := ParsePath(condition.path)
		if err != nil {
			return nil
		}
		matched, unknown := attributeCondition(path, condition.expected, condition.contains, resource)
		if !matched && len(unknown) == 0 {
			return nil
		}
		if !matched {
			paths = append(paths, unknown...)
		}
	}
	return uniqueStrings(paths)
}

func attributeCondition(path Path, expected any, contains string, resource parser.ResourceChange) (bool, []string) {
	values := evaluatePath(path, resource)
	indices := evaluationIndices(values)
	var unknown []string
	for _, index := range indices {
		matched, paths := attributeAt(values, index, expected, contains)
		if matched {
			return true, nil
		}
		unknown = append(unknown, paths...)
	}
	return false, uniqueStrings(unknown)
}

func correlatedUnknownPaths(first, second Path, match RuleMatch, resource parser.ResourceChange) []string {
	firstValues, secondValues := evaluatePath(first, resource), evaluatePath(second, resource)
	indices := evaluationIndices(firstValues, secondValues)
	var paths []string
	for _, index := range indices {
		firstMatch, firstUnknown := attributeAt(firstValues, index, match.Value, match.Contains)
		secondMatch, secondUnknown := attributeAt(secondValues, index, match.Value2, match.Contains2)
		if (firstMatch || len(firstUnknown) != 0) && (secondMatch || len(secondUnknown) != 0) {
			if !firstMatch {
				paths = append(paths, firstUnknown...)
			}
			if !secondMatch {
				paths = append(paths, secondUnknown...)
			}
		}
	}
	return uniqueStrings(paths)
}

func unknownPortRangePaths(match RuleMatch, resource parser.ResourceChange) []string {
	portRange := match.PortRange
	if portRange == nil || portRange.Port == nil {
		return nil
	}
	fromPath, fromErr := ParsePath(portRange.From)
	toPath, toErr := ParsePath(portRange.To)
	protocolPath, protocolErr := ParsePath(portRange.Protocol)
	if fromErr != nil || toErr != nil || protocolErr != nil {
		return nil
	}
	from, to, protocol := evaluatePath(fromPath, resource), evaluatePath(toPath, resource), evaluatePath(protocolPath, resource)
	var attribute pathEvaluation
	if match.AttributePath != "" {
		path, err := ParsePath(match.AttributePath)
		if err != nil {
			return nil
		}
		attribute = evaluatePath(path, resource)
	}
	indices := evaluationIndices(from, to, protocol, attribute)
	var paths []string
	for _, index := range indices {
		var attributeUnknown []string
		if match.AttributePath != "" {
			matched, unknown := attributeAt(attribute, index, match.Value, match.Contains)
			attributeUnknown = unknown
			if !matched && len(unknown) == 0 {
				continue
			}
		}
		fromValues, fromUnknown, fromPresent := valuesAt(from, index)
		toValues, toUnknown, toPresent := valuesAt(to, index)
		protocolValues, protocolUnknown, protocolPresent := valuesAt(protocol, index)
		fromKnown, toKnown, protocolKnown := len(fromUnknown) == 0, len(toUnknown) == 0, len(protocolUnknown) == 0
		if (!fromPresent && fromKnown) || (!toPresent && toKnown) || (!protocolPresent && protocolKnown) {
			continue
		}
		if (fromKnown && fromPresent && !anyPortAtMost(fromValues, *portRange.Port)) || (toKnown && toPresent && !anyPortAtLeast(toValues, *portRange.Port)) || (protocolKnown && protocolPresent && !anyAllowedProtocol(protocolValues, portRange.Protocols)) {
			continue
		}
		if len(attributeUnknown) == 0 && len(fromUnknown) == 0 && len(toUnknown) == 0 && len(protocolUnknown) == 0 {
			continue
		}
		paths = append(paths, attributeUnknown...)
		paths = append(paths, unknownPathNames(fromUnknown)...)
		paths = append(paths, unknownPathNames(toUnknown)...)
		paths = append(paths, unknownPathNames(protocolUnknown)...)
	}
	return uniqueStrings(paths)
}

func anyPortAtMost(values []any, port int) bool {
	for _, value := range values {
		if actual, ok := numericPort(value); ok && actual <= float64(port) {
			return true
		}
	}
	return false
}

func anyPortAtLeast(values []any, port int) bool {
	for _, value := range values {
		if actual, ok := numericPort(value); ok && actual >= float64(port) {
			return true
		}
	}
	return false
}

func anyAllowedProtocol(values []any, protocols []string) bool {
	for _, value := range values {
		actual, ok := normalizedProtocol(value)
		if !ok || actual == "-1" {
			continue
		}
		for _, allowed := range protocols {
			if expected, ok := normalizedProtocol(allowed); ok && actual == expected {
				return true
			}
		}
	}
	return false
}

func evaluatePath(path Path, resource parser.ResourceChange) pathEvaluation {
	result := pathEvaluation{values: make(map[int][]any), unknown: make(map[int][]unknownPathValue)}
	if resource.Action == parser.ActionDelete {
		if path.wildcardPrefix != "" {
			for _, value := range path.ResolveIndexed(resource.Before) {
				result.values[value.Index] = append(result.values[value.Index], value.Value)
			}
		} else {
			result.values[-1] = append(result.values[-1], path.Resolve(resource.Before)...)
		}
		return result
	}
	for _, value := range resolveUnknownPaths(path, resource.AfterUnknown) {
		result.unknown[value.index] = append(result.unknown[value.index], unknownPathValue{path: value.path, whole: value.whole})
	}
	if path.wildcardPrefix != "" {
		for _, value := range path.ResolveIndexed(resource.After) {
			result.values[value.Index] = append(result.values[value.Index], value.Value)
		}
	} else if values := path.Resolve(resource.After); len(values) != 0 {
		result.values[-1] = values
	}
	if len(result.values) == 0 && len(result.unknown) == 0 {
		if path.wildcardPrefix != "" {
			for _, value := range path.ResolveIndexed(resource.Before) {
				result.values[value.Index] = append(result.values[value.Index], value.Value)
			}
		} else {
			result.values[-1] = append(result.values[-1], path.Resolve(resource.Before)...)
		}
	}
	return result
}

func resolveUnknownPaths(path Path, root any) []unknownPath {
	var collect func(any, string, int, bool) []unknownPath
	collect = func(node any, prefix string, index int, whole bool) []unknownPath {
		switch value := node.(type) {
		case bool:
			if value && prefix != "" {
				return []unknownPath{{index: index, path: prefix, whole: whole}}
			}
		case []any:
			var paths []unknownPath
			for i, item := range value {
				paths = append(paths, collect(item, fmt.Sprintf("%s[%d]", prefix, i), index, false)...)
			}
			return paths
		case map[string]any:
			keys := make([]string, 0, len(value))
			for key := range value {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			var paths []unknownPath
			for _, key := range keys {
				child := key
				if prefix != "" {
					child = prefix + "." + key
				}
				paths = append(paths, collect(value[key], child, index, true)...)
			}
			return paths
		}
		return nil
	}
	var resolve func(any, int, int, string) []unknownPath
	resolve = func(node any, segmentIndex, wildcardIndex int, prefix string) []unknownPath {
		if unknown, ok := node.(bool); ok && unknown {
			index := -1
			if path.wildcardPrefix != "" {
				index = wildcardIndex
			}
			return []unknownPath{{index: index, path: prefix, whole: true}}
		}
		if segmentIndex >= len(path.segments) {
			index := -1
			if path.wildcardPrefix != "" {
				index = wildcardIndex
			}
			return collect(node, prefix, index, false)
		}
		object, ok := node.(map[string]any)
		if !ok {
			return nil
		}
		segment := path.segments[segmentIndex]
		child, ok := object[segment.name]
		if !ok {
			return nil
		}
		childPath := segment.name
		if prefix != "" {
			childPath = prefix + "." + segment.name
		}
		if segment.wildcard {
			if unknown, ok := child.(bool); ok && unknown {
				return []unknownPath{{index: -1, path: childPath, whole: true}}
			}
			list, ok := child.([]any)
			if !ok {
				return nil
			}
			var paths []unknownPath
			for index, item := range list {
				paths = append(paths, resolve(item, segmentIndex+1, index, fmt.Sprintf("%s[%d]", childPath, index))...)
			}
			return paths
		}
		if segment.hasIndex {
			if unknown, ok := child.(bool); ok && unknown {
				return []unknownPath{{index: -1, path: childPath, whole: true}}
			}
			list, ok := child.([]any)
			if !ok || segment.index >= len(list) {
				return nil
			}
			return resolve(list[segment.index], segmentIndex+1, wildcardIndex, fmt.Sprintf("%s[%d]", childPath, segment.index))
		}
		return resolve(child, segmentIndex+1, wildcardIndex, childPath)
	}
	paths := resolve(root, 0, -1, "")
	seen := make(map[string]int, len(paths))
	unique := make([]unknownPath, 0, len(paths))
	for _, value := range paths {
		key := fmt.Sprintf("%d\x00%s", value.index, value.path)
		if i, ok := seen[key]; ok {
			unique[i].whole = unique[i].whole || value.whole
			continue
		}
		seen[key] = len(unique)
		unique = append(unique, value)
	}
	return unique
}

func evaluationIndices(paths ...pathEvaluation) []int {
	set := make(map[int]bool)
	for _, path := range paths {
		for index := range path.values {
			set[index] = true
		}
		for index := range path.unknown {
			set[index] = true
		}
	}
	if len(set) == 0 {
		return []int{-1}
	}
	indices := make([]int, 0, len(set))
	for index := range set {
		indices = append(indices, index)
	}
	sort.Ints(indices)
	return indices
}

func unknownPathNames(paths []unknownPathValue) []string {
	names := make([]string, 0, len(paths))
	for _, path := range paths {
		names = append(names, path.path)
	}
	return uniqueStrings(names)
}

func valuesAt(path pathEvaluation, index int) ([]any, []unknownPathValue, bool) {
	unknown := append([]unknownPathValue(nil), path.unknown[index]...)
	if index != -1 {
		unknown = append(unknown, path.unknown[-1]...)
	}
	values, ok := path.values[index]
	if !ok && index != -1 {
		values, ok = path.values[-1]
	}
	return values, unknown, ok && len(values) != 0
}

func attributeAt(path pathEvaluation, index int, expected any, contains string) (bool, []string) {
	values, unknown, present := valuesAt(path, index)
	var paths []string
	wholeUnknown := false
	for _, value := range unknown {
		paths = append(paths, value.path)
		wholeUnknown = wholeUnknown || value.whole
	}
	paths = uniqueStrings(paths)
	if wholeUnknown {
		return false, paths
	}
	if present {
		for _, value := range values {
			if attributeValueMatches(value, expected, contains) {
				return true, nil
			}
		}
	}
	return false, paths
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	unique := make([]string, 0, len(values))
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			unique = append(unique, value)
		}
	}
	return unique
}

func matchesPolicyStatement(match *PolicyStatement, resource parser.ResourceChange) bool {
	if match == nil {
		return false
	}
	path, err := ParsePath(match.Path)
	if err != nil || path.wildcardPrefix != "" {
		return false
	}
	data := resource.After
	if resource.Action == parser.ActionDelete {
		data = resource.Before
	}
	values := path.Resolve(data)
	if len(values) == 0 {
		return false
	}
	policy, ok := values[0].(string)
	if !ok || policy == "" {
		return false
	}
	var document map[string]any
	if err := json.Unmarshal([]byte(policy), &document); err != nil || document == nil {
		return false
	}
	statements, ok := document["Statement"]
	if !ok {
		return false
	}
	var list []any
	switch statements := statements.(type) {
	case map[string]any:
		list = []any{statements}
	case []any:
		list = statements
	default:
		return false
	}
	for _, value := range list {
		statement, ok := value.(map[string]any)
		if !ok || statement["Effect"] != match.Effect {
			continue
		}
		if len(match.Principals) != 0 && !policyPrincipalMatches(statement["Principal"], match.Principals) {
			continue
		}
		if match.Action != "" && !policyValueMatches(statement["Action"], match.Action, true) {
			continue
		}
		if match.Resource != "" && !policyValueMatches(statement["Resource"], match.Resource, false) {
			continue
		}
		return true
	}
	return false
}

func policyPrincipalMatches(value any, expected []string) bool {
	for _, principal := range expected {
		switch principal {
		case "*":
			if value == "*" {
				return true
			}
		case "AWS:*":
			if object, ok := value.(map[string]any); ok && policyValueMatches(object["AWS"], "*", false) {
				return true
			}
		}
	}
	return false
}

func policyValueMatches(value any, expected string, action bool) bool {
	matches := func(actual string) bool {
		if action && expected == "*" {
			return actual == "*" || actual == "*:*"
		}
		return actual == expected
	}
	switch value := value.(type) {
	case string:
		return matches(value)
	case []any:
		for _, item := range value {
			if text, ok := item.(string); ok && matches(text) {
				return true
			}
		}
	}
	return false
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

// valuesEqual compares formatted values because YAML integers decode as int and JSON numbers as float64.
func valuesEqual(a, b any) bool {
	return fmt.Sprintf("%v", a) == fmt.Sprintf("%v", b)
}
