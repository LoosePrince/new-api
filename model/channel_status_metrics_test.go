package model

import (
	"os"
	"slices"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// openChannelStatusLogDB opens a log database for aggregation tests. MySQL and
// PostgreSQL DSNs must point to disposable databases: the fixture drops logs.
func openChannelStatusLogDB(t *testing.T, dialect string) *gorm.DB {
	t.Helper()
	var driver gorm.Dialector
	switch dialect {
	case "sqlite":
		driver = sqlite.Open(":memory:")
	case "mysql":
		dsn := os.Getenv("TEST_MYSQL_DSN")
		if dsn == "" {
			t.Skip("TEST_MYSQL_DSN is not configured")
		}
		driver = mysql.Open(dsn)
	case "postgres":
		dsn := os.Getenv("TEST_POSTGRES_DSN")
		if dsn == "" {
			t.Skip("TEST_POSTGRES_DSN is not configured")
		}
		driver = postgres.Open(dsn)
	case "clickhouse":
		driver = isolatedClickHouseTestDriver(t)
	default:
		t.Fatalf("unknown dialect %q", dialect)
	}
	db, err := gorm.Open(driver, &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, sqlDB.Close()) })
	if dialect == "clickhouse" {
		require.NoError(t, db.Exec(clickHouseLogCreateTableSQL(0)).Error)
		return db
	}
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.Migrator().DropTable(&Log{}))
	t.Cleanup(func() { assert.NoError(t, db.Migrator().DropTable(&Log{})) })
	require.NoError(t, db.AutoMigrate(&Log{}))
	return db
}

func TestRequestHistoryLogCleanupKeepsRecentAndUnrelatedLogs(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres", "clickhouse"} {
		t.Run(dialect, func(t *testing.T) {
			db := openChannelStatusLogDB(t, dialect)
			previousDB, previousType := LOG_DB, common.LogDatabaseType()
			LOG_DB = db
			common.SetLogDatabaseType(common.DatabaseType(dialect))
			t.Cleanup(func() {
				LOG_DB = previousDB
				common.SetLogDatabaseType(previousType)
			})
			logs := []Log{
				{Id: 1, RequestId: "old-consume", Type: LogTypeConsume, CreatedAt: 10},
				{Id: 2, RequestId: "old-error", Type: LogTypeError, CreatedAt: 11},
				{Id: 3, RequestId: "recent-consume", Type: LogTypeConsume, CreatedAt: 20},
				{Id: 4, RequestId: "old-management", Type: LogTypeManage, CreatedAt: 10},
			}
			require.NoError(t, db.Create(&logs).Error)

			ctx := t.Context()
			remaining, err := CountOldRequestHistoryLogs(ctx, 20)
			require.NoError(t, err)
			require.EqualValues(t, 2, remaining)
			expectedDeletedPerBatch := []int64{1, 1}
			if dialect == "clickhouse" {
				expectedDeletedPerBatch = []int64{2}
			}
			for _, expectedDeleted := range expectedDeletedPerBatch {
				deleted, err := DeleteOldRequestHistoryLogBatch(ctx, 20, 1)
				require.NoError(t, err)
				assert.Equal(t, expectedDeleted, deleted)
			}
			remaining, err = CountOldRequestHistoryLogs(ctx, 20)
			require.NoError(t, err)
			assert.Zero(t, remaining)
			var requestIDs []string
			require.NoError(t, db.Model(&Log{}).Pluck("request_id", &requestIDs).Error)
			assert.ElementsMatch(t, []string{"recent-consume", "old-management"}, requestIDs)
		})
	}
}

func TestGetPublicUsageTrendCumulativeTotalsAndFallbackRates(t *testing.T) {
	const day = int64(24 * time.Hour / time.Second)
	now := time.Date(2024, time.March, 15, 12, 0, 0, 0, time.UTC)
	start := now.UTC().Truncate(24 * time.Hour).Add(-13 * 24 * time.Hour).Unix()
	today := start + 13*day

	logs := []Log{
		// The cumulative baseline includes retained usage before the chart window.
		{Type: LogTypeConsume, CreatedAt: start - 60*day, PromptTokens: 975_000},
		{Type: LogTypeError, CreatedAt: start - 1, PromptTokens: 99},
		// Repeated consume rows contribute all tokens, but the fallback is one request.
		{RequestId: "fallback", Type: LogTypeError, CreatedAt: start + day - 1},
		{RequestId: "fallback", Type: LogTypeConsume, CreatedAt: start + day, PromptTokens: 5_000, CompletionTokens: 5_000},
		{RequestId: "fallback", Type: LogTypeConsume, CreatedAt: start + day + 1, PromptTokens: 5_000},
		{Type: LogTypeError, CreatedAt: start + day + 2},
		// A single request still contributes to both the total and the success rate.
		{Type: LogTypeConsume, CreatedAt: start + 5*day, PromptTokens: 5_000},
		{Type: LogTypeConsume, CreatedAt: today - day, CompletionTokens: 5_000},
		// Cross-midnight outcomes belong to today, and today's usage is included up to now.
		{RequestId: "today-success", Type: LogTypeError, CreatedAt: today - 60},
		{RequestId: "today-success", Type: LogTypeConsume, CreatedAt: today, PromptTokens: 10_000},
		{Type: LogTypeError, CreatedAt: now.Unix()},
		{Type: LogTypeConsume, CreatedAt: now.Unix() + 1, PromptTokens: 100_000},
	}
	// ClickHouse does not generate log IDs in the database.
	for i := range logs {
		logs[i].Id = i + 1
	}

	for _, dialect := range []string{"sqlite", "mysql", "postgres", "clickhouse"} {
		t.Run(dialect, func(t *testing.T) {
			db := openChannelStatusLogDB(t, dialect)
			previousDB, previousType := LOG_DB, common.LogDatabaseType()
			LOG_DB = db
			common.SetLogDatabaseType(common.DatabaseType(dialect))
			t.Cleanup(func() {
				LOG_DB = previousDB
				common.SetLogDatabaseType(previousType)
			})

			query := "SELECT version()"
			if dialect == "sqlite" {
				query = "SELECT sqlite_version()"
			}
			var version string
			require.NoError(t, db.Raw(query).Scan(&version).Error)
			t.Logf("database version: %s", version)
			logs := slices.Clone(logs)
			require.NoError(t, db.Create(&logs).Error)

			points, err := GetPublicUsageTrend(t.Context(), now)
			require.NoError(t, err)
			require.Len(t, points, 14)
			assert.Equal(t, PublicUsageTrendPoint{Date: "2024-03-02", CumulativeTokens: 975_000}, points[0])
			assert.Equal(t, PublicUsageTrendPoint{Date: "2024-03-03", CumulativeTokens: 990_000, SuccessRate: new(50.0)}, points[1])
			assert.Equal(t, PublicUsageTrendPoint{Date: "2024-03-04", CumulativeTokens: 990_000}, points[2])
			assert.Equal(t, PublicUsageTrendPoint{Date: "2024-03-07", CumulativeTokens: 995_000, SuccessRate: new(100.0)}, points[5])
			assert.Equal(t, PublicUsageTrendPoint{Date: "2024-03-14", CumulativeTokens: 1_000_000, SuccessRate: new(100.0)}, points[12])
			assert.Equal(t, PublicUsageTrendPoint{Date: "2024-03-15", CumulativeTokens: 1_010_000, SuccessRate: new(50.0)}, points[13])
		})
	}
}

func TestGetRequestStatusMetricsCountsFinalLoggedOutcomes(t *testing.T) {
	const day = int64(86400)
	const today = 24000 * day
	const retry = `{"admin_info":{"request_policy":[{"decision":{"action":"failure"}},{"decision":{"action":"retry"}}]}}`
	const stop = `{"admin_info":{"request_policy":[{"decision":{"action":"failure"}},{"decision":{"action":"stop"}}]}}`

	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			db := openChannelStatusLogDB(t, dialect)
			previousLogDB := LOG_DB
			LOG_DB = db
			t.Cleanup(func() { LOG_DB = previousLogDB })

			logs := []Log{
				// Fallback crosses midnight; only its success belongs in the results.
				{RequestId: "fallback", ChannelId: 1, Type: LogTypeError, CreatedAt: today - 1, Other: retry},
				{RequestId: "fallback", ChannelId: 2, Type: LogTypeConsume, CreatedAt: today + 1},
				// A terminal failure supersedes an earlier retry and consume in the same second.
				{RequestId: "failed", ChannelId: 1, Type: LogTypeError, CreatedAt: today + 2, Other: retry},
				{RequestId: "failed", ChannelId: 2, Type: LogTypeConsume, CreatedAt: today + 3},
				{RequestId: "failed", ChannelId: 2, Type: LogTypeError, CreatedAt: today + 3, Other: stop},
				// Billing can still produce a consume row after a stream sends a failure.
				{RequestId: "stream", ChannelId: 2, Type: LogTypeConsume, CreatedAt: today + 4, Other: `{"stream_status":{"status":"ok","response_status":"failed"}}`},
				{RequestId: "timeout", ChannelId: 2, Type: LogTypeConsume, CreatedAt: today + 5, Other: `{"stream_status":{"status":"error","end_reason":"timeout"}}`},
				// A retry missing a final log must not masquerade as a terminal failure.
				{RequestId: "unobserved", ChannelId: 1, Type: LogTypeError, CreatedAt: today + 6, Other: retry},
				// Legacy rows without IDs count individually. A plain consume row is still a success.
				{ChannelId: 1, Type: LogTypeError, CreatedAt: today + 7},
				{ChannelId: 1, Type: LogTypeConsume, CreatedAt: today + 8},
				{ChannelId: 1, Type: LogTypeConsume, CreatedAt: today + 9},
				{ChannelId: 2, Type: LogTypeError, CreatedAt: today + 60},
			}
			for i := range logs {
				require.NoError(t, db.Create(&logs[i]).Error)
			}

			metrics, err := GetRequestStatusMetrics(today-day, today+30, day)
			require.NoError(t, err)
			assert.ElementsMatch(t, []ChannelStatusMetric{
				{ChannelID: 1, Day: today, Type: LogTypeError, Count: 1, LastActivity: today + 7},
				{ChannelID: 1, Day: today, Type: LogTypeConsume, Count: 2, LastActivity: today + 9},
				{ChannelID: 2, Day: today, Type: LogTypeConsume, Count: 1, LastActivity: today + 1},
				{ChannelID: 2, Day: today, Type: LogTypeError, Count: 3, LastActivity: today + 5},
			}, metrics)
		})
	}
}

func TestGetChannelStatusMetricsGroupsPerDayAndType(t *testing.T) {
	const day = int64(86400)
	dayStart := int64(20000 * day)
	previousDay := dayStart - day

	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			db := openChannelStatusLogDB(t, dialect)
			previousLogDB := LOG_DB
			LOG_DB = db
			t.Cleanup(func() { LOG_DB = previousLogDB })

			logs := []Log{
				{ChannelId: 7, ModelName: "gpt-4o", Type: LogTypeConsume, CreatedAt: dayStart + 10, UseTime: 2},
				{ChannelId: 7, ModelName: "gpt-4o", Type: LogTypeConsume, CreatedAt: dayStart + 20, UseTime: 4},
				{ChannelId: 7, ModelName: "gpt-4o", Type: LogTypeError, CreatedAt: dayStart + 30, UseTime: 0},
				{ChannelId: 7, ModelName: "claude", Type: LogTypeConsume, CreatedAt: dayStart + 40, UseTime: 1},
				{ChannelId: 7, ModelName: "gpt-4o", Type: LogTypeConsume, CreatedAt: previousDay + 5, UseTime: 3},
				// Ignored: other log types and logs without a channel.
				{ChannelId: 7, ModelName: "gpt-4o", Type: LogTypeTopup, CreatedAt: dayStart + 50},
				{ChannelId: 0, ModelName: "gpt-4o", Type: LogTypeConsume, CreatedAt: dayStart + 60},
			}
			for i := range logs {
				require.NoError(t, db.Create(&logs[i]).Error)
			}

			metrics, err := GetChannelStatusMetrics(previousDay, dayStart+day-1)
			require.NoError(t, err)

			type key struct {
				day   int64
				model string
				typ   int
			}
			got := make(map[key]ChannelStatusMetric, len(metrics))
			for _, metric := range metrics {
				got[key{metric.Day, metric.ModelName, metric.Type}] = metric
			}

			require.Len(t, got, 4)
			today := got[key{dayStart, "gpt-4o", LogTypeConsume}]
			assert.EqualValues(t, 2, today.Count)
			assert.EqualValues(t, 6, today.UseTime)
			assert.EqualValues(t, dayStart+20, today.LastActivity)
			assert.EqualValues(t, 1, got[key{dayStart, "gpt-4o", LogTypeError}].Count)
			assert.EqualValues(t, 1, got[key{dayStart, "claude", LogTypeConsume}].Count)
			assert.EqualValues(t, 1, got[key{previousDay, "gpt-4o", LogTypeConsume}].Count)
		})
	}
}

// TestGetChannelStatusHourlyMetricsGroupsByHour covers the current-day buckets
// of the public status strip: requests within the same hour aggregate together,
// and the next hour stays a separate cell even though it is the same day.
func TestGetChannelStatusHourlyMetricsGroupsByHour(t *testing.T) {
	const hour = int64(3600)
	dayStart := int64(20000 * 86400)
	hourStart := dayStart + 5*hour

	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			db := openChannelStatusLogDB(t, dialect)
			previousLogDB := LOG_DB
			LOG_DB = db
			t.Cleanup(func() { LOG_DB = previousLogDB })

			logs := []Log{
				{ChannelId: 7, ModelName: "gpt-4o", Type: LogTypeConsume, CreatedAt: hourStart + 10, UseTime: 2},
				{ChannelId: 7, ModelName: "gpt-4o", Type: LogTypeError, CreatedAt: hourStart + 20, UseTime: 1},
				{ChannelId: 7, ModelName: "gpt-4o", Type: LogTypeConsume, CreatedAt: hourStart + hour + 30, UseTime: 4},
			}
			for i := range logs {
				require.NoError(t, db.Create(&logs[i]).Error)
			}

			metrics, err := GetChannelStatusHourlyMetrics(dayStart, dayStart+86399)
			require.NoError(t, err)

			type key struct {
				hour int64
				typ  int
			}
			got := make(map[key]ChannelStatusMetric, len(metrics))
			for _, metric := range metrics {
				got[key{metric.Day, metric.Type}] = metric
			}

			require.Len(t, got, 3)
			assert.EqualValues(t, 1, got[key{hourStart, LogTypeConsume}].Count)
			assert.EqualValues(t, 1, got[key{hourStart, LogTypeError}].Count)
			// The next hour is its own cell, with its own latency.
			nextHour := got[key{hourStart + hour, LogTypeConsume}]
			assert.EqualValues(t, 1, nextHour.Count)
			assert.EqualValues(t, 4, nextHour.UseTime)
		})
	}
}

// fallbackLogOther builds the `other` payload a log row carries for one request,
// holding the request policy events recorded so far.
func fallbackLogOther(t *testing.T, events ...map[string]any) string {
	t.Helper()
	payload := map[string]any{"admin_info": map[string]any{"request_policy": events}}
	encoded, err := common.Marshal(payload)
	require.NoError(t, err)
	return string(encoded)
}

func fallbackAttemptEvent(attempt int, channelID int, modelName string, elapsedMS int64) map[string]any {
	return map[string]any{
		"attempt":       attempt,
		"channel_id":    channelID,
		"attempt_model": modelName,
		"elapsed_ms":    elapsedMS,
		"decision":      map[string]any{"action": "attempt"},
	}
}

func fallbackOutcomeEvent(attempt int, channelID int, modelName string, action string, elapsedMS int64) map[string]any {
	decision := map[string]any{"action": action}
	if action == "failure" {
		decision["reason"] = "upstream_failure"
	}
	return map[string]any{
		"attempt":       attempt,
		"channel_id":    channelID,
		"attempt_model": modelName,
		"elapsed_ms":    elapsedMS,
		"decision":      decision,
	}
}

func fallbackRetryEvent(attempt int, channelID int, elapsedMS int64) map[string]any {
	return map[string]any{
		"attempt":    attempt,
		"channel_id": channelID,
		"elapsed_ms": elapsedMS,
		"decision":   map[string]any{"action": "retry", "reason": "retry_status_matched"},
	}
}

// TestGetChannelStatusMetricsUsesRoutedModelForSingleAttempts makes sure a
// billing model alias never gets assigned to the wrong channel's status metrics.
func TestGetChannelStatusMetricsUsesRoutedModelForSingleAttempts(t *testing.T) {
	const day = int64(86400)
	dayStart := int64(20500 * day)
	db := openChannelStatusLogDB(t, "sqlite")
	previousLogDB := LOG_DB
	LOG_DB = db
	t.Cleanup(func() { LOG_DB = previousLogDB })

	logs := []Log{
		{
			ChannelId: 31, ModelName: "billing-alias", Type: LogTypeConsume,
			CreatedAt: dayStart + 10, UseTime: 4, RequestId: "single-a",
			Other: fallbackLogOther(t,
				fallbackAttemptEvent(1, 31, "channel-a-model", 0),
				fallbackOutcomeEvent(1, 31, "channel-a-model", "success", 4_000),
			),
		},
		{
			ChannelId: 32, ModelName: "billing-alias", Type: LogTypeError,
			CreatedAt: dayStart + 20, UseTime: 3, RequestId: "single-b",
			Other: fallbackLogOther(t,
				fallbackAttemptEvent(1, 32, "channel-b-model", 0),
				fallbackOutcomeEvent(1, 32, "channel-b-model", "failure", 3_000),
			),
		},
	}
	for i := range logs {
		require.NoError(t, db.Create(&logs[i]).Error)
	}

	metrics, err := GetChannelStatusMetrics(dayStart, dayStart+day-1)
	require.NoError(t, err)
	require.Len(t, metrics, 2)
	got := make(map[string]ChannelStatusMetric, len(metrics))
	for _, metric := range metrics {
		got[metric.ModelName] = metric
	}
	assert.Equal(t, 31, got["channel-a-model"].ChannelID)
	assert.Equal(t, LogTypeConsume, got["channel-a-model"].Type)
	assert.EqualValues(t, 1, got["channel-a-model"].Count)
	assert.Equal(t, 32, got["channel-b-model"].ChannelID)
	assert.Equal(t, LogTypeError, got["channel-b-model"].Type)
	assert.EqualValues(t, 1, got["channel-b-model"].Count)
}

func TestGetChannelStatusMetricsCountsEveryFallbackAttempt(t *testing.T) {
	const day = int64(86400)
	dayStart := int64(21000 * day)

	// Attempt 1 failed after 60s, attempt 2 after 100s, attempt 3 after 90s, and
	// attempt 4 answered in 5s: 255s end to end.
	attempt1 := []map[string]any{
		fallbackAttemptEvent(1, 2, "gpt-4o", 0),
		fallbackOutcomeEvent(1, 2, "gpt-4o", "failure", 60_000),
		fallbackRetryEvent(1, 2, 60_000),
	}
	attempt2 := append(append([]map[string]any{}, attempt1...),
		fallbackAttemptEvent(2, 3, "claude-3-7-sonnet", 60_000),
		fallbackOutcomeEvent(2, 3, "claude-3-7-sonnet", "failure", 160_000),
		fallbackRetryEvent(2, 3, 160_000),
	)
	attempt3 := append(append([]map[string]any{}, attempt2...),
		fallbackAttemptEvent(3, 4, "gemini-2.5-pro", 160_000),
		fallbackOutcomeEvent(3, 4, "gemini-2.5-pro", "failure", 250_000),
		fallbackRetryEvent(3, 4, 250_000),
	)
	attempt4 := append(append([]map[string]any{}, attempt3...),
		fallbackAttemptEvent(4, 5, "o3", 250_000),
		fallbackOutcomeEvent(4, 5, "o3", "success", 255_000),
	)

	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			db := openChannelStatusLogDB(t, dialect)
			previousLogDB := LOG_DB
			LOG_DB = db
			t.Cleanup(func() { LOG_DB = previousLogDB })

			// One row per attempt: each row repeats the chain known at that time.
			logs := []Log{
				{ChannelId: 2, ModelName: "gpt-4o", Type: LogTypeError, CreatedAt: dayStart + 60, UseTime: 60, RequestId: "fallback-chain", Other: fallbackLogOther(t, attempt1...)},
				{ChannelId: 3, ModelName: "claude-3-7-sonnet", Type: LogTypeError, CreatedAt: dayStart + 160, UseTime: 100, RequestId: "fallback-chain", Other: fallbackLogOther(t, attempt2...)},
				{ChannelId: 4, ModelName: "gemini-2.5-pro", Type: LogTypeError, CreatedAt: dayStart + 250, UseTime: 90, RequestId: "fallback-chain", Other: fallbackLogOther(t, attempt3...)},
				{ChannelId: 5, ModelName: "o3", Type: LogTypeConsume, CreatedAt: dayStart + 255, UseTime: 255, RequestId: "fallback-chain", Other: fallbackLogOther(t, attempt4...)},
			}
			for i := range logs {
				require.NoError(t, db.Create(&logs[i]).Error)
			}

			metrics, err := GetChannelStatusMetrics(dayStart, dayStart+day-1)
			require.NoError(t, err)

			got := make(map[string]ChannelStatusMetric, len(metrics))
			for _, metric := range metrics {
				require.EqualValues(t, dayStart, metric.Day)
				got[metric.ModelName] = metric
			}

			// Four attempts on four models, never the four rows counted twice.
			require.Len(t, got, 4)
			failed := got["gpt-4o"]
			assert.Equal(t, 2, failed.ChannelID)
			assert.Equal(t, LogTypeError, failed.Type)
			assert.EqualValues(t, 1, failed.Count)
			assert.EqualValues(t, 60, failed.UseTime, "the failed attempt keeps its own latency")

			failed = got["claude-3-7-sonnet"]
			assert.Equal(t, 3, failed.ChannelID)
			assert.Equal(t, LogTypeError, failed.Type)
			assert.EqualValues(t, 1, failed.Count)
			assert.EqualValues(t, 100, failed.UseTime)

			failed = got["gemini-2.5-pro"]
			assert.Equal(t, 4, failed.ChannelID)
			assert.Equal(t, LogTypeError, failed.Type)
			assert.EqualValues(t, 1, failed.Count)
			assert.EqualValues(t, 90, failed.UseTime)

			success := got["o3"]
			assert.Equal(t, 5, success.ChannelID)
			assert.Equal(t, LogTypeConsume, success.Type)
			assert.EqualValues(t, 1, success.Count)
			assert.EqualValues(t, 5, success.UseTime, "a fallback success records its own latency, not the request's")
		})
	}
}

// TestGetChannelStatusMetricsSkipsUnattributableAttempts keeps attempts that
// never reached a known channel or model out of the status counters, and keeps
// the row's own outcome when the record never stated it.
func TestGetChannelStatusMetricsSkipsUnattributableAttempts(t *testing.T) {
	const day = int64(86400)
	dayStart := int64(22000 * day)

	// Attempt 1 has no channel and no model: nothing can be attributed to it.
	unknownAttempt := []map[string]any{
		fallbackAttemptEvent(1, 0, "", 0),
		fallbackOutcomeEvent(1, 0, "", "failure", 10_000),
		fallbackRetryEvent(1, 0, 10_000),
	}
	// Attempt 2 only opened; its outcome lives on the row itself.
	openAttempt := append(append([]map[string]any{}, unknownAttempt...),
		fallbackAttemptEvent(2, 9, "gpt-4o-mini", 10_000),
	)

	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			db := openChannelStatusLogDB(t, dialect)
			previousLogDB := LOG_DB
			LOG_DB = db
			t.Cleanup(func() { LOG_DB = previousLogDB })

			logs := []Log{
				{ChannelId: 9, ModelName: "gpt-4o-mini", Type: LogTypeConsume, CreatedAt: dayStart + 15, UseTime: 5, RequestId: "unknown-first", Other: fallbackLogOther(t, openAttempt...)},
			}
			for i := range logs {
				require.NoError(t, db.Create(&logs[i]).Error)
			}

			metrics, err := GetChannelStatusMetrics(dayStart, dayStart+day-1)
			require.NoError(t, err)
			require.Len(t, metrics, 1)
			assert.Equal(t, 9, metrics[0].ChannelID)
			assert.Equal(t, "gpt-4o-mini", metrics[0].ModelName)
			assert.Equal(t, LogTypeConsume, metrics[0].Type)
			assert.EqualValues(t, 1, metrics[0].Count)
			assert.EqualValues(t, 5, metrics[0].UseTime)
		})
	}
}

func TestGetHistoricalChannelModelsHonorsWindow(t *testing.T) {
	const day = int64(86400)
	now := common.GetTimestamp()

	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			db := openChannelStatusLogDB(t, dialect)
			previousLogDB := LOG_DB
			LOG_DB = db
			t.Cleanup(func() { LOG_DB = previousLogDB })

			logs := []Log{
				{ChannelId: 3, ModelName: "recent", Type: LogTypeConsume, CreatedAt: now - day},
				{ChannelId: 3, ModelName: "ancient", Type: LogTypeConsume, CreatedAt: now - 90*day},
				{ChannelId: 4, ModelName: "other", Type: LogTypeConsume, CreatedAt: now - day},
				{ChannelId: 3, ModelName: "unrelated-log-model", Type: LogTypeSystem, CreatedAt: now - day},
			}
			for i := range logs {
				require.NoError(t, db.Create(&logs[i]).Error)
			}

			models, err := GetHistoricalChannelModels([]int{3}, now-30*day)
			require.NoError(t, err)
			assert.Equal(t, map[int]map[string]struct{}{3: {"recent": {}}}, models)

			historical, err := HasHistoricalChannelModel(3, "recent", now-30*day)
			require.NoError(t, err)
			assert.True(t, historical)

			expired, err := HasHistoricalChannelModel(3, "ancient", now-30*day)
			require.NoError(t, err)
			assert.False(t, expired)

			unknown, err := HasHistoricalChannelModel(3, "never-used", now-30*day)
			require.NoError(t, err)
			assert.False(t, unknown)

			none, err := GetHistoricalChannelModels(nil, now-30*day)
			require.NoError(t, err)
			assert.Empty(t, none)
		})
	}
}
