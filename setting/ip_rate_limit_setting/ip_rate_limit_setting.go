package ip_rate_limit_setting

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/config"
)

// RulesOption stores the IP rate limit rule list.
const RulesOption = "ip_rate_limit_setting.rules"

// Scope selects the request kind one rule counts.
const (
	ScopeRelay = "relay"
	ScopeAPI   = "api"
	ScopeWeb   = "web"
)

// maxRules bounds the configured rule list.
const maxRules = 64

// maxRuleDurationSeconds bounds one window at one day, so count*window stays
// inside int64.
const maxRuleDurationSeconds = 24 * 60 * 60

// maxRuleCount is the largest count that cannot overflow int64(count)*window.
const maxRuleCount int64 = math.MaxInt64 / maxRuleDurationSeconds

// Rule is one per-IP request cap. Every enabled rule that applies to a request
// must pass; each counts its own fixed window.
type Rule struct {
	ID int `json:"id"`
	// Name labels the rule in the admin console and on the public home page.
	Name string `json:"name"`
	// Count is the maximum number of matching requests per IP per window.
	Count int `json:"count"`
	// WindowSeconds is the fixed window length.
	WindowSeconds int `json:"window_seconds"`
	// Groups limits the rule to requests of these user groups; empty matches
	// every group.
	Groups []string `json:"groups,omitempty"`
	// PathPrefixes limits the rule to request paths with one of these prefixes;
	// empty matches every path of the scope.
	PathPrefixes []string `json:"path_prefixes,omitempty"`
	// Scope selects the request kinds the rule counts.
	Scope string `json:"scope"`
	// Enabled reports whether the rule currently rejects requests.
	Enabled bool `json:"enabled"`
	// Public publishes the rule on the public home page.
	Public bool `json:"public"`
}

type ipRateLimitSettings struct {
	Rules []Rule `json:"rules"`
}

var settings = ipRateLimitSettings{}

func init() {
	config.GlobalConfig.Register("ip_rate_limit_setting", &settings)
}

// GetRules returns a deep copy of the configured rules.
func GetRules() []Rule {
	rules := make([]Rule, len(settings.Rules))
	for i, rule := range settings.Rules {
		rules[i] = rule
		rules[i].Groups = slices.Clone(rule.Groups)
		rules[i].PathPrefixes = slices.Clone(rule.PathPrefixes)
	}
	return rules
}

// ApplicableRules filters the rules by request kind. enabledOnly skips disabled
// rules, which the public view may still list.
func ApplicableRules(scope string, enabledOnly bool) []Rule {
	rules := GetRules()
	matched := make([]Rule, 0, len(rules))
	for _, rule := range rules {
		if enabledOnly && !rule.Enabled {
			continue
		}
		if rule.Scope == scope {
			matched = append(matched, rule)
		}
	}
	return matched
}

// AppliesTo reports whether a rule counts this request. group is the user
// group the request uses; an empty group only matches rules without a group
// filter.
func (r Rule) AppliesTo(path string, group string) bool {
	if len(r.PathPrefixes) > 0 {
		matched := slices.ContainsFunc(r.PathPrefixes, func(prefix string) bool {
			return strings.HasPrefix(path, prefix)
		})
		if !matched {
			return false
		}
	}
	if len(r.Groups) == 0 {
		return true
	}
	return slices.Contains(r.Groups, group)
}

// PublicRule is the subset of a rule the home page shows.
type PublicRule struct {
	ID            int      `json:"id"`
	Name          string   `json:"name"`
	Count         int      `json:"count"`
	WindowSeconds int      `json:"window_seconds"`
	Groups        []string `json:"groups,omitempty"`
	Scope         string   `json:"scope"`
}

// GetPublicRules returns the published rules, or nil when the public switch is
// off.
func GetPublicRules(enabled bool) []PublicRule {
	if !enabled {
		return nil
	}
	rules := GetRules()
	result := make([]PublicRule, 0, len(rules))
	for _, rule := range rules {
		if !rule.Public {
			continue
		}
		result = append(result, PublicRule{
			ID: rule.ID, Name: rule.Name, Count: rule.Count,
			WindowSeconds: rule.WindowSeconds, Groups: slices.Clone(rule.Groups),
			Scope: rule.Scope,
		})
	}
	return result
}

// ValidateJSON checks one stored value of RulesOption.
func ValidateJSON(value string) error {
	var rules []Rule
	if err := common.UnmarshalJsonStr(value, &rules); err != nil {
		return fmt.Errorf("%s must be a JSON array of rules", RulesOption)
	}
	if len(rules) > maxRules {
		return fmt.Errorf("%s must not exceed %d rules", RulesOption, maxRules)
	}
	seen := make(map[int]struct{}, len(rules))
	for i := range rules {
		if rules[i].ID <= 0 {
			rules[i].ID = i + 1
		}
		if _, duplicate := seen[rules[i].ID]; duplicate {
			return fmt.Errorf("%s: duplicate rule id %d", RulesOption, rules[i].ID)
		}
		seen[rules[i].ID] = struct{}{}
		if err := rules[i].validate(); err != nil {
			return fmt.Errorf("%s: rule %d: %w", RulesOption, rules[i].ID, err)
		}
	}
	return nil
}

func (r Rule) validate() error {
	if strings.TrimSpace(r.Name) == "" || len([]rune(r.Name)) > 100 {
		return errors.New("name is required and must not exceed 100 characters")
	}
	if r.Count < 0 || int64(r.Count) > maxRuleCount {
		return fmt.Errorf("count must be between 0 and %d", maxRuleCount)
	}
	if r.WindowSeconds <= 0 || r.WindowSeconds > maxRuleDurationSeconds {
		return fmt.Errorf("window_seconds must be between 1 and %d", maxRuleDurationSeconds)
	}
	switch r.Scope {
	case ScopeRelay, ScopeAPI, ScopeWeb:
	default:
		return fmt.Errorf("scope must be %s, %s or %s", ScopeRelay, ScopeAPI, ScopeWeb)
	}
	if len(r.Groups) > 100 {
		return errors.New("groups must not exceed 100 entries")
	}
	for _, group := range r.Groups {
		if strings.TrimSpace(group) == "" || len(group) > 64 {
			return errors.New("groups must be non-empty group names of at most 64 characters")
		}
	}
	if len(r.PathPrefixes) > 20 {
		return errors.New("path_prefixes must not exceed 20 entries")
	}
	for _, prefix := range r.PathPrefixes {
		if !strings.HasPrefix(prefix, "/") || len(prefix) > 256 {
			return errors.New("path_prefixes must start with / and be at most 256 characters")
		}
	}
	return nil
}

// IsOption reports whether key belongs to this configuration.
func IsOption(key string) bool {
	return key == RulesOption
}

// ValidateOption validates one stored option value.
func ValidateOption(key, value string) error {
	if key != RulesOption {
		return nil
	}
	return ValidateJSON(value)
}
