package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/channel_model_setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadChannelModelPricing(t *testing.T, value string) {
	t.Helper()
	previous := config.GlobalConfig.ExportAllConfigs()
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{channel_model_setting.ConfigsOption: value}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(previous))
	})
}

func TestParseChannelModelAlias(t *testing.T) {
	for _, tc := range []struct {
		name      string
		input     string
		base      string
		channelID int
		ok        bool
	}{
		{"plain", "gpt-4o", "gpt-4o", 0, false},
		{"alias", "gpt-4o@#12", "gpt-4o", 12, true},
		{"alias with model specifiers", "qwen3-max@thinking:on@#3", "qwen3-max@thinking:on", 3, true},
		{"invalid id", "gpt-4o@#x", "gpt-4o@#x", 0, false},
		{"zero id", "gpt-4o@#0", "gpt-4o@#0", 0, false},
		{"empty base", "@#4", "@#4", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, channelID, ok := ParseChannelModelAlias(tc.input)
			assert.Equal(t, tc.base, base)
			assert.Equal(t, tc.channelID, channelID)
			assert.Equal(t, tc.ok, ok)
		})
	}
	assert.Equal(t, "gpt-4o@#12", ChannelModelAlias("gpt-4o", 12))
}

func TestChannelModelIdentityMergesIdenticalChannels(t *testing.T) {
	loadChannelModelPricing(t, `{}`)
	identity := ResolveChannelModelIdentity("gpt-4o", []int{2, 1})
	assert.Equal(t, "gpt-4o", identity.Name)
	assert.Equal(t, []int{1, 2}, identity.ChannelIDs)
	assert.Empty(t, identity.Aliases)
}

func TestChannelModelIdentitySplitsDifferingChannels(t *testing.T) {
	loadChannelModelPricing(t, `{"3::gpt-4o":{"model_ratio":9}}`)
	identity := ResolveChannelModelIdentity("gpt-4o", []int{1, 2, 3})

	// Channels 1 and 2 keep the plain name; channel 3 differs.
	assert.Equal(t, "gpt-4o", identity.Name)
	assert.Equal(t, []int{1, 2}, identity.ChannelIDs)
	assert.Equal(t, map[string]int{"gpt-4o@#3": 3}, identity.Aliases)
}

func TestChannelModelIdentityKeepsPlainNameOnGlobalConfig(t *testing.T) {
	// Both channels override, so no channel matches the global configuration;
	// the lowest channel id publishes the plain name.
	loadChannelModelPricing(t, `{"1::m":{"model_ratio":2},"2::m":{"model_ratio":3}}`)
	identity := ResolveChannelModelIdentity("m", []int{2, 1})
	assert.Equal(t, "m", identity.Name)
	assert.Equal(t, []int{1}, identity.ChannelIDs)
	assert.Equal(t, map[string]int{"m@#2": 2}, identity.Aliases)
}

func TestChannelServesModelIdentity(t *testing.T) {
	loadChannelModelPricing(t, `{"3::gpt-4o":{"model_ratio":9}}`)
	identities := ResolveChannelModelIdentities(map[string][]int{"gpt-4o": {1, 2, 3}})

	assert.True(t, ChannelServesModelIdentity(identities, "gpt-4o", 1))
	assert.False(t, ChannelServesModelIdentity(identities, "gpt-4o", 3))
	assert.True(t, ChannelServesModelIdentity(identities, "gpt-4o@#3", 3))
	assert.False(t, ChannelServesModelIdentity(identities, "gpt-4o@#3", 1))
	// Unknown models never block a channel.
	assert.True(t, ChannelServesModelIdentity(identities, "other", 9))
}

func TestGetChannelModelUsageTotalsGroupsByChannelAndModel(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Create(&Channel{Id: 1, Name: "east"}).Error)
	require.NoError(t, DB.Create(&Channel{Id: 2, Name: "west"}).Error)
	for _, row := range []QuotaData{
		{ModelName: "gpt-a", ChannelID: 1, CreatedAt: 1000, Count: 2, TokenUsed: 40, Quota: 100},
		{ModelName: "gpt-a", ChannelID: 1, CreatedAt: 1100, Count: 1, TokenUsed: 20, Quota: 50},
		{ModelName: "gpt-a", ChannelID: 2, CreatedAt: 1000, Count: 3, TokenUsed: 30, Quota: 70},
	} {
		require.NoError(t, DB.Create(&row).Error)
	}

	rows, err := GetChannelModelUsageTotals(0, 0)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, LogChannelModel{ChannelID: 1, ChannelName: "east", ModelName: "gpt-a", Requests: 3, Tokens: 60, Quota: 150}, rows[0])
	assert.Equal(t, LogChannelModel{ChannelID: 2, ChannelName: "west", ModelName: "gpt-a", Requests: 3, Tokens: 30, Quota: 70}, rows[1])
}

func loadChannelModelOptions(t *testing.T, value string) {
	t.Helper()
	if common.OptionMap == nil {
		common.OptionMap = map[string]string{}
	}
	require.NoError(t, UpdateOption(channel_model_setting.ConfigsOption, value))
	t.Cleanup(func() {
		require.NoError(t, UpdateOption(channel_model_setting.ConfigsOption, "{}"))
	})
}

func findChannelModelOption(entries []ChannelModelOption, channelID int) (ChannelModelOption, bool) {
	for _, entry := range entries {
		if entry.ChannelID == channelID {
			return entry, true
		}
	}
	return ChannelModelOption{}, false
}

func TestChannelModelOptionEntriesListServingChannels(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Create(&Channel{Id: 1, Name: "east", Models: "gpt-a"}).Error)
	require.NoError(t, DB.Create(&Channel{Id: 5, Name: "west", Models: "claude-b"}).Error)
	require.NoError(t, DB.Create(&Channel{Id: 2, Name: "two", Models: "gpt-a"}).Error)
	require.NoError(t, DB.Create(&Channel{Id: 3, Name: "three", Models: "gpt-a"}).Error)
	ratio := 2.5
	loadChannelModelOptions(t, `{"1::gpt-a":{"model_ratio":2.5}}`)

	page, err := ChannelModelOptionEntries("gpt-a", 1, 10)
	require.NoError(t, err)
	assert.True(t, page.Available)
	assert.Equal(t, 3, page.Total)
	require.Len(t, page.Entries, 3)
	east, ok := findChannelModelOption(page.Entries, 1)
	require.True(t, ok)
	assert.Equal(t, "east", east.ChannelName)
	assert.Equal(t, &ratio, east.Config.ModelRatio)
	assert.Equal(t, ChannelModelConfigsVersion(map[string]channel_model_setting.ModelConfig{
		"1::gpt-a": {ModelRatio: &ratio},
	}), east.Version)

	second, err := ChannelModelOptionEntries("gpt-a", 2, 1)
	require.NoError(t, err)
	require.Len(t, second.Entries, 1)
	assert.Equal(t, 2, second.Entries[0].ChannelID)
	assert.Empty(t, second.Entries[0].Config.ModelRatio)

	missing, err := ChannelModelOptionEntries("claude-c", 1, 10)
	require.NoError(t, err)
	assert.False(t, missing.Available)
	assert.Empty(t, missing.Entries)
}

func TestUpdateChannelModelOptionsSetsAndClearsOverrides(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Create(&Channel{Id: 1, Name: "east", Models: "gpt-a"}).Error)
	loadChannelModelOptions(t, `{}`)
	version := ChannelModelConfigsVersion(map[string]channel_model_setting.ModelConfig{})
	ratio := 3.0
	require.NoError(t, UpdateChannelModelOptions("gpt-a", version, []ChannelModelOptionChange{
		{ChannelID: 1, Config: channel_model_setting.ModelConfig{ModelRatio: &ratio, Description: "east"}},
	}))
	assert.Equal(t, `{"1::gpt-a":{"model_ratio":3,"description":"east"}}`, common.OptionMap[channel_model_setting.ConfigsOption])

	// An empty override removes the entry so the channel inherits again.
	updated := ChannelModelConfigsVersion(map[string]channel_model_setting.ModelConfig{
		"1::gpt-a": {ModelRatio: &ratio, Description: "east"},
	})
	require.NoError(t, UpdateChannelModelOptions("gpt-a", updated, []ChannelModelOptionChange{{ChannelID: 1}}))
	assert.Equal(t, `{}`, common.OptionMap[channel_model_setting.ConfigsOption])
}

func TestUpdateChannelModelOptionsRejectsStaleAndForeignWrites(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Create(&Channel{Id: 1, Name: "east", Models: "gpt-a"}).Error)
	loadChannelModelOptions(t, `{}`)

	err := UpdateChannelModelOptions("gpt-a", "stale-version", []ChannelModelOptionChange{{ChannelID: 1}})
	assert.ErrorIs(t, err, ErrChannelModelOptionConflict)
	assert.Error(t, UpdateChannelModelOptions("gpt-a", ChannelModelConfigsVersion(map[string]channel_model_setting.ModelConfig{}), []ChannelModelOptionChange{{ChannelID: 9}}))
	assert.Equal(t, `{}`, common.OptionMap[channel_model_setting.ConfigsOption])
}
