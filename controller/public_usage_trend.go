package controller

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
)

var publicUsageTrendCache = struct {
	sync.Mutex
	expiresAt time.Time
	points    []model.PublicUsageTrendPoint
	err       error
}{}

func GetPublicUsageTrend(c *gin.Context) {
	settings := setting.GetPublicHomeSettings()
	if !settings.UsageOverviewEnabled {
		common.ApiSuccess(c, gin.H{"enabled": false})
		return
	}

	points, err := getCachedPublicUsageTrend(c.Request.Context())
	// The operator may have disabled publication or changed the correction while
	// the retained logs were being aggregated.
	settings = setting.GetPublicHomeSettings()
	if !settings.UsageOverviewEnabled {
		common.ApiSuccess(c, gin.H{"enabled": false})
		return
	}
	if err != nil {
		common.ApiErrorT(c, "An unexpected error occurred")
		return
	}

	// Historical corrections are a lifetime total, so they shift every
	// cumulative checkpoint equally. Work on a copy: cached log aggregates must
	// not accumulate the correction again on later requests.
	if settings.TokenAdjustment != 0 {
		correctedPoints := slices.Clone(points)
		for i := range correctedPoints {
			correctedPoints[i].CumulativeTokens = max(
				int64(0), correctedPoints[i].CumulativeTokens+settings.TokenAdjustment,
			)
		}
		points = correctedPoints
	}
	common.ApiSuccess(c, gin.H{"enabled": true, "points": points})
}

func getCachedPublicUsageTrend(ctx context.Context) ([]model.PublicUsageTrendPoint, error) {
	// Hold the lock through refresh so concurrent visits share one log scan.
	publicUsageTrendCache.Lock()
	defer publicUsageTrendCache.Unlock()

	now := time.Now()
	if now.Before(publicUsageTrendCache.expiresAt) {
		return publicUsageTrendCache.points, publicUsageTrendCache.err
	}

	// A disconnected visitor must not cancel the refresh for everyone else.
	refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	points, err := model.GetPublicUsageTrend(refreshCtx, now)
	ttl := time.Minute
	if err != nil {
		logger.LogError(ctx, common.LogText("failed to query public usage trend: %s", err.Error()))
		// Also coalesce retries while the log database is unavailable.
		ttl = 5 * time.Second
	}
	publicUsageTrendCache.points = points
	publicUsageTrendCache.err = err
	publicUsageTrendCache.expiresAt = time.Now().Add(ttl)
	// Do not reuse the previous window when another UTC day has completed.
	nextDay := now.UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
	if nextDay.Before(publicUsageTrendCache.expiresAt) {
		publicUsageTrendCache.expiresAt = nextDay
	}
	return points, err
}
