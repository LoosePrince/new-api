package channel_model_setting

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

// ConfigsOption stores per-channel model overrides. Each key is
// "<channel id>::<model name>" and each value only carries the fields that
// differ from the global model configuration; unset fields inherit it.
const ConfigsOption = "channel_model_setting.configs"

// maxChannelModelConfigs bounds the stored override map so a malformed option
// cannot make price resolution and option export arbitrarily expensive.
const maxChannelModelConfigs = 20000

const maxChannelModelContextLength = math.MaxInt32 / 2

// ModelConfig is the per-channel override of one model. Pointer fields keep an
// explicit zero (a free model) distinct from "inherit the global value".
type ModelConfig struct {
	ModelPrice           *float64 `json:"model_price,omitempty"`
	ModelRatio           *float64 `json:"model_ratio,omitempty"`
	CompletionRatio      *float64 `json:"completion_ratio,omitempty"`
	CacheRatio           *float64 `json:"cache_ratio,omitempty"`
	CreateCacheRatio     *float64 `json:"create_cache_ratio,omitempty"`
	ImageRatio           *float64 `json:"image_ratio,omitempty"`
	AudioRatio           *float64 `json:"audio_ratio,omitempty"`
	AudioCompletionRatio *float64 `json:"audio_completion_ratio,omitempty"`
	BillingMode          string   `json:"billing_mode,omitempty"`
	BillingExpr          string   `json:"billing_expr,omitempty"`
	ContextLength        int      `json:"context_length,omitempty"`
	Description          string   `json:"description,omitempty"`
	Icon                 string   `json:"icon,omitempty"`
	Tags                 string   `json:"tags,omitempty"`
	Endpoints            []string `json:"endpoints,omitempty"`
}

// HasPricing reports whether the override changes how the request is charged.
func (c ModelConfig) HasPricing() bool {
	return c.ModelPrice != nil || c.ModelRatio != nil || c.CompletionRatio != nil ||
		c.CacheRatio != nil || c.CreateCacheRatio != nil || c.ImageRatio != nil ||
		c.AudioRatio != nil || c.AudioCompletionRatio != nil || c.BillingMode != ""
}

// HasMetadata reports whether the override changes catalogue metadata.
func (c ModelConfig) HasMetadata() bool {
	return c.Description != "" || c.Icon != "" || c.Tags != "" || len(c.Endpoints) > 0
}

type channelModelSettings struct {
	Configs map[string]ModelConfig `json:"configs"`
}

var settings = channelModelSettings{Configs: map[string]ModelConfig{}}

// ConfigsName is the registered configuration module name.
const ConfigsName = "channel_model_setting"

func init() {
	config.GlobalConfig.Register(ConfigsName, &settings)
}

// channelMutations serializes the read-modify-write of ConfigsOption inside
// this process; multi-instance deployments rely on option sync to converge.
var channelMutations sync.Mutex

// UpdateOptions applies update to a fresh copy of the stored override map and
// returns the new stored value. update returns a changed flag; when nothing
// changed the current value is returned untouched.
func UpdateOptions(update func(map[string]ModelConfig) bool) (string, error) {
	channelMutations.Lock()
	defer channelMutations.Unlock()
	current := storedValue()
	configs := map[string]ModelConfig{}
	if err := common.UnmarshalJsonStr(current, &configs); err != nil {
		return "", fmt.Errorf("%s must be a JSON object: %w", ConfigsOption, err)
	}
	if configs == nil {
		configs = map[string]ModelConfig{}
	}
	if !update(configs) {
		return current, nil
	}
	encoded, err := common.Marshal(configs)
	if err != nil {
		return "", err
	}
	return string(encoded), ValidateJSON(string(encoded))
}

func storedValue() string {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	return common.OptionMap[ConfigsOption]
}

// Key joins a channel id and model name into the stored override key.
func Key(channelID int, model string) string {
	return strconv.Itoa(channelID) + "::" + model
}

// SplitKey parses a stored override key.
func SplitKey(key string) (channelID int, model string, ok bool) {
	channel, name, found := strings.Cut(key, "::")
	if !found {
		return 0, "", false
	}
	channelID, err := strconv.Atoi(channel)
	if err != nil || channelID <= 0 {
		return 0, "", false
	}
	model = strings.TrimSpace(name)
	if model == "" || model != name || len(model) > 255 {
		return 0, "", false
	}
	return channelID, model, true
}

// Get returns the override configured for one channel and model.
func Get(channelID int, model string) (ModelConfig, bool) {
	if channelID <= 0 || model == "" {
		return ModelConfig{}, false
	}
	override, ok := settings.Configs[Key(channelID, model)]
	if !ok {
		// An "auto" channel id never reaches here; a routed name may still
		// differ from the billing name, so retry the wildcard-normalized name.
		normalized := ratio_setting.FormatMatchingModelName(model)
		if normalized != "" && normalized != model {
			override, ok = settings.Configs[Key(channelID, normalized)]
		}
	}
	return override, ok
}

// ContextLengthOf returns the channel override's context limit, or 0 when the
// channel does not override it.
func ContextLengthOf(channelID int, model string) int {
	override, ok := Get(channelID, model)
	if !ok {
		return 0
	}
	return override.ContextLength
}

// Effective is one channel model's resolved configuration: every value the
// global model configuration would supply is filled in, so two channels can be
// compared and the relay can charge without further lookups.
type Effective struct {
	UsePrice             bool
	ModelPrice           float64
	ModelRatio           float64
	ConfiguredRatio      bool
	CompletionRatio      float64
	CacheRatio           float64
	CreateCacheRatio     float64
	ImageRatio           float64
	AudioRatio           float64
	AudioCompletionRatio float64
	BillingMode          string
	BillingExpr          string
	ContextLength        int
	Description          string
	Icon                 string
	Tags                 string
	Endpoints            []string
}

// Resolve applies one channel's override on top of the global model pricing.
// A channel without an override resolves exactly like the global model.
func Resolve(channelID int, model string) Effective {
	override, _ := Get(channelID, model)
	effective := Effective{
		BillingMode:   billing_setting.GetBillingMode(model),
		ContextLength: override.ContextLength,
		Description:   override.Description,
		Icon:          override.Icon,
		Tags:          override.Tags,
		Endpoints:     override.Endpoints,
	}
	if expression, ok := billing_setting.GetBillingExpr(model); ok {
		effective.BillingExpr = expression
	}

	modelPrice, usePrice := ratio_setting.GetModelPrice(model, false)
	if override.ModelPrice != nil {
		modelPrice, usePrice = *override.ModelPrice, true
	}
	effective.ModelPrice, effective.UsePrice = modelPrice, usePrice

	modelRatio, configured, _ := ratio_setting.GetModelRatio(model)
	if override.ModelRatio != nil {
		modelRatio, configured = *override.ModelRatio, true
	}
	effective.ModelRatio, effective.ConfiguredRatio = modelRatio, configured
	cacheRatio, _ := ratio_setting.GetCacheRatio(model)
	createCacheRatio, _ := ratio_setting.GetCreateCacheRatio(model)
	imageRatio, _ := ratio_setting.GetImageRatio(model)
	effective.CompletionRatio = fallbackFloat(override.CompletionRatio, ratio_setting.GetCompletionRatio(model))
	effective.CacheRatio = fallbackFloat(override.CacheRatio, cacheRatio)
	effective.CreateCacheRatio = fallbackFloat(override.CreateCacheRatio, createCacheRatio)
	effective.ImageRatio = fallbackFloat(override.ImageRatio, imageRatio)
	effective.AudioRatio = fallbackFloat(override.AudioRatio, ratio_setting.GetAudioRatio(model))
	effective.AudioCompletionRatio = fallbackFloat(override.AudioCompletionRatio, ratio_setting.GetAudioCompletionRatio(model))

	if override.BillingMode != "" {
		effective.BillingMode = override.BillingMode
		if override.BillingMode == billing_setting.BillingModeTieredExpr {
			effective.BillingExpr = override.BillingExpr
		} else {
			effective.BillingExpr = ""
		}
	}
	return effective
}

func fallbackFloat(override *float64, inherited float64) float64 {
	if override != nil {
		return *override
	}
	return inherited
}

// Fingerprint describes the effective settings that decide the public identity
// of a channel model. Channels with equal fingerprints merge in public
// catalogues; any difference exposes a separate model entry.
func (e Effective) Fingerprint() string {
	encoded, _ := common.Marshal([]any{
		e.UsePrice, e.ModelPrice, e.ModelRatio, e.CompletionRatio,
		e.CacheRatio, e.CreateCacheRatio, e.ImageRatio, e.AudioRatio, e.AudioCompletionRatio,
		e.BillingMode, e.BillingExpr, e.ContextLength,
		e.Description, e.Icon, e.Tags, e.Endpoints,
	})
	return string(encoded)
}

// IsOption reports whether key belongs to this configuration.
func IsOption(key string) bool {
	return key == ConfigsOption
}

// ValidateOption validates one stored option value.
func ValidateOption(key, value string) error {
	if key != ConfigsOption {
		return nil
	}
	return ValidateJSON(value)
}

// ValidateJSON checks one stored value of ConfigsOption.
func ValidateJSON(value string) error {
	var configs map[string]ModelConfig
	if err := common.UnmarshalJsonStr(value, &configs); err != nil {
		return fmt.Errorf("%s must be a JSON object keyed by channel id and model name", ConfigsOption)
	}
	if len(configs) > maxChannelModelConfigs {
		return fmt.Errorf("%s must not exceed %d entries", ConfigsOption, maxChannelModelConfigs)
	}
	for key, override := range configs {
		if _, _, ok := SplitKey(key); !ok {
			return fmt.Errorf("%s: invalid key %q, expected \"<channel id>::<model>\"", ConfigsOption, key)
		}
		if err := override.validate(); err != nil {
			return fmt.Errorf("%s: %s: %w", ConfigsOption, key, err)
		}
	}
	return nil
}

func (c ModelConfig) validate() error {
	for name, value := range map[string]*float64{
		"model_price": c.ModelPrice, "model_ratio": c.ModelRatio,
		"completion_ratio": c.CompletionRatio, "cache_ratio": c.CacheRatio,
		"create_cache_ratio": c.CreateCacheRatio, "image_ratio": c.ImageRatio,
		"audio_ratio": c.AudioRatio, "audio_completion_ratio": c.AudioCompletionRatio,
	} {
		if value != nil && (!isValidRatio(*value)) {
			return fmt.Errorf("%s must be a finite non-negative number", name)
		}
	}
	if c.ContextLength < 0 || c.ContextLength > maxChannelModelContextLength {
		return fmt.Errorf("context_length must be between 1 and %d", maxChannelModelContextLength)
	}
	if len([]rune(c.Description)) > 4096 {
		return fmt.Errorf("description must not exceed 4096 characters")
	}
	if len(c.Icon) > 128 {
		return fmt.Errorf("icon must not exceed 128 characters")
	}
	if len(c.Tags) > 255 {
		return fmt.Errorf("tags must not exceed 255 characters")
	}
	if len(c.Endpoints) > 64 {
		return fmt.Errorf("endpoints must not exceed 64 entries")
	}
	for _, endpoint := range c.Endpoints {
		if strings.TrimSpace(endpoint) == "" || len(endpoint) > 64 {
			return fmt.Errorf("endpoints must be non-empty names of at most 64 characters")
		}
	}
	switch c.BillingMode {
	case "", billing_setting.BillingModeRatio:
		if c.BillingExpr != "" {
			return fmt.Errorf("billing_expr requires billing_mode %s", billing_setting.BillingModeTieredExpr)
		}
	case billing_setting.BillingModeTieredExpr:
		expression := strings.TrimSpace(c.BillingExpr)
		if expression == "" {
			return fmt.Errorf("billing_expr is required for %s", billing_setting.BillingModeTieredExpr)
		}
		if _, err := billingexpr.CompileFromCache(expression); err != nil {
			return fmt.Errorf("invalid billing_expr: %w", err)
		}
	default:
		return fmt.Errorf("billing_mode must be %s or %s", billing_setting.BillingModeRatio, billing_setting.BillingModeTieredExpr)
	}
	return nil
}

func isValidRatio(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0 && value <= 1e9
}
