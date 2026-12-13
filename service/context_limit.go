package service

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/context_limit_setting"
	"github.com/gin-gonic/gin"
)

// CheckContextLimit rejects a request whose estimated input plus declared
// maximum output exceeds the context limit of the model. The channel's
// override wins over the model override, which wins over the global default.
// Callers run it after the token estimate is available; running it again after
// channel selection applies a per-channel limit.
func CheckContextLimit(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	if info == nil {
		return nil
	}
	modelName := info.GetBillingModelName()
	if modelName == "" {
		modelName = info.GetOriginModelName()
	}
	channelID := info.GetChannelID()
	if channelID <= 0 && c != nil {
		// Before the transport initializes channel metadata, the distributor's
		// selected channel is on the request context.
		channelID = common.GetContextKeyInt(c, constant.ContextKeyChannelId)
	}
	limit := context_limit_setting.LimitFor(channelID, modelName)
	if limit <= 0 {
		return nil
	}

	inputTokens := info.GetEstimatePromptTokens()
	if inputTokens == 0 && info.PreConsumeTokenMeta != nil {
		// The limit must hold even when request-token estimation is switched
		// off for billing; count for this check alone.
		counted, err := CountRequestToken(c, info.PreConsumeTokenMeta, info)
		if err != nil {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeCountTokenFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
		inputTokens = counted
	}
	outputTokens := 0
	if info.PreConsumeTokenMeta != nil {
		outputTokens = info.PreConsumeTokenMeta.MaxTokens
	}
	if inputTokens+outputTokens <= limit {
		return nil
	}
	message := i18n.T(c, i18n.MsgContextLengthExceeded, map[string]any{
		"Model":  modelName,
		"Limit":  limit,
		"Input":  inputTokens,
		"Output": outputTokens,
	})
	return types.WithOpenAIError(types.OpenAIError{
		Message: message,
		Type:    "invalid_request_error",
		Code:    "context_length_exceeded",
	}, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
}
