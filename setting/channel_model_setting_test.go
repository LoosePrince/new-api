package setting

import (
	"testing"

	"github.com/QuantumNous/new-api/setting/channel_model_setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/context_limit_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadChannelModelConfigs(t *testing.T, value string) {
	t.Helper()
	previous := config.GlobalConfig.ExportAllConfigs()
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{channel_model_setting.ConfigsOption: value}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(previous))
	})
}

func loadContextLimitSetting(t *testing.T, enabled string, defaultLength string, modelLengths string) {
	t.Helper()
	previous := config.GlobalConfig.ExportAllConfigs()
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		context_limit_setting.EnabledOption:       enabled,
		context_limit_setting.DefaultLengthOption: defaultLength,
		context_limit_setting.ModelLengthsOption:  modelLengths,
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(previous))
	})
}

func TestChannelModelConfigInheritsGlobalFields(t *testing.T) {
	loadChannelModelConfigs(t, `{"7::gpt-test":{"model_ratio":2,"context_length":32000}}`)

	override, ok := channel_model_setting.Get(7, "gpt-test")
	require.True(t, ok)
	require.NotNil(t, override.ModelRatio)
	assert.Equal(t, 2.0, *override.ModelRatio)
	assert.Equal(t, 32000, override.ContextLength)

	effective := channel_model_setting.Resolve(7, "gpt-test")
	assert.Equal(t, 2.0, effective.ModelRatio)
	assert.True(t, effective.ConfiguredRatio)
	assert.False(t, effective.UsePrice, "a ratio-only override bills per token")
	assert.Equal(t, 32000, effective.ContextLength)

	// A different channel keeps the global configuration and is therefore a
	// distinct public identity.
	global := channel_model_setting.Resolve(8, "gpt-test")
	assert.NotEqual(t, global.Fingerprint(), effective.Fingerprint())
	assert.Equal(t, channel_model_setting.Resolve(0, "gpt-test").Fingerprint(), global.Fingerprint())
}

func TestChannelModelConfigValidation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value string
	}{
		{"invalid key", `{"7":"x"}`},
		{"negative ratio", `{"7::m":{"model_ratio":-1}}`},
		{"non-finite ratio", `{"7::m":{"model_ratio":1e999}}`},
		{"expression without mode", `{"7::m":{"billing_expr":"p*1"}}`},
		{"tiered without expression", `{"7::m":{"billing_mode":"tiered_expr"}}`},
		{"invalid expression", `{"7::m":{"billing_mode":"tiered_expr","billing_expr":"p +"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Error(t, channel_model_setting.ValidateJSON(tc.value))
		})
	}
	assert.NoError(t, channel_model_setting.ValidateJSON(`{"7::m":{"billing_mode":"tiered_expr","billing_expr":"tier(\"base\", p * 1)"}}`))
}

func TestContextLimitPrecedence(t *testing.T) {
	loadContextLimitSetting(t, "true", "8000", `{"big":128000}`)
	loadChannelModelConfigs(t, `{"7::big":{"context_length":64000}}`)

	assert.Equal(t, 8000, context_limit_setting.LimitFor(0, "unknown"))
	assert.Equal(t, 128000, context_limit_setting.LimitFor(0, "big"))
	// The channel override beats the model override.
	assert.Equal(t, 64000, context_limit_setting.LimitFor(7, "big"))
	// An unrelated channel keeps the model override.
	assert.Equal(t, 128000, context_limit_setting.LimitFor(8, "big"))
}

func TestContextLimitDisabledAppliesNoLimit(t *testing.T) {
	loadContextLimitSetting(t, "false", "8000", `{"big":128000}`)
	assert.Equal(t, 0, context_limit_setting.LimitFor(0, "big"))
	assert.Nil(t, context_limit_setting.GetPublicLimits())
}

func TestContextLimitValidation(t *testing.T) {
	assert.Error(t, context_limit_setting.ValidateOption(context_limit_setting.DefaultLengthOption, "-1"))
	assert.Error(t, context_limit_setting.ValidateOption(context_limit_setting.EnabledOption, "yes"))
	assert.Error(t, context_limit_setting.ValidateOption(context_limit_setting.ModelLengthsOption, `{"m":-1}`))
	assert.NoError(t, context_limit_setting.ValidateOption(context_limit_setting.ModelLengthsOption, `{"m":128000}`))
}

func TestPublicHomeLimitSwitches(t *testing.T) {
	require.NoError(t, ValidatePublicHomeOption(PublicContextLimitEnabledOption, "true"))
	require.NoError(t, ValidatePublicHomeOption(PublicIPRateLimitEnabledOption, "false"))
	assert.Error(t, ValidatePublicHomeOption(PublicContextLimitEnabledOption, "yes"))
}
