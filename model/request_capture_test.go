package model

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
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
