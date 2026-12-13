package setting

import (
	"testing"

	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/ip_rate_limit_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadIPRateLimitRules(t *testing.T, value string) {
	t.Helper()
	previous := config.GlobalConfig.ExportAllConfigs()
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{ip_rate_limit_setting.RulesOption: value}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(previous))
	})
}

func TestIPRateLimitRuleValidation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value string
	}{
		{"missing name", `[{"count":10,"window_seconds":60,"scope":"relay"}]`},
		{"zero window", `[{"name":"a","count":10,"window_seconds":0,"scope":"relay"}]`},
		{"negative count", `[{"name":"a","count":-1,"window_seconds":60,"scope":"relay"}]`},
		{"unknown scope", `[{"name":"a","count":10,"window_seconds":60,"scope":"v1"}]`},
		{"bad path", `[{"name":"a","count":10,"window_seconds":60,"scope":"relay","path_prefixes":["v1"]}]`},
		{"duplicate id", `[{"id":1,"name":"a","count":1,"window_seconds":60,"scope":"relay"},{"id":1,"name":"b","count":1,"window_seconds":60,"scope":"api"}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Error(t, ip_rate_limit_setting.ValidateJSON(tc.value))
		})
	}
	assert.NoError(t, ip_rate_limit_setting.ValidateJSON(`[{"name":"a","count":10,"window_seconds":60,"scope":"relay"}]`))
}

func TestIPRateLimitRuleMatching(t *testing.T) {
	loadIPRateLimitRules(t, `[
		{"id":1,"name":"all relay","count":100,"window_seconds":60,"scope":"relay","enabled":true},
		{"id":2,"name":"vip api","count":5,"window_seconds":60,"scope":"api","groups":["vip"],"path_prefixes":["/v1/"],"enabled":true},
		{"id":3,"name":"disabled","count":1,"window_seconds":60,"scope":"relay","enabled":false}
	]`)

	relayRules := ip_rate_limit_setting.ApplicableRules(ip_rate_limit_setting.ScopeRelay, true)
	require.Len(t, relayRules, 1)
	assert.Equal(t, 1, relayRules[0].ID)

	apiRules := ip_rate_limit_setting.ApplicableRules(ip_rate_limit_setting.ScopeAPI, true)
	require.Len(t, apiRules, 1)

	rule := apiRules[0]
	assert.True(t, rule.AppliesTo("/v1/chat/completions", "vip"))
	assert.False(t, rule.AppliesTo("/v1/chat/completions", "default"))
	assert.False(t, rule.AppliesTo("/api/status", "vip"))

	allRules := ip_rate_limit_setting.ApplicableRules(ip_rate_limit_setting.ScopeRelay, false)
	assert.Len(t, allRules, 2, "the public view may list disabled rules")
}

func TestIPRateLimitPublicRules(t *testing.T) {
	loadIPRateLimitRules(t, `[
		{"id":1,"name":"public","count":100,"window_seconds":60,"scope":"relay","enabled":true,"public":true},
		{"id":2,"name":"private","count":5,"window_seconds":60,"scope":"relay","enabled":true}
	]`)
	assert.Nil(t, ip_rate_limit_setting.GetPublicRules(false))
	rules := ip_rate_limit_setting.GetPublicRules(true)
	require.Len(t, rules, 1)
	assert.Equal(t, "public", rules[0].Name)
}
