package service

import (
	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

// ReserveChannelModelPricing tops up the reservation after a per-channel model
// price replaced the global estimate before an attempt. The tiered snapshot it
// must not duplicate is reserved by PrepareTieredBillingForSelectedGroup.
func ReserveChannelModelPricing(c *gin.Context, relayInfo *relaycommon.RelayInfo) *types.NewAPIError {
	if relayInfo == nil || relayInfo.ChannelModelPricing <= 0 {
		return nil
	}
	if _, image := relayInfo.Request.(*dto.ImageRequest); image {
		// Image requests reserve through their own quantity path; the repriced
		// QuotaToPreConsume is applied there.
		return nil
	}
	if relayInfo.TieredBillingSnapshot != nil {
		// The tiered snapshot owns the reservation for this attempt.
		return nil
	}
	target := relayInfo.PriceData.QuotaToPreConsume
	if target <= 0 {
		return nil
	}
	// A free result after repricing cannot happen through the override path
	// (the override only prices), but keep the flag consistent if it does.
	relayInfo.PriceData.FreeModel = false
	if relayInfo.Billing == nil {
		return PreConsumeBilling(c, target, relayInfo)
	}
	if err := relayInfo.Billing.Reserve(target); err != nil {
		if common.DebugEnabled {
			common.SysLog(common.LogText("channel model pricing reserve failed: %s", err.Error()))
		}
		return types.NewError(err, types.ErrorCodeUpdateDataError, types.ErrOptionWithSkipRetry())
	}
	relayInfo.FinalPreConsumedQuota = relayInfo.Billing.GetPreConsumedQuota()
	return nil
}
