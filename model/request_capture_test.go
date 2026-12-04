package model

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/clickhouse"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func TestCollapseRequestCaptureBodiesKeepsDistinctBodiesAndAttemptMetadata(t *testing.T) {
	attempts := []*RequestCapture{
		{Attempt: 1, ChannelId: 7, ResponseStatus: 503, RequestBody: "input", UpstreamRequestBody: "input", ResponseBody: "busy"},
		{Attempt: 2, ChannelId: 8, ResponseStatus: 429, RequestBody: "input", UpstreamRequestBody: "input", ResponseBody: "busy"},
		{Attempt: 3, ChannelId: 9, ResponseStatus: 200, RequestBody: "input", RequestTruncated: true, UpstreamRequestBody: "converted", ResponseBody: "answer"},
	}

	CollapseRequestCaptureBodies(attempts)

	assert.Equal(t, []*RequestCapture{
		{Attempt: 1, ChannelId: 7, ResponseStatus: 503, RequestBody: "input", UpstreamRequestBody: "input", ResponseBody: "busy"},
		{Attempt: 2, ChannelId: 8, ResponseStatus: 429},
		{Attempt: 3, ChannelId: 9, ResponseStatus: 200, RequestBody: "input", RequestTruncated: true, UpstreamRequestBody: "converted", ResponseBody: "answer"},
	}, attempts)
}

func TestRequestCaptureReuseKeyIgnoresModel(t *testing.T) {
	first, valid := requestCaptureReuseKey([]byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}]}`))
	require.True(t, valid)
	second, valid := requestCaptureReuseKey([]byte(`{"model":"claude-3-7-sonnet","messages":[{"role":"user","content":"hello"}]}`))
	require.True(t, valid)
	assert.Equal(t, first, second)

	different, valid := requestCaptureReuseKey([]byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"goodbye"}]}`))
	require.True(t, valid)
	assert.NotEqual(t, first, different)
}

func TestReplayBodyHydratesWithoutUpstreamResponse(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&RequestCapture{}, &RequestCaptureBody{}))
	previous := LOG_DB
	LOG_DB = db
	t.Cleanup(func() { LOG_DB = previous })

	bodyID, err := storeRequestCaptureBody(db, requestCaptureBody{data: []byte(`{"id":"cached"}`)})
	require.NoError(t, err)
	capture := &RequestCapture{Id: 1, ReplayBodyId: bodyID, ReuseSourceCaptureId: 99}
	require.NoError(t, db.Create(capture).Error)
	require.NoError(t, hydrateRequestCaptureBodies([]*RequestCapture{capture}))
	assert.Equal(t, `{"id":"cached"}`, capture.ReplayBody)
	assert.True(t, capture.ReuseSourceInvalid)
}

func TestRequestCaptureBodiesDeduplicateAndHydrate(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&RequestCapture{}, &RequestCaptureBody{}))
	previous := LOG_DB
	LOG_DB = db
	t.Cleanup(func() { LOG_DB = previous })

	body := requestCaptureBody{data: []byte(`{"model":"gpt-4o-mini"}`)}
	firstID, err := storeRequestCaptureBody(db, body)
	require.NoError(t, err)
	secondID, err := storeRequestCaptureBody(db, body)
	require.NoError(t, err)
	assert.Equal(t, firstID, secondID)

	captures := []*RequestCapture{
		{Id: 1, RequestBodyId: firstID},
		{Id: 2, UpstreamRequestBodyId: secondID},
	}
	require.NoError(t, db.Create(captures).Error)
	require.NoError(t, hydrateRequestCaptureBodies(captures))
	assert.Equal(t, string(body.data), captures[0].RequestBody)
	assert.Equal(t, string(body.data), captures[1].UpstreamRequestBody)

	var storedCount int64
	require.NoError(t, db.Model(&RequestCaptureBody{}).Count(&storedCount).Error)
	assert.EqualValues(t, 1, storedCount)

	require.NoError(t, DeleteRequestCapture(1))
	require.NoError(t, db.Model(&RequestCaptureBody{}).Count(&storedCount).Error)
	assert.EqualValues(t, 1, storedCount)
	require.NoError(t, DeleteRequestCapture(2))
	require.NoError(t, db.Model(&RequestCaptureBody{}).Count(&storedCount).Error)
	assert.EqualValues(t, 0, storedCount)
}

func isolatedClickHouseTestDriver(t *testing.T) gorm.Dialector {
	t.Helper()
	dsn := os.Getenv("TEST_CLICKHOUSE_DSN")
	if dsn == "" {
		t.Skip("TEST_CLICKHOUSE_DSN not configured")
	}
	admin, err := gorm.Open(clickhouse.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := admin.DB()
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, sqlDB.Close()) })
	database := fmt.Sprintf("capture_cleanup_test_%d", time.Now().UnixNano())
	require.NoError(t, admin.Exec("CREATE DATABASE "+database).Error)
	t.Cleanup(func() { assert.NoError(t, admin.Exec("DROP DATABASE "+database+" SYNC").Error) })
	parsed, err := url.Parse(dsn)
	require.NoError(t, err)
	parsed.Path = "/" + database
	return clickhouse.Open(parsed.String())
}

func TestRequestCaptureCleanupDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres", "clickhouse"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector
			config := &gorm.Config{PrepareStmt: true, NamingStrategy: schema.NamingStrategy{TablePrefix: "capture_cleanup_test_"}}
			switch dialect {
			case "sqlite":
				driver = sqlite.Open(filepath.ToSlash(filepath.Join(t.TempDir(), "capture.db")) + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_txlock=immediate")
			case "mysql":
				dsn := os.Getenv("TEST_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TEST_MYSQL_DSN not configured")
				}
				driver = mysql.Open(dsn)
			case "postgres":
				dsn := os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN not configured")
				}
				driver = postgres.Open(dsn)
			case "clickhouse":
				driver = isolatedClickHouseTestDriver(t)
				config = &gorm.Config{}
			}
			db, err := gorm.Open(driver, config)
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { assert.NoError(t, sqlDB.Close()) })
			previousDB, previousType := LOG_DB, common.LogDatabaseType()
			LOG_DB = db
			common.SetLogDatabaseType(common.DatabaseType(dialect))
			t.Cleanup(func() {
				LOG_DB = previousDB
				common.SetLogDatabaseType(previousType)
			})
			if dialect == "clickhouse" {
				primary, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
				require.NoError(t, err)
				primarySQL, err := primary.DB()
				require.NoError(t, err)
				primarySQL.SetMaxOpenConns(1)
				t.Cleanup(func() { assert.NoError(t, primarySQL.Close()) })
				require.NoError(t, primary.AutoMigrate(&Option{}))
				previousPrimary, previousPrimaryType := DB, common.MainDatabaseType()
				DB = primary
				common.SetMainDatabaseType(common.DatabaseTypeSQLite)
				t.Cleanup(func() {
					DB = previousPrimary
					common.SetMainDatabaseType(previousPrimaryType)
				})
				require.NoError(t, migrateClickHouseRequestCaptures())
			} else {
				t.Cleanup(func() { assert.NoError(t, db.Migrator().DropTable(&RequestCapture{}, &RequestCaptureBody{})) })
				require.NoError(t, db.AutoMigrate(&RequestCapture{}, &RequestCaptureBody{}))
			}
			query := "SELECT version()"
			if dialect == "sqlite" {
				query = "SELECT sqlite_version()"
			}
			var version string
			require.NoError(t, db.Raw(query).Scan(&version).Error)
			t.Logf("database version: %s", version)

			settings := operation_setting.GetLogSetting()
			previousSettings := *settings
			settings.RequestCaptureEnabled = true
			settings.RequestCaptureOriginal = true
			settings.RequestCaptureResponse = true
			settings.RequestCacheEnabled = true
			t.Cleanup(func() { *settings = previousSettings })

			ctx := context.Background()
			const cutoff = 20
			const key = "cache-key"
			old := RequestCapture{
				Id: 1, CreatedAt: cutoff - 1, RequestId: "old", UpstreamRequestId: "upstream",
				UserId: 7, Username: "user", ModelName: "model", ChannelId: 8, ChannelName: "channel", Attempt: 2,
				ResponseStatus: 200, ResponseContentType: "application/json",
				RequestBody: "legacy original", UpstreamRequestBody: "legacy upstream", ResponseBody: "legacy response",
				RequestTruncated: true, UpstreamTruncated: true, ResponseTruncated: true,
				RequestBodyId: 1, UpstreamRequestBodyId: 2, ResponseBodyId: 3, ReplayBodyId: 4, ReuseKey: key,
			}
			fresh := RequestCapture{
				Id: 2, CreatedAt: cutoff, RequestId: "fresh", ReuseSourceCaptureId: old.Id,
				RequestBodyId: 2, UpstreamRequestBodyId: 3, ResponseBodyId: 4, ReplayBodyId: 5, ReuseKey: key,
			}
			bulkCaptures := []RequestCapture{old, fresh}
			bulkBodies := make([]RequestCaptureBody, 0, 1010)
			for i := range 1010 {
				id := int64(i + 1)
				bulkBodies = append(bulkBodies, RequestCaptureBody{Id: id, CreatedAt: 1, ContentHash: fmt.Sprint(id), Body: fmt.Sprintf("body %d", id)})
				if id >= 10 {
					bulkCaptures = append(bulkCaptures, RequestCapture{Id: id, CreatedAt: cutoff - 1, ResponseBodyId: id})
				}
			}
			if dialect == "clickhouse" {
				require.NoError(t, db.Create(&bulkBodies).Error)
				require.NoError(t, db.Create(&bulkCaptures).Error)
			} else {
				require.NoError(t, db.CreateInBatches(bulkBodies, 30).Error)
				require.NoError(t, db.CreateInBatches(bulkCaptures, 30).Error)
			}

			require.NoError(t, DeleteOldRequestCaptureBodies(ctx, cutoff))
			require.NoError(t, DeleteOldRequestCaptureBodies(ctx, cutoff))
			var n int64
			require.NoError(t, db.Model(&RequestCapture{}).Count(&n).Error)
			assert.EqualValues(t, len(bulkCaptures), n)
			cleared, err := GetRequestCapture(old.Id)
			require.NoError(t, err)
			assert.Equal(t, &RequestCapture{
				Id: 1, CreatedAt: cutoff - 1, RequestId: "old", UpstreamRequestId: "upstream",
				UserId: 7, Username: "user", ModelName: "model", ChannelId: 8, ChannelName: "channel", Attempt: 2,
				ResponseStatus: 200, ResponseContentType: "application/json",
			}, cleared)
			remaining, err := GetRequestCapture(fresh.Id)
			require.NoError(t, err)
			assert.Equal(t, "body 2", remaining.RequestBody)
			assert.Equal(t, "body 3", remaining.UpstreamRequestBody)
			assert.Equal(t, "body 4", remaining.ResponseBody)
			assert.Equal(t, "body 5", remaining.ReplayBody)
			assert.False(t, remaining.ReuseSourceInvalid)
			var bodyIDs []int64
			require.NoError(t, db.Model(&RequestCaptureBody{}).Order("id").Pluck("id", &bodyIDs).Error)
			assert.Equal(t, []int64{2, 3, 4, 5}, bodyIDs)

			// An in-flight response may still record metadata, but it cannot
			// restore a body or cache entry once the original attempt is stripped.
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Set(requestCaptureContextKey, old.Id)
			c.Set(requestCaptureReuseKeyContextKey, key)
			UpdateRequestCaptureResponse(old.Id, "late upstream", http.StatusAccepted, "text/plain", true)
			RecordRequestCaptureReplayResponse(c, []byte("late client"), http.StatusOK, "text/plain", false)
			cleared.ResponseStatus = http.StatusAccepted
			cleared.ResponseContentType = "text/plain"
			got, err := GetRequestCapture(old.Id)
			require.NoError(t, err)
			assert.Equal(t, cleared, got)

			BeginCachedRequestCapture(c, 1, "cached", "model", 8, &old)
			cached, err := GetRequestCapture(RequestCaptureID(c))
			require.NoError(t, err)
			require.NotEqual(t, old.Id, cached.Id)
			assert.Equal(t, old.Id, cached.ReuseSourceCaptureId)
			assert.Zero(t, cached.RequestBodyId)
			assert.Zero(t, cached.UpstreamRequestBodyId)
			assert.Zero(t, cached.ResponseBodyId)
			assert.Zero(t, cached.ReplayBodyId)
			assert.Empty(t, cached.ReuseKey)
			require.NoError(t, db.Model(&RequestCaptureBody{}).Count(&n).Error)
			assert.EqualValues(t, 4, n)

			require.NoError(t, db.Create(&RequestCaptureBody{Id: 6, ContentHash: "old-only", Body: "old-only"}).Error)
			require.NoError(t, db.Create(&RequestCapture{Id: 3, CreatedAt: cutoff - 1, RequestBodyId: 2, ResponseBodyId: 6}).Error)
			n, err = DeleteOldRequestCaptures(ctx, cutoff)
			require.NoError(t, err)
			assert.EqualValues(t, len(bulkCaptures), n)
			require.NoError(t, db.Model(&RequestCaptureBody{}).Order("id").Pluck("id", &bodyIDs).Error)
			assert.Equal(t, []int64{2, 3, 4, 5}, bodyIDs)
			remaining, err = GetRequestCapture(fresh.Id)
			require.NoError(t, err)
			assert.Equal(t, "body 5", remaining.ReplayBody)
			assert.True(t, remaining.ReuseSourceInvalid)

			previousMemoryCache := common.MemoryCacheEnabled
			common.MemoryCacheEnabled = true
			t.Cleanup(func() { common.MemoryCacheEnabled = previousMemoryCache })
			settings.RequestCaptureOriginal = false
			settings.RequestCaptureUpstream = false
			live, _ := gin.CreateTestContext(httptest.NewRecorder())
			BeginRequestCapture(live, 1, "user", "model", 0, 1, nil)
			require.NotZero(t, RequestCaptureID(live))
			UpdateRequestCaptureResponse(RequestCaptureID(live), "live response", http.StatusOK, "text/plain", false)
			liveCapture, err := GetRequestCapture(RequestCaptureID(live))
			require.NoError(t, err)
			assert.Equal(t, "live response", liveCapture.ResponseBody)

			n, err = DeleteAllRequestCaptures(ctx)
			require.NoError(t, err)
			assert.EqualValues(t, 3, n)
			require.NoError(t, db.Model(&RequestCaptureBody{}).Count(&n).Error)
			assert.Zero(t, n)
			// Simulate a previous run interrupted between capture and body deletion.
			for _, purge := range []func(context.Context) (int64, error){
				func(ctx context.Context) (int64, error) { return DeleteOldRequestCaptures(ctx, cutoff) },
				DeleteAllRequestCaptures,
			} {
				require.NoError(t, db.Create(&RequestCaptureBody{Id: 6, ContentHash: "orphan", Body: "orphan"}).Error)
				n, err = purge(ctx)
				require.NoError(t, err)
				assert.Zero(t, n)
				require.NoError(t, db.Model(&RequestCaptureBody{}).Count(&n).Error)
				assert.Zero(t, n)
			}
		})
	}
}
