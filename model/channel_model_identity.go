package model

import (
	"sort"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/channel_model_setting"
)

// ChannelModelAliasSeparator separates a base model name from the channel id
// in a public channel-model alias, e.g. "gpt-4o@#12".
const ChannelModelAliasSeparator = "@#"

// ParseChannelModelAlias splits a model name that explicitly selects one
// channel. ok is false when the name carries no alias suffix.
func ParseChannelModelAlias(name string) (base string, channelID int, ok bool) {
	index := strings.LastIndex(name, ChannelModelAliasSeparator)
	if index <= 0 {
		return name, 0, false
	}
	id, err := strconv.Atoi(name[index+len(ChannelModelAliasSeparator):])
	if err != nil || id <= 0 {
		return name, 0, false
	}
	base = strings.TrimSpace(name[:index])
	if base == "" {
		return name, 0, false
	}
	return base, id, true
}

// ChannelModelAlias formats the public name of one channel's model.
func ChannelModelAlias(base string, channelID int) string {
	return base + ChannelModelAliasSeparator + strconv.Itoa(channelID)
}

// ChannelModelIdentity is the public identity of one base model: the channels
// whose effective configuration is identical merge under Name; every other
// channel is published as its own alias.
type ChannelModelIdentity struct {
	// Name is the public name shared by the merged channels. It is the plain
	// model name unless every channel serves a different configuration.
	Name string
	// ChannelIDs are the channels that share Name.
	ChannelIDs []int
	// Aliases maps an alias name to the single channel it selects.
	Aliases map[string]int
	// Fingerprint identifies the effective configuration of Name.
	Fingerprint string
}

// ResolveChannelModelIdentity groups the enabled channels of one base model by
// their effective configuration. With a single group the model keeps its plain
// name and no aliases exist. With several groups, the group matching the
// global configuration (or else the group of the lowest channel id) keeps the
// plain name so ordinary requests keep working; every other channel is
// published under an alias.
func ResolveChannelModelIdentity(base string, channels []int) ChannelModelIdentity {
	identity := ChannelModelIdentity{Name: base, Aliases: map[string]int{}}
	if len(channels) == 0 {
		return identity
	}
	ids := append([]int(nil), channels...)
	sort.Ints(ids)

	type group struct {
		fingerprint string
		channels    []int
		global      bool
	}
	groups := make([]*group, 0, len(ids))
	byFingerprint := make(map[string]*group, len(ids))
	globalFingerprint := channel_model_setting.Resolve(0, base).Fingerprint()
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		effective := channel_model_setting.Resolve(id, base)
		fingerprint := effective.Fingerprint()
		existing, ok := byFingerprint[fingerprint]
		if !ok {
			existing = &group{fingerprint: fingerprint, global: fingerprint == globalFingerprint}
			byFingerprint[fingerprint] = existing
			groups = append(groups, existing)
		}
		existing.channels = append(existing.channels, id)
	}
	if len(groups) == 0 {
		return identity
	}
	if len(groups) == 1 {
		identity.ChannelIDs = groups[0].channels
		identity.Fingerprint = groups[0].fingerprint
		return identity
	}
	primary := groups[0]
	for _, candidate := range groups {
		if candidate.global {
			primary = candidate
			break
		}
	}
	identity.ChannelIDs = primary.channels
	identity.Fingerprint = primary.fingerprint
	for _, candidate := range groups {
		if candidate == primary {
			continue
		}
		for _, channelID := range candidate.channels {
			identity.Aliases[ChannelModelAlias(base, channelID)] = channelID
		}
	}
	return identity
}

// ResolveChannelModelIdentities resolves every base model served by the given
// channel ids: model name to the enabled channels serving it.
func ResolveChannelModelIdentities(modelChannels map[string][]int) map[string]ChannelModelIdentity {
	identities := make(map[string]ChannelModelIdentity, len(modelChannels))
	for name, channels := range modelChannels {
		identities[name] = ResolveChannelModelIdentity(name, channels)
	}
	return identities
}

// ChannelServesModelIdentity reports whether channelID belongs to the public
// identity selected by name. A plain name accepts every channel of its merged
// group; an alias accepts only the channel it names.
func ChannelServesModelIdentity(identities map[string]ChannelModelIdentity, name string, channelID int) bool {
	if base, aliasChannelID, isAlias := ParseChannelModelAlias(name); isAlias {
		identity, ok := identities[base]
		if !ok {
			return true
		}
		if published, exists := identity.Aliases[name]; exists {
			return published == channelID
		}
		return aliasChannelID == channelID
	}
	identity, ok := identities[name]
	if !ok {
		return true
	}
	return containsInt(identity.ChannelIDs, channelID)
}

func containsInt(values []int, target int) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// ChannelModelAliasJSON is the catalogue entry of an alias.
type ChannelModelAliasJSON struct {
	Name        string `json:"name"`
	BaseModel   string `json:"base_model"`
	ChannelID   int    `json:"channel_id"`
	Description string `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"`
	Tags        string `json:"tags,omitempty"`
}

// DescribeAlias resolves the metadata override published for an alias.
func DescribeAlias(name string) (ChannelModelAliasJSON, bool) {
	base, channelID, ok := ParseChannelModelAlias(name)
	if !ok {
		return ChannelModelAliasJSON{}, false
	}
	effective := channel_model_setting.Resolve(channelID, base)
	return ChannelModelAliasJSON{
		Name: name, BaseModel: base, ChannelID: channelID,
		Description: effective.Description, Icon: effective.Icon, Tags: effective.Tags,
	}, true
}

// ChannelModelIdentitiesFromCache reads the enabled channel abilities and
// resolves public identities for every model.
func ChannelModelIdentitiesFromCache() map[string]ChannelModelIdentity {
	abilities := GetAllEnableAbilities()
	modelChannels := make(map[string][]int, len(abilities))
	for _, ability := range abilities {
		modelChannels[ability.Model] = append(modelChannels[ability.Model], ability.ChannelId)
	}
	return ResolveChannelModelIdentities(modelChannels)
}

// LogChannelModel is one row of the channel-model usage statistics.
type LogChannelModel struct {
	ChannelID   int    `json:"channel_id"`
	ChannelName string `json:"channel_name,omitempty"`
	ModelName   string `json:"model_name"`
	Requests    int64  `json:"requests"`
	Tokens      int64  `json:"tokens"`
	Quota       int64  `json:"quota"`
}

// GetChannelModelUsageTotals sums requests, tokens and quota per channel and
// model from the exported quota data.
func GetChannelModelUsageTotals(startTime int64, endTime int64) ([]LogChannelModel, error) {
	return GetChannelModelUsageTotalsByModel("", startTime, endTime)
}

// GetChannelModelUsageTotalsByModel is GetChannelModelUsageTotals limited to
// one model, or to every model when modelName is empty.
func GetChannelModelUsageTotalsByModel(modelName string, startTime int64, endTime int64) ([]LogChannelModel, error) {
	var rows []LogChannelModel
	query := DB.Table("quota_data").
		Select("channel_id, model_name, sum(count) as requests, sum(token_used) as tokens, sum(quota) as quota").
		Where("model_name <> ''")
	if modelName != "" {
		query = query.Where("model_name = ?", modelName)
	}
	query = query.Group("channel_id, model_name")
	if startTime > 0 {
		query = query.Where("created_at >= ?", startTime)
	}
	if endTime > 0 {
		query = query.Where("created_at <= ?", endTime)
	}
	if err := query.Order("channel_id, model_name").Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return rows, nil
	}
	channelIDs := make([]int, 0, len(rows))
	for _, row := range rows {
		channelIDs = append(channelIDs, row.ChannelID)
	}
	var channels []struct {
		Id   int
		Name string
	}
	if err := DB.Table("channels").Select("id, name").Where("id IN ?", channelIDs).Find(&channels).Error; err != nil {
		common.SysLog(common.LogText("load channel names for channel-model statistics failed: %s", err.Error()))
		return rows, nil
	}
	names := make(map[int]string, len(channels))
	for _, channel := range channels {
		names[channel.Id] = channel.Name
	}
	for i := range rows {
		rows[i].ChannelName = names[rows[i].ChannelID]
	}
	return rows, nil
}
