// Package config loads, validates, and exposes .terraspin.yml configuration.
package config

import (
	_ "embed"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Config is the top-level .terraspin.yml structure.
type Config struct {
	Version      int          `yaml:"version"`
	LLM          *LLMConfig   `yaml:"llm,omitempty"`
	Risk         *RiskConfig  `yaml:"risk,omitempty"`
	Rules        []Rule       `yaml:"rules,omitempty"`
	BuiltinRules *bool        `yaml:"builtin_rules,omitempty"`
	DisableRules []string     `yaml:"disable_rules,omitempty"`
	Slack        *SlackConfig `yaml:"slack,omitempty"`
}

// LLMConfig holds LLM provider configuration.
type LLMConfig struct {
	Provider        string `yaml:"provider"`
	Model           string `yaml:"model"`
	Timeout         string `yaml:"timeout"`
	MaxRetries      int    `yaml:"max_retries"`
	FallbackToRules bool   `yaml:"fallback_to_rules"`
	modelExplicit   bool
}

// ExplicitModel returns the user-configured model, excluding loader defaults.
func (c *LLMConfig) ExplicitModel() string {
	if c != nil && c.modelExplicit {
		return c.Model
	}
	return ""
}

// RiskConfig holds risk behavior settings.
type RiskConfig struct {
	FailOn string `yaml:"fail_on"`
}

// SlackConfig holds Slack webhook settings.
type SlackConfig struct {
	WebhookURLEnv string   `yaml:"webhook_url_env"`
	NotifyOn      []string `yaml:"notify_on"`
	Channel       string   `yaml:"channel"`
}

// Rule defines a custom risk rule.
type Rule struct {
	ID          string    `yaml:"id"`
	Severity    string    `yaml:"severity"`
	Description string    `yaml:"description"`
	Remediation string    `yaml:"remediation,omitempty"`
	Match       RuleMatch `yaml:"match"`
}

// RuleMatch defines the conditions for a rule to trigger.
type RuleMatch struct {
	ResourceTypePattern string           `yaml:"resource_type_pattern,omitempty"`
	AttributePath       string           `yaml:"attribute_path,omitempty"`
	AttributePath2      string           `yaml:"attribute_path_2,omitempty"`
	Value               any              `yaml:"value,omitempty"`
	Value2              any              `yaml:"value_2,omitempty"`
	Contains            string           `yaml:"contains,omitempty"`
	Contains2           string           `yaml:"contains_2,omitempty"`
	PortRange           *PortRange       `yaml:"port_range,omitempty"`
	PolicyStatement     *PolicyStatement `yaml:"policy_statement,omitempty"`
	Action              string           `yaml:"action,omitempty"`
	WorkspacePattern    string           `yaml:"workspace_pattern,omitempty"`
}

// PolicyStatement matches conditions within a single decoded policy statement.
type PolicyStatement struct {
	Path       string   `yaml:"path"`
	Effect     string   `yaml:"effect"`
	Principals []string `yaml:"principals,omitempty"`
	Action     string   `yaml:"action,omitempty"`
	Resource   string   `yaml:"resource,omitempty"`
}

// PortRange matches a port and protocol against values in a resource change.
type PortRange struct {
	From      string   `yaml:"from"`
	To        string   `yaml:"to"`
	Protocol  string   `yaml:"protocol"`
	Port      *int     `yaml:"port"`
	Protocols []string `yaml:"protocols"`
}

// RuleMatchResult describes a single rule match on a resource.
type RuleMatchResult struct {
	RuleID      string `json:"rule_id"`
	Severity    string `json:"severity"`
	Description string `json:"description"`
	Remediation string `json:"remediation,omitempty"`
	Source      string `json:"source"`
	Address     string `json:"address"`
}

// UnevaluatedRule identifies a rule whose required plan paths are unknown.
type UnevaluatedRule struct {
	RuleID  string   `json:"rule_id"`
	Address string   `json:"address"`
	Paths   []string `json:"paths"`
}

// UnevaluatedGroup combines unknown paths and rule IDs for one resource.
type UnevaluatedGroup struct {
	Address string
	Paths   []string
	RuleIDs []string
}

// GroupUnevaluatedRules combines rule-level results into one resource line.
func GroupUnevaluatedRules(rules []UnevaluatedRule) []UnevaluatedGroup {
	type group struct {
		paths map[string]struct{}
		ids   map[string]struct{}
	}
	byAddress := make(map[string]*group)
	for _, rule := range rules {
		current := byAddress[rule.Address]
		if current == nil {
			current = &group{paths: make(map[string]struct{}), ids: make(map[string]struct{})}
			byAddress[rule.Address] = current
		}
		current.ids[rule.RuleID] = struct{}{}
		for _, path := range rule.Paths {
			current.paths[path] = struct{}{}
		}
	}
	addresses := make([]string, 0, len(byAddress))
	for address := range byAddress {
		addresses = append(addresses, address)
	}
	sort.Strings(addresses)
	groups := make([]UnevaluatedGroup, 0, len(addresses))
	for _, address := range addresses {
		current := byAddress[address]
		group := UnevaluatedGroup{Address: address}
		for path := range current.paths {
			group.Paths = append(group.Paths, path)
		}
		for id := range current.ids {
			group.RuleIDs = append(group.RuleIDs, id)
		}
		sort.Strings(group.Paths)
		sort.Strings(group.RuleIDs)
		groups = append(groups, group)
	}
	return groups
}

// String formats a resource-level unevaluated summary without attribute values.
func (group UnevaluatedGroup) String() string {
	verb := "are"
	if len(group.Paths) == 1 {
		verb = "is"
	}
	return fmt.Sprintf("%s: %s %s unknown until apply; not evaluated: %s", group.Address, strings.Join(group.Paths, ", "), verb, strings.Join(group.RuleIDs, ", "))
}

// DefaultConfig returns a config with LLM defaults.
func DefaultConfig() *Config {
	return &Config{
		Version: 1,
		LLM: &LLMConfig{
			Provider:        "claude",
			Model:           "claude-sonnet-4-6",
			Timeout:         "30s",
			MaxRetries:      2,
			FallbackToRules: true,
		},
	}
}

// Load reads and validates a .terraspin.yml file.
// Returns bare config (version only) if file doesn't exist.
func Load(path string) (*Config, error) {
	if path == "" {
		path = ".terraspin.yml"
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Config{Version: 1}, nil
		}
		return nil, fmt.Errorf("config: read %s: %w", path, err)
	}
	cfg := DefaultConfig()
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("config: parse %s: %w", path, err)
	}
	var fields struct {
		LLM map[string]any `yaml:"llm"`
	}
	if err := yaml.Unmarshal(data, &fields); err != nil {
		return nil, fmt.Errorf("config: parse %s: %w", path, err)
	}
	if _, ok := fields.LLM["model"]; ok && cfg.LLM != nil {
		cfg.LLM.modelExplicit = true
	}
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("config: validate %s: %w", path, err)
	}
	return cfg, nil
}

//go:embed builtin_rules.yaml
var builtinRulesYAML []byte

func builtinRules() ([]Rule, error) {
	var data struct {
		Rules []Rule `yaml:"rules"`
	}
	if err := yaml.Unmarshal(builtinRulesYAML, &data); err != nil {
		return nil, fmt.Errorf("parse built-in rules: %w", err)
	}
	return data.Rules, nil
}

func (c *Config) builtinRulesEnabled() bool {
	return c.BuiltinRules == nil || *c.BuiltinRules
}

func (c *Config) validate() error {
	if c.Version != 1 {
		return fmt.Errorf("unsupported version %d", c.Version)
	}
	if c.LLM != nil {
		if _, err := time.ParseDuration(c.LLM.Timeout); err != nil {
			return fmt.Errorf("llm.timeout: %q is not a valid duration", c.LLM.Timeout)
		}
		if c.LLM.MaxRetries < 0 {
			return fmt.Errorf("llm.max_retries: must be non-negative")
		}
	}
	builtins, err := builtinRules()
	if err != nil {
		return err
	}
	builtinIDs := make(map[string]struct{}, len(builtins))
	for _, rule := range builtins {
		builtinIDs[rule.ID] = struct{}{}
	}
	for _, id := range c.DisableRules {
		if _, ok := builtinIDs[id]; !ok {
			ids := make([]string, 0, len(builtinIDs))
			for id := range builtinIDs {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			return fmt.Errorf("disable_rules: unknown built-in rule %q (available: %s)", id, strings.Join(ids, ", "))
		}
	}
	for i, r := range c.Rules {
		if _, ok := builtinIDs[r.ID]; ok {
			return fmt.Errorf("rules[%q]: conflicts with built-in rule", r.ID)
		}
		if r.ID == "" {
			return fmt.Errorf("rules[%d]: id is required", i)
		}
		switch r.Severity {
		case "critical", "high", "medium", "low":
		default:
			return fmt.Errorf("rules[%q]: invalid severity %q", r.ID, r.Severity)
		}
		if r.Match.ResourceTypePattern == "" && r.Match.Action == "" && r.Match.PolicyStatement == nil {
			return fmt.Errorf("rules[%q]: at least one match condition required", r.ID)
		}
		if policy := r.Match.PolicyStatement; policy != nil {
			path, err := ParsePath(policy.Path)
			if err != nil || path.wildcardPrefix != "" {
				return fmt.Errorf("rules[%q]: policy_statement.path %q must be valid and cannot contain [*]", r.ID, policy.Path)
			}
			switch policy.Effect {
			case "Allow", "Deny":
			default:
				return fmt.Errorf("rules[%q]: policy_statement.effect must be Allow or Deny", r.ID)
			}
			for _, principal := range policy.Principals {
				if principal != "*" && principal != "AWS:*" {
					return fmt.Errorf("rules[%q]: policy_statement.principals may contain only %q and %q", r.ID, "*", "AWS:*")
				}
			}
			if len(policy.Principals) == 0 && policy.Action == "" && policy.Resource == "" {
				return fmt.Errorf("rules[%q]: policy_statement requires principals, action, or resource", r.ID)
			}
			if r.Match.AttributePath != "" {
				return fmt.Errorf("rules[%q]: policy_statement cannot be combined with attribute_path", r.ID)
			}
			if r.Match.AttributePath2 != "" {
				return fmt.Errorf("rules[%q]: policy_statement cannot be combined with attribute_path_2", r.ID)
			}
			if r.Match.PortRange != nil {
				return fmt.Errorf("rules[%q]: policy_statement cannot be combined with port_range", r.ID)
			}
		}
		for _, path := range []struct {
			name  string
			value string
		}{
			{"attribute_path", r.Match.AttributePath},
			{"attribute_path_2", r.Match.AttributePath2},
		} {
			if path.value == "" {
				continue
			}
			if _, err := ParsePath(path.value); err != nil {
				return fmt.Errorf("rules[%q]: %s %q: %w", r.ID, path.name, path.value, err)
			}
		}
		if portRange := r.Match.PortRange; portRange != nil {
			if r.Match.AttributePath2 != "" {
				return fmt.Errorf("rules[%q]: port_range cannot be combined with attribute_path_2", r.ID)
			}
			if portRange.Port == nil || *portRange.Port < 0 || *portRange.Port > 65535 {
				return fmt.Errorf("rules[%q]: port_range.port must be between 0 and 65535", r.ID)
			}
			if len(portRange.Protocols) == 0 {
				return fmt.Errorf("rules[%q]: port_range.protocols must not be empty", r.ID)
			}
			for _, protocol := range portRange.Protocols {
				if strings.TrimSpace(protocol) == "" {
					return fmt.Errorf("rules[%q]: port_range.protocols must not contain empty values", r.ID)
				}
				if strings.TrimSpace(protocol) == "-1" {
					return fmt.Errorf("rules[%q]: port_range.protocols must not contain -1", r.ID)
				}
			}
			paths := []struct {
				name  string
				value string
				path  Path
			}{
				{name: "from", value: portRange.From},
				{name: "to", value: portRange.To},
				{name: "protocol", value: portRange.Protocol},
			}
			for i := range paths {
				path, err := ParsePath(paths[i].value)
				if err != nil {
					return fmt.Errorf("rules[%q]: port_range.%s %q: %w", r.ID, paths[i].name, paths[i].value, err)
				}
				paths[i].path = path
			}
			wildcardPrefix := paths[0].path.wildcardPrefix
			for _, path := range paths[1:] {
				if path.path.wildcardPrefix != wildcardPrefix {
					return fmt.Errorf("rules[%q]: port_range.%s must use the same wildcard form and prefix as port_range.from, port_range.to, and port_range.protocol", r.ID, path.name)
				}
			}
			if r.Match.AttributePath != "" {
				attributePath, _ := ParsePath(r.Match.AttributePath)
				if attributePath.wildcardPrefix != wildcardPrefix {
					return fmt.Errorf("rules[%q]: attribute_path must use the same wildcard form and prefix as port_range.from, port_range.to, and port_range.protocol", r.ID)
				}
			}
		}
	}
	return nil
}
