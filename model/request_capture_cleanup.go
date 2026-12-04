package model

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// Each batch holds the same database lock as writers that attach body IDs. A
// process mutex would not protect a shared log database from another node.
func withRequestCaptureWrite(ctx context.Context, write func(*gorm.DB) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	db, kind := LOG_DB, common.LogDatabaseType()
	if kind == common.DatabaseTypeClickHouse {
		// ClickHouse has no transaction or advisory lock for these mutations.
		// Coordinate through the application's shared primary database. Once a
		// mutation starts, wait for it before allowing another writer to attach
		// IDs that might still be in the process of being removed.
		db, kind = DB, common.MainDatabaseType()
		operation := write
		write = func(lockDB *gorm.DB) error {
			if kind == common.DatabaseTypeSQLite {
				// Acquire SQLite's write lock even when a custom DSN uses
				// deferred transactions. This statement changes no options.
				if err := lockDB.Model(&Option{}).Where("1 = 0").Update("value", "").Error; err != nil {
					return err
				}
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			mutationCtx := clickhouse.Context(context.WithoutCancel(ctx), clickhouse.WithSettings(clickhouse.Settings{
				"mutations_sync": 1,
				"async_insert":   0,
			}))
			return operation(LOG_DB.WithContext(mutationCtx))
		}
	}

	switch kind {
	case common.DatabaseTypeMySQL:
		const name = "CONCAT('request-capture:', MD5(DATABASE()))"
		return db.WithContext(ctx).Connection(func(conn *gorm.DB) error {
			conn = conn.Session(&gorm.Session{NewDB: true})
			var acquired sql.NullInt64
			if err := conn.Raw("SELECT GET_LOCK(" + name + ", 30)").Row().Scan(&acquired); err != nil {
				return err
			}
			if acquired.Int64 != 1 {
				return errors.New("timed out waiting for the request capture write lock")
			}
			defer conn.WithContext(context.Background()).Exec("DO RELEASE_LOCK(" + name + ")")
			return write(conn)
		})
	case common.DatabaseTypePostgreSQL:
		const lockKey int64 = 0x726571636170
		return db.WithContext(ctx).Connection(func(conn *gorm.DB) error {
			conn = conn.Session(&gorm.Session{NewDB: true})
			defer conn.WithContext(context.Background()).Exec("SELECT pg_advisory_unlock(?)", lockKey)
			if err := conn.Exec("SELECT pg_advisory_lock(?)", lockKey).Error; err != nil {
				return err
			}
			return write(conn)
		})
	default:
		// The SQLite log DSN uses BEGIN IMMEDIATE to serialize writers, even
		// when they first read references and only then write.
		return db.WithContext(ctx).Transaction(write)
	}
}

// Each mutation and each per-role reference lookup binds one batch of IDs.
// Leave headroom below SQLite's 999-variable limit for update values.
const requestCaptureCleanupBatchSize = 200

var requestCaptureBodyColumns = [...]string{
	"request_body_id", "upstream_request_body_id", "response_body_id", "replay_body_id",
}

// pruneRequestCaptureBodyBatch runs under the write lock so reference creation
// cannot race the last reference check. DISTINCT bounds the result even for a
// body shared by many attempts.
func pruneRequestCaptureBodyBatch(db *gorm.DB, ids []int64) error {
	for _, column := range requestCaptureBodyColumns {
		if len(ids) == 0 {
			return nil
		}
		var referenced []int64
		if err := db.Model(&RequestCapture{}).Distinct().Where(column+" IN ?", ids).Pluck(column, &referenced).Error; err != nil {
			return err
		}
		slices.Sort(referenced)
		ids = slices.DeleteFunc(ids, func(id int64) bool {
			_, found := slices.BinarySearch(referenced, id)
			return found
		})
	}
	if len(ids) == 0 {
		return nil
	}
	return db.Where("id IN ?", ids).Delete(&RequestCaptureBody{}).Error
}

func DeleteRequestCapture(id int64) error {
	return withRequestCaptureWrite(context.Background(), func(db *gorm.DB) error {
		var capture RequestCapture
		err := db.Select(requestCaptureBodyColumns[:]).Where("id = ?", id).Take(&capture).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := db.Where("id = ?", id).Delete(&RequestCapture{}).Error; err != nil {
			return err
		}
		ids := []int64{capture.RequestBodyId, capture.UpstreamRequestBodyId, capture.ResponseBodyId, capture.ReplayBodyId}
		return pruneRequestCaptureBodyBatch(db, slices.DeleteFunc(ids, func(id int64) bool { return id == 0 }))
	})
}

// DeleteOldRequestCaptureBodies clears all payload and replay-key fields before
// the cutoff, preserving the attempt rows and their metadata.
func DeleteOldRequestCaptureBodies(ctx context.Context, targetTimestamp int64) error {
	_, err := cleanRequestCaptures(ctx, &targetTimestamp, true)
	return err
}

func DeleteOldRequestCaptures(ctx context.Context, targetTimestamp int64) (int64, error) {
	return cleanRequestCaptures(ctx, &targetTimestamp, false)
}

func DeleteAllRequestCaptures(ctx context.Context) (int64, error) {
	return cleanRequestCaptures(ctx, nil, false)
}

func cleanRequestCaptures(ctx context.Context, cutoff *int64, bodiesOnly bool) (int64, error) {
	// Bound the walk to rows present when cleanup starts, so live traffic
	// can't keep a delete-all or orphan sweep running indefinitely.
	var lastCaptureIDs []int64
	if err := LOG_DB.WithContext(ctx).Model(&RequestCapture{}).Order("id DESC").Limit(1).Pluck("id", &lastCaptureIDs).Error; err != nil {
		return 0, err
	}
	var total int64
	if len(lastCaptureIDs) > 0 {
		updates := map[string]any{
			"request_body": "", "upstream_request_body": "", "response_body": "", "reuse_key": "",
			"request_truncated": false, "upstream_truncated": false, "response_truncated": false,
		}
		for _, column := range requestCaptureBodyColumns {
			updates[column] = int64(0)
		}
		var after *int64
		for {
			var ids []int64
			var deleted int64
			err := withRequestCaptureWrite(ctx, func(db *gorm.DB) error {
				query := db.Model(&RequestCapture{}).Where("id <= ?", lastCaptureIDs[0])
				if after != nil {
					query = query.Where("id > ?", *after)
				}
				if cutoff != nil {
					query = query.Where("created_at < ?", *cutoff)
				}
				if bodiesOnly {
					query = query.Where(`request_body <> '' OR upstream_request_body <> '' OR response_body <> '' OR reuse_key <> ''
						OR request_body_id <> 0 OR upstream_request_body_id <> 0 OR response_body_id <> 0 OR replay_body_id <> 0
						OR request_truncated = ? OR upstream_truncated = ? OR response_truncated = ?`, true, true, true)
				}
				if err := query.Order("id").Limit(requestCaptureCleanupBatchSize).Pluck("id", &ids).Error; err != nil || len(ids) == 0 {
					return err
				}
				if bodiesOnly {
					return db.Model(&RequestCapture{}).Where("id IN ?", ids).Updates(updates).Error
				}
				result := db.Where("id IN ?", ids).Delete(&RequestCapture{})
				deleted = result.RowsAffected
				if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
					// ClickHouse mutations do not return the affected row count.
					deleted = int64(len(ids))
				}
				return result.Error
			})
			if err != nil {
				return total, err
			}
			total += deleted
			if len(ids) < requestCaptureCleanupBatchSize {
				break
			}
			after = &ids[len(ids)-1]
		}
	}

	// Sweep independently of the capture batches so a retry finds bodies left
	// behind by an interrupted cleanup, as well as pre-existing orphans.
	var lastBodyIDs []int64
	if err := LOG_DB.WithContext(ctx).Model(&RequestCaptureBody{}).Order("id DESC").Limit(1).Pluck("id", &lastBodyIDs).Error; err != nil || len(lastBodyIDs) == 0 {
		return total, err
	}
	var after *int64
	for {
		var next int64
		var done bool
		err := withRequestCaptureWrite(ctx, func(db *gorm.DB) error {
			var ids []int64
			query := db.Model(&RequestCaptureBody{}).Where("id <= ?", lastBodyIDs[0])
			if after != nil {
				query = query.Where("id > ?", *after)
			}
			if err := query.Order("id").Limit(requestCaptureCleanupBatchSize).Pluck("id", &ids).Error; err != nil {
				return err
			}
			done = len(ids) < requestCaptureCleanupBatchSize
			if !done {
				next = ids[len(ids)-1]
			}
			return pruneRequestCaptureBodyBatch(db, ids)
		})
		if err != nil || done {
			return total, err
		}
		after = &next
	}
}
