package model

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/channel_model_setting"
)

// maxChannelModelOptionPageSize bounds one page of channel-model overrides.
const maxChannelModelOptionPageSize = 100

// ErrChannelModelOptionConflict reports an override write based on a set that
// another edit has already replaced.
var ErrChannelModelOptionConflict = errors.New("channel model settings changed; reload before saving")

// ChannelModelOption is one stored per-channel-model override as the pricing
// editor lists it. Only the configured fields are set; the rest inherit the
// global model configuration.
type ChannelModelOption struct {
	ChannelID   int                               `json:"channel_id"`
	ChannelName string                            `json:"channel_name,omitempty"`
	Model       string                            `json:"model"`
	Config      channel_model_setting.ModelConfig `json:"config"`
	// Version identifies the stored override set the entry was read from.
	Version string `json:"version"`
}

// ChannelModelOptionPage lists the overrides of one model. The pricing editor
// loads it and writes the edited entries back.
type ChannelModelOptionPage struct {
	Model   string               `json:"model"`
	Entries []ChannelModelOption `json:"entries"`
	// Page and PageSize report where this page sits in channel id order.
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
	// Total counts the channels that serve the model.
	Total int `json:"total"`
	// Available says whether any non-deleted channel serves the model.
	Available bool `json:"available"`
}

// ChannelModelOptionChange replaces the overrides of one model on one channel.
// An empty Config removes the override and restores the global configuration.
type ChannelModelOptionChange struct {
	ChannelID int                               `json:"channel_id"`
	Config    channel_model_setting.ModelConfig `json:"config"`
}

// isZeroChannelModelConfig reports an override that sets nothing, which means
// "inherit the global configuration".
func isZeroChannelModelConfig(override channel_model_setting.ModelConfig) bool {
	encoded, err := common.Marshal(override)
	return err == nil && (string(encoded) == "{}" || string(encoded) == "null")
}

// ChannelModelConfigsVersion identifies one stored override set, so an edit
// written against an older set is rejected instead of silently overwriting it.
func ChannelModelConfigsVersion(configs map[string]channel_model_setting.ModelConfig) string {
	encoded, _ := common.Marshal(configs)
	return fmt.Sprintf("%x", sha256.Sum256(encoded))
}

func parseChannelModelConfigs(value string) (map[string]channel_model_setting.ModelConfig, error) {
	configs := map[string]channel_model_setting.ModelConfig{}
	if strings.TrimSpace(value) == "" {
		return configs, nil
	}
	if err := common.UnmarshalJsonStr(value, &configs); err != nil {
		return nil, fmt.Errorf("channel model settings: %w", err)
	}
	if configs == nil {
		configs = map[string]channel_model_setting.ModelConfig{}
	}
	return configs, nil
}

func currentChannelModelConfigs() (map[string]channel_model_setting.ModelConfig, error) {
	common.OptionMapRWMutex.RLock()
	value := common.OptionMap[channel_model_setting.ConfigsOption]
	common.OptionMapRWMutex.RUnlock()
	return parseChannelModelConfigs(value)
}

// ChannelServersOfModel returns the non-deleted channels that serve modelName,
// directly or through a model mapping key, in channel id order.
func ChannelServersOfModel(modelName string) ([]*Channel, error) {
	channels := make([]*Channel, 0)
	if err := DB.Select("id, name, models, model_mapping").Omit("key").Order("id").Find(&channels).Error; err != nil {
		return nil, err
	}
	serving := make([]*Channel, 0, len(channels))
	for _, channel := range channels {
		if ChannelServesModel(channel, modelName) || channelMappingTargets(channel, modelName) {
			serving = append(serving, channel)
		}
	}
	return serving, nil
}

func channelMappingTargets(channel *Channel, modelName string) bool {
	if channel.ModelMapping == nil || strings.TrimSpace(*channel.ModelMapping) == "" {
		return false
	}
	mapping := map[string]string{}
	if err := common.UnmarshalJsonStr(*channel.ModelMapping, &mapping); err != nil {
		return false
	}
	// The client-side name in the mapping selects the upstream model it maps to.
	_, ok := mapping[modelName]
	return ok
}

// ChannelModelOptionEntries lists which channels serve modelName and the
// override each one carries, one page of channel ids at a time.
func ChannelModelOptionEntries(modelName string, page, pageSize int) (ChannelModelOptionPage, error) {
	modelName = strings.TrimSpace(modelName)
	result := ChannelModelOptionPage{Model: modelName, Entries: []ChannelModelOption{}}
	if modelName == "" {
		return result, errors.New("model name is required")
	}
	serving, err := ChannelServersOfModel(modelName)
	if err != nil {
		return result, err
	}
	stored, err := currentChannelModelConfigs()
	if err != nil {
		return result, err
	}
	version := ChannelModelConfigsVersion(stored)
	result.Total = len(serving)
	result.Available = len(serving) > 0
	result.Page = max(page, 1)
	result.PageSize = min(max(pageSize, 1), maxChannelModelOptionPageSize)
	start := min((result.Page-1)*result.PageSize, len(serving))
	for _, channel := range serving[start:min(start+result.PageSize, len(serving))] {
		result.Entries = append(result.Entries, ChannelModelOption{
			ChannelID:   channel.Id,
			ChannelName: channel.Name,
			Model:       modelName,
			Config:      stored[channel_model_setting.Key(channel.Id, modelName)],
			Version:     version,
		})
	}
	return result, nil
}

// UpdateChannelModelOptions applies the changed entries of one model page.
// expectedVersion is the override-set version the editor read; when it no
// longer matches, another edit replaced the set and the caller must reload.
// Channels that do not serve the model are rejected, and an empty Config
// removes the override so the channel inherits the global configuration.
func UpdateChannelModelOptions(modelName, expectedVersion string, changes []ChannelModelOptionChange) error {
	modelName = strings.TrimSpace(modelName)
	if modelName == "" {
		return errors.New("model name is required")
	}
	if len(changes) == 0 {
		return nil
	}
	if expectedVersion == "" {
		return ErrChannelModelOptionConflict
	}
	seen := make(map[int]struct{}, len(changes))
	for _, change := range changes {
		if change.ChannelID <= 0 {
			return errors.New("channel id must be positive")
		}
		if _, duplicate := seen[change.ChannelID]; duplicate {
			return errors.New("each channel can only appear once")
		}
		seen[change.ChannelID] = struct{}{}
	}
	serving, err := ChannelServersOfModel(modelName)
	if err != nil {
		return err
	}
	served := make(map[int]struct{}, len(serving))
	for _, channel := range serving {
		served[channel.Id] = struct{}{}
	}
	for _, change := range changes {
		if _, ok := served[change.ChannelID]; !ok {
			return errors.New("channel does not serve this model")
		}
	}

	conflict := false
	next, err := channel_model_setting.UpdateOptions(func(configs map[string]channel_model_setting.ModelConfig) bool {
		if ChannelModelConfigsVersion(configs) != expectedVersion {
			conflict = true
			return false
		}
		for _, change := range changes {
			key := channel_model_setting.Key(change.ChannelID, modelName)
			if isZeroChannelModelConfig(change.Config) {
				delete(configs, key)
				continue
			}
			configs[key] = change.Config
		}
		return true
	})
	if err != nil {
		return err
	}
	if conflict {
		return ErrChannelModelOptionConflict
	}
	return UpdateOption(channel_model_setting.ConfigsOption, next)
}
