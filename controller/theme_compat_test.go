package controller

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUpdateOptionRejectsRetiredFrontendTheme(t *testing.T) {
	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	context.Request = httptest.NewRequest(
		http.MethodPut,
		"/api/option/",
		strings.NewReader(`{"key":"theme.frontend","value":"classic"}`),
	)

	UpdateOption(context)

	assert.Equal(t, http.StatusOK, response.Code)
	assert.JSONEq(t, `{"success":false,"message":"The Classic frontend has been removed. The theme can only be set to default","message_key":"The Classic frontend has been removed. The theme can only be set to default"}`, response.Body.String())
}

func TestGetPublicUsageTrendAppliesHistoricalTokenCorrection(t *testing.T) {
	previousSettings := setting.GetPublicHomeSettings()
	require.NoError(t, setting.UpdatePublicHomeOption(setting.PublicUsageOverviewEnabledOption, "true"))
	require.NoError(t, setting.UpdatePublicHomeOption(setting.PublicStatsTokenAdjustmentOption, "250"))
	t.Cleanup(func() {
		require.NoError(t, setting.UpdatePublicHomeOption(setting.PublicUsageOverviewEnabledOption, strconv.FormatBool(previousSettings.UsageOverviewEnabled)))
		require.NoError(t, setting.UpdatePublicHomeOption(setting.PublicStatsTokenAdjustmentOption, strconv.FormatInt(previousSettings.TokenAdjustment, 10)))
	})

	publicUsageTrendCache.Lock()
	previousExpiresAt := publicUsageTrendCache.expiresAt
	previousPoints := publicUsageTrendCache.points
	previousErr := publicUsageTrendCache.err
	publicUsageTrendCache.expiresAt = time.Now().Add(time.Hour)
	publicUsageTrendCache.points = []model.PublicUsageTrendPoint{{Date: "2026-12-05", CumulativeTokens: 1_000}}
	publicUsageTrendCache.err = nil
	publicUsageTrendCache.Unlock()
	t.Cleanup(func() {
		publicUsageTrendCache.Lock()
		publicUsageTrendCache.expiresAt = previousExpiresAt
		publicUsageTrendCache.points = previousPoints
		publicUsageTrendCache.err = previousErr
		publicUsageTrendCache.Unlock()
	})

	for range 2 {
		response := httptest.NewRecorder()
		context, _ := gin.CreateTestContext(response)
		context.Request = httptest.NewRequest(http.MethodGet, "/api/public/usage-trend", nil)
		GetPublicUsageTrend(context)

		var payload struct {
			Data struct {
				Points []model.PublicUsageTrendPoint `json:"points"`
			} `json:"data"`
		}
		require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
		require.Len(t, payload.Data.Points, 1)
		assert.EqualValues(t, 1_250, payload.Data.Points[0].CumulativeTokens)
		publicUsageTrendCache.Lock()
		cachedTokens := publicUsageTrendCache.points[0].CumulativeTokens
		publicUsageTrendCache.Unlock()
		assert.EqualValues(t, 1_000, cachedTokens)
	}
}

func TestGetStatusAdvertisesDefaultDashboard(t *testing.T) {
	previousMap := common.OptionMap
	common.OptionMap = map[string]string{}
	t.Cleanup(func() { common.OptionMap = previousMap })
	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	context.Request = httptest.NewRequest(http.MethodGet, "/api/status", nil)

	GetStatus(context)

	var payload struct {
		Success bool           `json:"success"`
		Data    map[string]any `json:"data"`
	}
	require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
	assert.True(t, payload.Success)
	assert.Equal(t, "default", payload.Data["theme"])
}
