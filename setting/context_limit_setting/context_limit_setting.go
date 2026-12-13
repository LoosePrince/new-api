package context_limit_setting

import (
	"fmt"
	"maps"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/channel_model_setting"
	"github.com/QuantumNous/new-api/setting/config"
)

// Option keys of the global context limit configuration.
const (
	EnabledOption       = "context_limit_setting.enabled"
	DefaultLengthOption = "context_limit_setting.default_context_length"
	ModelLengthsOption  = "context_limit_setting.model_context_lengths"
)

// maxContextLength bounds one configured limit so request arithmetic cannot
// overflow and a malformed option cannot disable the check through a negative
// value.
const maxContextLength = math.MaxInt32 / 2

// maxModelContextLengths bounds the per-model override map.
const maxModelContextLengths = 5000

// Setting is the global context window limit. A request whose estimated input
// plus declared maximum output exceeds the limit is rejected before billing.
type Setting struct {
	Enabled              bool           `json:"enabled"`
	DefaultContextLength int            `json:"default_context_length"`
	ModelContextLengths  map[string]int `json:"model_context_lengths"`
}

var setting = Setting{ModelContextLengths: map[string]int{}}

func init() {
	config.GlobalConfig.Register("context_limit_setting", &setting)
}

func GetSetting() Setting {
	return Setting{
		Enabled:              setting.Enabled,
		DefaultContextLength: setting.DefaultContextLength,
		ModelContextLengths:  maps.Clone(setting.ModelContextLengths),
	}
}

// LimitFor returns the effective context limit for a channel model, or 0 when
// no limit applies. A channel model override wins over the model override,
// which wins over the global default.
func LimitFor(channelID int, model string) int {
	if !setting.Enabled {
		return 0
	}
	if limit := channel_model_setting.ContextLengthOf(channelID, model); limit > 0 {
		return limit
	}
	if limit, ok := setting.ModelContextLengths[model]; ok && limit > 0 {
		return limit
	}
	if limit := setting.DefaultContextLength; limit > 0 {
		return limit
	}
	return 0
}

// PublicLimits describes the limits a public home page may show.
type PublicLimits struct {
	Enabled              bool           `json:"enabled"`
	DefaultContextLength int            `json:"default_context_length,omitempty"`
	ModelContextLengths  map[string]int `json:"model_context_lengths,omitempty"`
}

// GetPublicLimits returns the limits to publish, or nil when the global switch
// is off.
func GetPublicLimits() *PublicLimits {
	if !setting.Enabled {
		return nil
	}
	return &PublicLimits{
		Enabled:              true,
		DefaultContextLength: setting.DefaultContextLength,
		ModelContextLengths:  maps.Clone(setting.ModelContextLengths),
	}
}

// EffectiveSize reports the largest context limit a value applies: the global
// default if set, otherwise the largest model override.
func (s PublicLimits) EffectiveSize() int {
	if s.DefaultContextLength > 0 {
		return s.DefaultContextLength
	}
	largest := 0
	for _, limit := range s.ModelContextLengths {
		if limit > largest {
			largest = limit
		}
	}
	return largest
}

// SortedModels lists configured per-model limits in name order.
func (s PublicLimits) SortedModels() []string {
	names := make([]string, 0, len(s.ModelContextLengths))
	for name := range s.ModelContextLengths {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// IsOption reports whether key belongs to this configuration.
func IsOption(key string) bool {
	switch key {
	case EnabledOption, DefaultLengthOption, ModelLengthsOption:
		return true
	default:
		return false
	}
}

// ValidateOption validates one stored option value.
func ValidateOption(key, value string) error {
	switch key {
	case EnabledOption:
		if value != "true" && value != "false" {
			return fmt.Errorf("%s must be a boolean", key)
		}
	case DefaultLengthOption:
		length, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || length < 0 || length > maxContextLength {
			return fmt.Errorf("%s must be an integer between 0 and %d", key, maxContextLength)
		}
	case ModelLengthsOption:
		if err := validateModelLengths(value); err != nil {
			return err
		}
	}
	return nil
}

func validateModelLengths(value string) error {
	var lengths map[string]int
	if err := common.UnmarshalJsonStr(value, &lengths); err != nil {
		return fmt.Errorf("%s must be a JSON object of model name to token count", ModelLengthsOption)
	}
	if len(lengths) > maxModelContextLengths {
		return fmt.Errorf("%s must not exceed %d models", ModelLengthsOption, maxModelContextLengths)
	}
	for name, length := range lengths {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("%s contains an empty model name", ModelLengthsOption)
		}
		if length < 0 || length > maxContextLength {
			return fmt.Errorf("%s: model %s limit must be between 1 and %d", ModelLengthsOption, name, maxContextLength)
		}
	}
	return nil
}
