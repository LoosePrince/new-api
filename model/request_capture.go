package model

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const requestCaptureContextKey = "request_capture_id"
const requestCaptureReuseKeyContextKey = "request_capture_reuse_key"
const requestCaptureReuseSourceContextKey = "request_capture_reuse_source"

// A non-hash key lets response writers distinguish new captures from captures
// whose body fields have already been cleared, even in response-only mode.
const requestCapturePendingReuseKey = "-"

var (
	requestCaptureSequence     atomic.Int64
	requestCaptureBodySequence atomic.Int64
)

func nextRequestCaptureID() int64 {
	now := time.Now().UnixNano()
	for {
		previous := requestCaptureSequence.Load()
		candidate := max(now, previous+1)
		if requestCaptureSequence.CompareAndSwap(previous, candidate) {
			return candidate
		}
	}
}

func nextRequestCaptureBodyID() int64 {
	now := time.Now().UnixNano()
	for {
		previous := requestCaptureBodySequence.Load()
		candidate := max(now, previous+1)
		if requestCaptureBodySequence.CompareAndSwap(previous, candidate) {
			return candidate
		}
	}
}

// RequestCapture stores one bounded upstream attempt. Bodies are intentionally
// kept outside logs so normal list and export queries remain small.
type RequestCapture struct {
	Id                    int64           `json:"id" gorm:"primaryKey"`
	RequestId             string          `json:"request_id" gorm:"index;type:varchar(64)"`
	UpstreamRequestId     string          `json:"upstream_request_id" gorm:"index;type:varchar(128)"`
	CreatedAt             int64           `json:"created_at" gorm:"index"`
	UserId                int             `json:"user_id" gorm:"index"`
	Username              string          `json:"username" gorm:"index;default:''"`
	ModelName             string          `json:"model_name" gorm:"index;default:''"`
	ChannelId             int             `json:"channel_id" gorm:"index"`
	ChannelName           string          `json:"channel_name" gorm:"default:''"`
	Attempt               int             `json:"attempt"`
	RequestBody           string          `json:"request_body,omitempty" gorm:"type:text"`
	UpstreamRequestBody   string          `json:"upstream_request_body,omitempty" gorm:"type:text"`
	ResponseBody          string          `json:"response_body,omitempty" gorm:"type:text"`
	ResponseStatus        int             `json:"response_status,omitempty"`
	ResponseContentType   string          `json:"response_content_type,omitempty" gorm:"type:varchar(255)"`
	RequestTruncated      bool            `json:"request_truncated,omitempty"`
	UpstreamTruncated     bool            `json:"upstream_truncated,omitempty"`
	ResponseTruncated     bool            `json:"response_truncated,omitempty"`
	RequestBodyId         int64           `json:"-" gorm:"index"`
	UpstreamRequestBodyId int64           `json:"-" gorm:"index"`
	ResponseBodyId        int64           `json:"-" gorm:"index"`
	ReplayBodyId          int64           `json:"-" gorm:"index"`
	ReuseKey              string          `json:"-" gorm:"index;type:varchar(64)"`
	ReuseSourceCaptureId  int64           `json:"reuse_source_capture_id,omitempty" gorm:"index"`
	ReuseSourceInvalid    bool            `json:"reuse_source_invalid,omitempty" gorm:"-"`
	ReplayBody            string          `json:"replay_body,omitempty" gorm:"-"`
	ReplayTruncated       bool            `json:"replay_truncated,omitempty" gorm:"-"`
	ReuseSource           *RequestCapture `json:"reuse_source,omitempty" gorm:"-"`
}

// RequestCaptureBody stores each distinct captured body once. RequestCapture
// rows keep references to these records so retries do not duplicate large text.
type RequestCaptureBody struct {
	Id          int64  `json:"-" gorm:"primaryKey"`
	ContentHash string `json:"-" gorm:"index:idx_request_capture_body_hash,unique;type:varchar(64)"`
	CreatedAt   int64  `json:"-" gorm:"index"`
	Body        string `json:"-" gorm:"type:text"`
	Truncated   bool   `json:"-"`
}

type requestCaptureBody struct {
	data      []byte
	truncated bool
}

type requestCaptureResponseReader struct {
	body        io.ReadCloser
	captureID   int64
	status      int
	contentType string
	maxBytes    int64
	data        bytes.Buffer
	truncated   bool
	once        sync.Once
}

func (r *requestCaptureResponseReader) Read(p []byte) (int, error) {
	n, err := r.body.Read(p)
	if n > 0 {
		remaining := r.maxBytes - int64(r.data.Len())
		if remaining > 0 {
			if int64(n) > remaining {
				_, _ = r.data.Write(p[:remaining])
				r.truncated = true
			} else {
				_, _ = r.data.Write(p[:n])
			}
		} else {
			r.truncated = true
		}
	}
	if err == io.EOF {
		r.persist()
	}
	return n, err
}

func (r *requestCaptureResponseReader) Close() error {
	err := r.body.Close()
	r.persist()
	return err
}

func (r *requestCaptureResponseReader) persist() {
	r.once.Do(func() {
		UpdateRequestCaptureResponse(r.captureID, r.data.String(), r.status, r.contentType, r.truncated)
	})
}

func requestCaptureLimit() int64 {
	kb := operation_setting.GetLogSetting().RequestCaptureMaxBodyKB
	if kb < 1 {
		kb = 256
	}
	return int64(kb) * 1024
}

func captureBytes(reader io.Reader, maxBytes int64) (requestCaptureBody, bool) {
	if reader == nil || maxBytes <= 0 {
		return requestCaptureBody{}, false
	}
	var source io.Reader = reader
	if replayable, ok := reader.(interface{ NewReader() (io.ReadCloser, error) }); ok {
		clone, err := replayable.NewReader()
		if err != nil {
			return requestCaptureBody{}, false
		}
		defer clone.Close()
		source = clone
	}
	data, err := io.ReadAll(io.LimitReader(source, maxBytes+1))
	if err != nil {
		return requestCaptureBody{}, false
	}
	truncated := int64(len(data)) > maxBytes
	if truncated {
		data = data[:maxBytes]
	}
	return requestCaptureBody{data: data, truncated: truncated}, true
}

func captureOriginalBody(c *gin.Context, maxBytes int64) (requestCaptureBody, bool) {
	if c == nil {
		return requestCaptureBody{}, false
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return requestCaptureBody{}, false
	}
	return captureBytes(storage, maxBytes)
}

// storeRequestCaptureBody must share the write lock with the reference write.
func storeRequestCaptureBody(db *gorm.DB, body requestCaptureBody) (int64, error) {
	if len(body.data) == 0 {
		return 0, nil
	}
	hashInput := append(bytes.Clone(body.data), byte(0))
	if body.truncated {
		hashInput[len(hashInput)-1] = 1
	}
	digest := sha256.Sum256(hashInput)
	hash := hex.EncodeToString(digest[:])
	var stored RequestCaptureBody
	err := db.Select("id").Where("content_hash = ?", hash).First(&stored).Error
	if err == nil {
		return stored.Id, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, err
	}
	stored = RequestCaptureBody{
		Id:          nextRequestCaptureBodyID(),
		ContentHash: hash,
		CreatedAt:   common.GetTimestamp(),
		Body:        string(body.data),
		Truncated:   body.truncated,
	}
	if err := db.Create(&stored).Error; err != nil {
		return 0, err
	}
	return stored.Id, nil
}

// CollapseRequestCaptureBodies keeps one copy of each captured body per role
// within a request, leaving the metadata for every upstream attempt intact.
func CollapseRequestCaptureBodies(items []*RequestCapture) {
	type bodyKey struct {
		role      int
		body      string
		truncated bool
	}
	seen := make(map[bodyKey]struct{})
	for _, capture := range items {
		if capture == nil {
			continue
		}
		for role, field := range [...]struct {
			body      *string
			truncated *bool
		}{
			{&capture.RequestBody, &capture.RequestTruncated},
			{&capture.UpstreamRequestBody, &capture.UpstreamTruncated},
			{&capture.ResponseBody, &capture.ResponseTruncated},
		} {
			if *field.body == "" {
				continue
			}
			key := bodyKey{role, *field.body, *field.truncated}
			if _, duplicate := seen[key]; duplicate {
				*field.body = ""
				*field.truncated = false
				continue
			}
			seen[key] = struct{}{}
		}
	}
}

func hydrateRequestCaptureBodies(items []*RequestCapture) error {
	bodyIDs := make(map[int64]struct{})
	for _, capture := range items {
		for _, id := range []int64{
			capture.RequestBodyId,
			capture.UpstreamRequestBodyId,
			capture.ResponseBodyId,
			capture.ReplayBodyId,
		} {
			if id > 0 {
				bodyIDs[id] = struct{}{}
			}
		}
	}
	if len(bodyIDs) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(bodyIDs))
	for id := range bodyIDs {
		ids = append(ids, id)
	}
	var bodies []RequestCaptureBody
	if err := LOG_DB.Where("id IN ?", ids).Find(&bodies).Error; err != nil {
		return err
	}
	byID := make(map[int64]RequestCaptureBody, len(bodies))
	for _, body := range bodies {
		byID[body.Id] = body
	}
	sourceIDs := make([]int64, 0)
	for _, capture := range items {
		if capture.ReuseSourceCaptureId > 0 {
			sourceIDs = append(sourceIDs, capture.ReuseSourceCaptureId)
		}
	}
	if len(sourceIDs) > 0 {
		var existingSourceIDs []int64
		if err := LOG_DB.Model(&RequestCapture{}).Where("id IN ?", sourceIDs).Pluck("id", &existingSourceIDs).Error; err != nil {
			return err
		}
		existing := make(map[int64]struct{}, len(existingSourceIDs))
		for _, id := range existingSourceIDs {
			existing[id] = struct{}{}
		}
		for _, capture := range items {
			if capture.ReuseSourceCaptureId > 0 {
				_, sourceExists := existing[capture.ReuseSourceCaptureId]
				capture.ReuseSourceInvalid = !sourceExists
			}
		}
	}
	for _, capture := range items {
		if body, ok := byID[capture.RequestBodyId]; ok {
			capture.RequestBody = body.Body
			capture.RequestTruncated = body.Truncated
		}
		if body, ok := byID[capture.UpstreamRequestBodyId]; ok {
			capture.UpstreamRequestBody = body.Body
			capture.UpstreamTruncated = body.Truncated
		}
		if body, ok := byID[capture.ResponseBodyId]; ok {
			capture.ResponseBody = body.Body
			capture.ResponseTruncated = body.Truncated
		}
		if body, ok := byID[capture.ReplayBodyId]; ok {
			capture.ReplayBody = body.Body
			capture.ReplayTruncated = body.Truncated
		}
	}
	return nil
}

func requestCaptureReuseEnabled() bool {
	settings := operation_setting.GetLogSetting()
	return settings.RequestCaptureEnabled && settings.RequestCaptureOriginal &&
		settings.RequestCaptureResponse && settings.RequestCacheEnabled
}

func requestCaptureReuseKey(data []byte) (string, bool) {
	if len(data) == 0 {
		return "", false
	}

	var object map[string]json.RawMessage
	canonical := data
	if err := common.Unmarshal(data, &object); err == nil && object != nil {
		delete(object, "model")
		encoded, err := common.Marshal(object)
		if err != nil {
			return "", false
		}
		canonical = encoded
	}
	digest := sha256.Sum256(canonical)
	return hex.EncodeToString(digest[:]), true
}

func requestCaptureReuseKeyFromContext(c *gin.Context) (string, bool) {
	if c == nil || !requestCaptureReuseEnabled() {
		return "", false
	}
	body, ok := captureOriginalBody(c, requestCaptureLimit())
	if !ok || body.truncated {
		return "", false
	}
	key, valid := requestCaptureReuseKey(body.data)
	if !valid {
		return "", false
	}
	path := ""
	method := ""
	if c.Request != nil && c.Request.URL != nil {
		path = c.Request.URL.RequestURI()
		method = c.Request.Method
	}
	digest := sha256.Sum256([]byte(method + "\n" + path + "\n" + key))
	key = hex.EncodeToString(digest[:])
	c.Set(requestCaptureReuseKeyContextKey, key)
	return key, true
}

// FindReusableRequestCapture returns the newest complete successful client
// response whose canonical request body matches the current request with model
// removed. Cache rows are excluded so a replay can never chain indefinitely.
func FindReusableRequestCapture(c *gin.Context) (*RequestCapture, error) {
	key, ok := requestCaptureReuseKeyFromContext(c)
	if !ok {
		return nil, nil
	}
	var capture RequestCapture
	err := LOG_DB.Where("reuse_key = ? AND reuse_source_capture_id = 0 AND replay_body_id > 0", key).
		Where("response_status >= ? AND response_status < ?", http.StatusOK, http.StatusMultipleChoices).
		Order("created_at desc, id desc").First(&capture).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := hydrateRequestCaptureBodies([]*RequestCapture{&capture}); err != nil {
		return nil, err
	}
	if capture.ReplayBody == "" || capture.ReplayTruncated {
		return nil, nil
	}
	return &capture, nil
}

// BeginCachedRequestCapture creates a request-record row that reuses all body
// references from the source instead of inserting duplicate body content.
func BeginCachedRequestCapture(c *gin.Context, userID int, username, modelName string, channelID int, source *RequestCapture) {
	if c == nil || source == nil || !requestCaptureReuseEnabled() {
		return
	}
	capture := &RequestCapture{
		Id:                   nextRequestCaptureID(),
		RequestId:            c.GetString(common.RequestIdKey),
		UpstreamRequestId:    source.UpstreamRequestId,
		CreatedAt:            common.GetTimestamp(),
		UserId:               userID,
		Username:             username,
		ModelName:            modelName,
		ChannelId:            channelID,
		ChannelName:          source.ChannelName,
		Attempt:              1,
		ResponseStatus:       source.ResponseStatus,
		ResponseContentType:  source.ResponseContentType,
		ReuseSourceCaptureId: source.Id,
	}
	if err := withRequestCaptureWrite(context.Background(), func(db *gorm.DB) error {
		// Cleanup may have stripped or deleted the source since cache lookup.
		var current RequestCapture
		err := db.Select("request_body_id", "upstream_request_body_id", "response_body_id", "replay_body_id", "response_truncated").
			Where("id = ? AND reuse_key = ? AND replay_body_id = ?", source.Id, source.ReuseKey, source.ReplayBodyId).
			Where("replay_body_id > 0").Take(&current).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err == nil {
			capture.RequestBodyId = current.RequestBodyId
			capture.UpstreamRequestBodyId = current.UpstreamRequestBodyId
			capture.ResponseBodyId = current.ResponseBodyId
			capture.ReplayBodyId = current.ReplayBodyId
			capture.ResponseTruncated = current.ResponseTruncated
			capture.ReuseKey = source.ReuseKey
		}
		return db.Create(capture).Error
	}); err != nil {
		common.SysLog(common.LogText("failed to record cached request capture: %s", err.Error()))
		return
	}
	c.Set(requestCaptureContextKey, capture.Id)
	c.Set(requestCaptureReuseKeyContextKey, source.ReuseKey)
	c.Set(requestCaptureReuseSourceContextKey, source.Id)
}

// BeginRequestCapture creates a row for the current upstream attempt and keeps
// its id in the request context for response capture.
func BeginRequestCapture(c *gin.Context, userID int, username, modelName string, channelID, attempt int, upstreamBody io.Reader) {
	settings := operation_setting.GetLogSetting()
	if !settings.RequestCaptureEnabled || c == nil {
		return
	}
	capture := &RequestCapture{
		Id:        nextRequestCaptureID(),
		RequestId: c.GetString(common.RequestIdKey),
		CreatedAt: common.GetTimestamp(),
		UserId:    userID,
		Username:  username,
		ModelName: modelName,
		ChannelId: channelID,
		Attempt:   attempt,
		ReuseKey:  requestCapturePendingReuseKey,
	}
	if channel, err := CacheGetChannel(channelID); err == nil {
		capture.ChannelName = channel.Name
	}
	var original, upstream requestCaptureBody
	if settings.RequestCaptureOriginal {
		if body, ok := captureOriginalBody(c, requestCaptureLimit()); ok {
			original = body
			if !body.truncated && settings.RequestCacheEnabled {
				if key, valid := requestCaptureReuseKeyFromContext(c); valid {
					capture.ReuseKey = key
				}
			}
		}
	}
	if settings.RequestCaptureUpstream {
		upstream, _ = captureBytes(upstreamBody, requestCaptureLimit())
	}
	if err := withRequestCaptureWrite(context.Background(), func(db *gorm.DB) error {
		var err error
		capture.RequestBodyId, err = storeRequestCaptureBody(db, original)
		if err != nil {
			common.SysLog(common.LogText("failed to store original request capture body: %s", err.Error()))
			capture.RequestBody = string(original.data)
			capture.RequestTruncated = original.truncated
		}
		capture.UpstreamRequestBodyId, err = storeRequestCaptureBody(db, upstream)
		if err != nil {
			common.SysLog(common.LogText("failed to store upstream request capture body: %s", err.Error()))
			capture.UpstreamRequestBody = string(upstream.data)
			capture.UpstreamTruncated = upstream.truncated
		}
		return db.Create(capture).Error
	}); err != nil {
		common.SysLog(common.LogText("failed to record request capture: %s", err.Error()))
		return
	}
	c.Set(requestCaptureContextKey, capture.Id)
}

func WrapRequestCaptureResponse(c *gin.Context, response *http.Response) {
	if c == nil || response == nil || response.Body == nil || !operation_setting.GetLogSetting().RequestCaptureResponse {
		return
	}
	id := RequestCaptureID(c)
	if id == 0 {
		return
	}
	response.Body = &requestCaptureResponseReader{
		body:        response.Body,
		captureID:   id,
		status:      response.StatusCode,
		contentType: response.Header.Get("Content-Type"),
		maxBytes:    requestCaptureLimit(),
	}
}

func UpdateRequestCaptureResponse(id int64, body string, status int, contentType string, truncated bool) {
	if id == 0 || !operation_setting.GetLogSetting().RequestCaptureResponse {
		return
	}
	if err := withRequestCaptureWrite(context.Background(), func(db *gorm.DB) error {
		var capture RequestCapture
		if err := db.Select("reuse_key").Where("id = ?", id).Take(&capture).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		updates := map[string]any{
			"response_status":       status,
			"response_content_type": contentType,
		}
		if capture.ReuseKey != "" {
			bodyID, err := storeRequestCaptureBody(db, requestCaptureBody{data: []byte(body), truncated: truncated})
			updates["response_body_id"] = bodyID
			updates["response_truncated"] = truncated
			updates["response_body"] = ""
			if err != nil {
				common.SysLog(common.LogText("failed to store upstream response capture body: %s", err.Error()))
				updates["response_body"] = body
			}
		}
		return db.Model(&RequestCapture{}).Where("id = ?", id).Updates(updates).Error
	}); err != nil {
		common.SysLog(common.LogText("failed to update request capture response: %s", err.Error()))
	}
}

func RecordRequestCaptureReplayResponse(c *gin.Context, body []byte, status int, contentType string, truncated bool) {
	if c == nil || !requestCaptureReuseEnabled() {
		return
	}
	id := RequestCaptureID(c)
	if id == 0 {
		return
	}
	key, _ := c.Get(requestCaptureReuseKeyContextKey)
	if key == nil {
		key, _ = requestCaptureReuseKeyFromContext(c)
	}
	keyString, _ := key.(string)
	if keyString == "" || truncated || status < http.StatusOK || status >= http.StatusMultipleChoices {
		return
	}
	if c.GetInt64(requestCaptureReuseSourceContextKey) > 0 {
		return
	}
	if err := withRequestCaptureWrite(context.Background(), func(db *gorm.DB) error {
		var capture RequestCapture
		if err := db.Select("id").Where("id = ? AND reuse_key <> ?", id, "").Take(&capture).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		bodyID, err := storeRequestCaptureBody(db, requestCaptureBody{data: body})
		if err != nil {
			return err
		}
		return db.Model(&RequestCapture{}).Where("id = ?", id).Updates(map[string]any{
			"reuse_key":             keyString,
			"replay_body_id":        bodyID,
			"response_status":       status,
			"response_content_type": contentType,
		}).Error
	}); err != nil {
		common.SysLog(common.LogText("failed to index reusable response: %s", err.Error()))
	}
}

func SetRequestCaptureUpstreamRequestID(c *gin.Context, id string) {
	if c == nil || id == "" {
		return
	}
	captureID, ok := c.Get(requestCaptureContextKey)
	if !ok {
		return
	}
	parsed, ok := captureID.(int64)
	if !ok {
		return
	}
	_ = LOG_DB.Model(&RequestCapture{}).Where("id = ?", parsed).Update("upstream_request_id", id).Error
}

func GetRequestCaptures(requestID string, page, pageSize int) (items []*RequestCapture, total int64, err error) {
	query := LOG_DB.Model(&RequestCapture{}).Where("request_id = ?", requestID)
	if err = query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err = query.Order("created_at desc, id desc").Limit(pageSize).Offset((page - 1) * pageSize).Find(&items).Error
	if err != nil {
		return nil, total, err
	}
	if err := hydrateRequestCaptureBodies(items); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func GetRequestCapture(id int64) (*RequestCapture, error) {
	var capture RequestCapture
	if err := LOG_DB.First(&capture, id).Error; err != nil {
		return nil, err
	}
	if err := hydrateRequestCaptureBodies([]*RequestCapture{&capture}); err != nil {
		return nil, err
	}
	return &capture, nil
}

func RequestCaptureID(c *gin.Context) int64 {
	if c == nil {
		return 0
	}
	value, _ := c.Get(requestCaptureContextKey)
	id, _ := value.(int64)
	return id
}
