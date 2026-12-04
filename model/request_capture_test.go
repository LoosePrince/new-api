package model

import (
	"context"
	"fmt"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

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

	bodyID, err := storeRequestCaptureBody(requestCaptureBody{data: []byte(`{"id":"cached"}`)})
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
	firstID, err := storeRequestCaptureBody(body)
	require.NoError(t, err)
	secondID, err := storeRequestCaptureBody(body)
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

// TestDeleteOldRequestCapturesBatchesLargeHistory guards the bound-parameter
// limit: a single IN list over more than SQLITE_MAX_VARIABLE_NUMBER ids used to
// fail the whole cleanup, leaving every body row behind as an orphan.
func TestDeleteOldRequestCapturesBatchesLargeHistory(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&RequestCapture{}, &RequestCaptureBody{}))
	previous := LOG_DB
	LOG_DB = db
	t.Cleanup(func() { LOG_DB = previous })

	// Comfortably past one delete batch so the chunking loop runs more than once.
	const total = requestCaptureDeleteBatchSize*2 + 17
	captures := make([]RequestCapture, 0, total)
	bodies := make([]RequestCaptureBody, 0, total)
	for i := 0; i < total; i++ {
		bodyID := int64(i + 1)
		bodies = append(bodies, RequestCaptureBody{
			Id:          bodyID,
			ContentHash: fmt.Sprintf("hash-%d", bodyID),
			CreatedAt:   1,
			Body:        "{}",
		})
		captures = append(captures, RequestCapture{
			Id:            int64(i + 1),
			CreatedAt:     1,
			RequestBodyId: bodyID,
		})
	}
	require.NoError(t, db.CreateInBatches(bodies, 1000).Error)
	require.NoError(t, db.CreateInBatches(captures, 1000).Error)

	deleted, err := DeleteOldRequestCaptures(context.Background(), 2)
	require.NoError(t, err)
	assert.EqualValues(t, total, deleted)

	var remainingCaptures, remainingBodies int64
	require.NoError(t, db.Model(&RequestCapture{}).Count(&remainingCaptures).Error)
	require.NoError(t, db.Model(&RequestCaptureBody{}).Count(&remainingBodies).Error)
	assert.EqualValues(t, 0, remainingCaptures)
	assert.EqualValues(t, 0, remainingBodies)
}

// TestDeleteOldRequestCapturesKeepsReferencedBodies makes sure the batched
// cleanup still refuses to drop a body another capture still points at.
func TestDeleteOldRequestCapturesKeepsReferencedBodies(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&RequestCapture{}, &RequestCaptureBody{}))
	previous := LOG_DB
	LOG_DB = db
	t.Cleanup(func() { LOG_DB = previous })

	shared := RequestCaptureBody{Id: 7, ContentHash: "shared", CreatedAt: 1, Body: "{}"}
	require.NoError(t, db.Create(&shared).Error)
	// The expired capture is deleted; the fresh one keeps the shared body alive.
	require.NoError(t, db.Create(&RequestCapture{Id: 1, CreatedAt: 1, RequestBodyId: shared.Id}).Error)
	require.NoError(t, db.Create(&RequestCapture{Id: 2, CreatedAt: 100, ResponseBodyId: shared.Id}).Error)

	_, err = DeleteOldRequestCaptures(context.Background(), 2)
	require.NoError(t, err)

	var remainingBodies int64
	require.NoError(t, db.Model(&RequestCaptureBody{}).Count(&remainingBodies).Error)
	assert.EqualValues(t, 1, remainingBodies)
}
