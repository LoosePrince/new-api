package model

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"

	"gorm.io/gorm"
)

func applyExplicitLogTextFilter(tx *gorm.DB, column string, value string) (*gorm.DB, error) {
	if value == "" {
		return tx, nil
	}
	if strings.Contains(value, "%") {
		condition, pattern, err := buildLogLikeCondition(column, value)
		if err != nil {
			return nil, err
		}
		return tx.Where(condition, pattern), nil
	}
	return tx.Where(column+" = ?", value), nil
}

func buildLogLikeCondition(column string, value string) (string, string, error) {
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		pattern, err := sanitizeClickHouseLikePattern(value)
		if err != nil {
			return "", "", err
		}
		return column + " LIKE ?", pattern, nil
	}

	pattern, err := sanitizeLikePattern(value)
	if err != nil {
		return "", "", err
	}
	return column + " LIKE ? ESCAPE '!'", pattern, nil
}

func sanitizeClickHouseLikePattern(input string) (string, error) {
	input = strings.ReplaceAll(input, `\`, `\\`)
	input = strings.ReplaceAll(input, `_`, `\_`)

	if err := validateLikePattern(input); err != nil {
		return "", err
	}
	return input, nil
}

type Log struct {
	Id                int               `json:"id" gorm:"index:idx_created_at_id,priority:2;index:idx_user_id_id,priority:2"`
	UserId            int               `json:"user_id" gorm:"index;index:idx_user_id_id,priority:1"`
	CreatedAt         int64             `json:"created_at" gorm:"bigint;index:idx_created_at_id,priority:1;index:idx_created_at_type"`
	Type              int               `json:"type" gorm:"index:idx_created_at_type"`
	Content           string            `json:"content"`
	Username          string            `json:"username" gorm:"index;index:index_username_model_name,priority:2;default:''"`
	TokenName         string            `json:"token_name" gorm:"index;default:''"`
	ModelName         string            `json:"model_name" gorm:"index;index:index_username_model_name,priority:1;default:''"`
	Quota             int               `json:"quota" gorm:"default:0"`
	PromptTokens      int               `json:"prompt_tokens" gorm:"default:0"`
	CompletionTokens  int               `json:"completion_tokens" gorm:"default:0"`
	UseTime           int               `json:"use_time" gorm:"default:0"`
	IsStream          bool              `json:"is_stream"`
	ChannelId         int               `json:"channel" gorm:"index"`
	ChannelName       string            `json:"channel_name" gorm:"->"`
	TokenId           int               `json:"token_id" gorm:"default:0;index"`
	Group             string            `json:"group" gorm:"index"`
	Ip                string            `json:"ip" gorm:"index;default:''"`
	RequestId         string            `json:"request_id,omitempty" gorm:"type:varchar(64);index:idx_logs_request_id;default:''"`
	UpstreamRequestId string            `json:"upstream_request_id,omitempty" gorm:"type:varchar(128);index:idx_logs_upstream_request_id;default:''"`
	Other             string            `json:"other"`
	RequestCaptures   []*RequestCapture `json:"request_captures,omitempty" gorm:"-"`
}

type ChannelStatusMetric struct {
	ChannelID    int    `json:"channel_id"`
	ModelName    string `json:"model_name"`
	Day          int64  `json:"day"`
	Type         int    `json:"type"`
	Count        int64  `json:"count"`
	UseTime      int64  `json:"use_time"`
	LastActivity int64  `json:"last_activity"`
}

// channelStatusPolicyMarker matches per-attempt routing metadata. The log's
// model_name can be a billing identity, so status metrics use attempt_model even
// when a request never retried.
const (
	channelStatusPolicyMarker      = `%"attempt_model"%`
	channelStatusLegacyRetryMarker = `%"action":"retry"%`
)

// channelStatusDaySeconds is the width of the daily bucket the status page
// reports. It matches the aggregation expression used by the grouped query.
const channelStatusDaySeconds = 86400

// channelStatusHourSeconds is the width of the hourly bucket used for the
// current day, where a 30-day history alone would hide the last few hours.
const channelStatusHourSeconds = 3600

// channelStatusPolicyRecord is the subset of a log's `other` JSON that carries
// the per-attempt routing record.
type channelStatusPolicyRecord struct {
	AdminInfo struct {
		RequestPolicy []struct {
			Attempt      int    `json:"attempt"`
			ChannelID    int    `json:"channel_id"`
			AttemptModel string `json:"attempt_model"`
			ElapsedMS    int64  `json:"elapsed_ms"`
			Decision     struct {
				Action string `json:"action"`
			} `json:"decision"`
		} `json:"request_policy"`
	} `json:"admin_info"`
}

// channelStatusAttempt is one upstream attempt of a request that retried: the
// channel and model that actually ran, that attempt's own outcome and elapsed
// time, and the log row the record was read from.
type channelStatusAttempt struct {
	ChannelID int
	ModelName string
	// Success stays nil when the record never stated the attempt's outcome, so
	// the caller can fall back to the log row the attempt belongs to.
	Success  *bool
	UseTime  int64
	LoggedAt int64
}

// parseChannelStatusAttempts replays the request policy events of one log row
// into its ordered attempts. A fallback request stores its whole attempt chain
// on the row, so the row's single model/type pair only describes the final
// outcome and cannot be used for channel or model statistics.
func parseChannelStatusAttempts(log *Log) []channelStatusAttempt {
	if log == nil || log.Other == "" {
		return nil
	}
	var record channelStatusPolicyRecord
	if err := common.UnmarshalJsonStr(log.Other, &record); err != nil {
		return nil
	}
	events := record.AdminInfo.RequestPolicy
	if len(events) == 0 {
		return nil
	}

	type attemptState struct {
		startElapsedMS int64
		channelID      int
		modelName      string
		// useTime is set by the attempt's terminal event; zero means the record
		// never stated how long the attempt took.
		useTime int64
		success *bool
	}
	states := make(map[int]*attemptState, 4)
	order := make([]int, 0, 4)
	for _, event := range events {
		state := states[event.Attempt]
		if state == nil {
			state = &attemptState{}
			states[event.Attempt] = state
			order = append(order, event.Attempt)
		}
		switch event.Decision.Action {
		case "attempt":
			// BeginAttempt opens the window the attempt's elapsed time is
			// measured against.
			state.startElapsedMS = event.ElapsedMS
			state.channelID = event.ChannelID
			state.modelName = event.AttemptModel
		case "failure", "success":
			if event.ChannelID != 0 {
				state.channelID = event.ChannelID
			}
			if event.AttemptModel != "" {
				state.modelName = event.AttemptModel
			}
			success := event.Decision.Action == "success"
			state.success = &success
			state.useTime = max(event.ElapsedMS-state.startElapsedMS, 0) / 1000
		}
	}

	slices.Sort(order)
	attempts := make([]channelStatusAttempt, 0, len(order))
	for _, index := range order {
		state := states[index]
		if state.modelName == "" && state.channelID == log.ChannelId {
			// Older policy records did not persist attempt_model. Their final
			// row still identifies the final attempt, so retain that history.
			state.modelName = log.ModelName
		}
		attempts = append(attempts, channelStatusAttempt{
			ChannelID: state.channelID,
			ModelName: state.modelName,
			Success:   state.success,
			UseTime:   state.useTime,
			LoggedAt:  log.CreatedAt,
		})
	}
	return attempts
}

// GetChannelStatusMetrics aggregates the request logs of the monitored window
// into channel+model+day buckets. Requests that retried are replayed attempt by
// attempt, so a fallback success is credited to the model that answered with the
// latency of that attempt, while every failed attempt counts against its own
// channel and model.
func GetChannelStatusMetrics(startTimestamp int64, endTimestamp int64) ([]ChannelStatusMetric, error) {
	return getChannelStatusBucketedMetrics(startTimestamp, endTimestamp, channelStatusDaySeconds)
}

// GetChannelStatusHourlyMetrics aggregates a short window into channel+model
// hourly buckets. The public status strip reports the current day hour by hour,
// where a daily bucket would hide the last few hours of traffic.
func GetChannelStatusHourlyMetrics(startTimestamp int64, endTimestamp int64) ([]ChannelStatusMetric, error) {
	return getChannelStatusBucketedMetrics(startTimestamp, endTimestamp, channelStatusHourSeconds)
}

// getChannelStatusBucketedMetrics aggregates the attempts of the window into
// buckets of bucketSeconds, replaying per-attempt routing metadata when present.
func getChannelStatusBucketedMetrics(startTimestamp int64, endTimestamp int64, bucketSeconds int64) ([]ChannelStatusMetric, error) {
	metrics, err := getChannelStatusGroupedMetrics(startTimestamp, endTimestamp, bucketSeconds)
	if err != nil {
		return nil, err
	}
	policyLogs, err := getChannelStatusPolicyLogs(startTimestamp, endTimestamp)
	if err != nil {
		return nil, err
	}
	if len(policyLogs) == 0 {
		return metrics, nil
	}

	merged := make(map[ChannelStatusMetric]ChannelStatusMetric, len(metrics)+len(policyLogs))
	add := func(metric ChannelStatusMetric) {
		current, exists := merged[metric]
		if !exists {
			merged[metric] = metric
			return
		}
		current.Count += metric.Count
		current.UseTime += metric.UseTime
		current.LastActivity = max(current.LastActivity, metric.LastActivity)
		merged[metric] = current
	}
	for _, metric := range metrics {
		add(metric)
	}

	// Logs with per-attempt routing metadata are replayed, including requests that
	// never retried. A request that did retry writes one row per attempt, and each
	// later row has a more complete chain, so its view replaces earlier attempts.
	attemptsByRequest := make(map[string]map[int]channelStatusAttempt, 16)
	requestOrder := make([]string, 0, 16)
	for _, log := range policyLogs {
		requestKey := log.RequestId
		if requestKey == "" {
			requestKey = fmt.Sprintf("log:%d", log.Id)
		}
		if attemptsByRequest[requestKey] == nil {
			attemptsByRequest[requestKey] = make(map[int]channelStatusAttempt, 4)
			requestOrder = append(requestOrder, requestKey)
		}
		parsed := parseChannelStatusAttempts(log)
		if len(parsed) == 0 {
			// A row whose routing record cannot be read keeps its own single
			// outcome instead of dropping out of the status page.
			add(ChannelStatusMetric{
				ChannelID:    log.ChannelId,
				ModelName:    log.ModelName,
				Day:          log.CreatedAt - log.CreatedAt%bucketSeconds,
				Type:         log.Type,
				Count:        1,
				UseTime:      int64(log.UseTime),
				LastActivity: log.CreatedAt,
			})
			continue
		}
		// The row's own type is the outcome of its last attempt, which is the
		// only attempt a row can describe more reliably than the events do.
		if last := &parsed[len(parsed)-1]; last.Success == nil {
			success := log.Type == LogTypeConsume
			last.Success = &success
			last.UseTime = int64(log.UseTime)
		}
		for index, attempt := range parsed {
			attemptsByRequest[requestKey][index] = attempt
		}
	}

	for _, requestKey := range requestOrder {
		attempts := attemptsByRequest[requestKey]
		indexes := make([]int, 0, len(attempts))
		for index := range attempts {
			indexes = append(indexes, index)
		}
		slices.Sort(indexes)
		for _, index := range indexes {
			attempt := attempts[index]
			// An attempt without a channel or model never reached an upstream,
			// so there is nothing to attribute it to.
			if attempt.ChannelID <= 0 || attempt.ModelName == "" || attempt.Success == nil {
				continue
			}
			metricType := LogTypeError
			if *attempt.Success {
				metricType = LogTypeConsume
			}
			add(ChannelStatusMetric{
				ChannelID:    attempt.ChannelID,
				ModelName:    attempt.ModelName,
				Day:          attempt.LoggedAt - attempt.LoggedAt%bucketSeconds,
				Type:         metricType,
				Count:        1,
				UseTime:      attempt.UseTime,
				LastActivity: attempt.LoggedAt,
			})
		}
	}

	result := make([]ChannelStatusMetric, 0, len(merged))
	for _, metric := range merged {
		result = append(result, metric)
	}
	return result, nil
}

// getChannelStatusGroupedMetrics aggregates rows without routing metadata. New
// relay logs use per-attempt metadata so billing aliases are not mistaken for
// the model routed through the channel.
func getChannelStatusGroupedMetrics(startTimestamp int64, endTimestamp int64, bucketSeconds int64) ([]ChannelStatusMetric, error) {
	var metrics []ChannelStatusMetric
	bucketExpression := "created_at - (created_at % " + strconv.FormatInt(bucketSeconds, 10) + ")"
	err := LOG_DB.Model(&Log{}).
		Select("channel_id, model_name, "+bucketExpression+" as day, type, count(*) as count, COALESCE(sum(use_time), 0) as use_time, max(created_at) as last_activity").
		Where("created_at >= ? AND created_at <= ? AND type IN ? AND channel_id > 0 AND (other IS NULL OR (other NOT LIKE ? AND other NOT LIKE ?))",
			startTimestamp, endTimestamp, []int{LogTypeConsume, LogTypeError}, channelStatusPolicyMarker, channelStatusLegacyRetryMarker).
		Group("channel_id, model_name, " + bucketExpression + ", type").
		Find(&metrics).Error
	return metrics, err
}

// getChannelStatusPolicyLogs loads rows with per-attempt routing metadata, oldest
// first so retry chains can be merged in order and single attempts use their
// routed model instead of the log's billing model.
func getChannelStatusPolicyLogs(startTimestamp int64, endTimestamp int64) ([]*Log, error) {
	var logs []*Log
	err := LOG_DB.Model(&Log{}).
		Select("id, request_id, type, channel_id, model_name, use_time, created_at, other").
		Where("created_at >= ? AND created_at <= ? AND type IN ? AND channel_id > 0 AND (other LIKE ? OR other LIKE ?)",
			startTimestamp, endTimestamp, []int{LogTypeConsume, LogTypeError}, channelStatusPolicyMarker, channelStatusLegacyRetryMarker).
		Order("created_at asc, id asc").
		Find(&logs).Error
	return logs, err
}

// GetHistoricalChannelModels lists the models that produced logs on the given
// channels since startTimestamp. The window matches the status page history so
// a model shown as removed can always be restored.
func GetHistoricalChannelModels(channelIDs []int, startTimestamp int64) (map[int]map[string]struct{}, error) {
	modelsByChannel := make(map[int]map[string]struct{})
	if len(channelIDs) == 0 {
		return modelsByChannel, nil
	}

	metrics, err := GetChannelStatusMetrics(startTimestamp, common.GetTimestamp())
	if err != nil {
		return nil, err
	}
	channelSet := make(map[int]struct{}, len(channelIDs))
	for _, channelID := range channelIDs {
		channelSet[channelID] = struct{}{}
	}
	for _, metric := range metrics {
		if _, ok := channelSet[metric.ChannelID]; !ok || metric.ModelName == "" {
			continue
		}
		if modelsByChannel[metric.ChannelID] == nil {
			modelsByChannel[metric.ChannelID] = make(map[string]struct{})
		}
		modelsByChannel[metric.ChannelID][metric.ModelName] = struct{}{}
	}
	return modelsByChannel, nil
}

// HasHistoricalChannelModel reports whether the channel produced any log for
// the model since startTimestamp, which is the precondition for restoring a
// removed model from the channel status page.
func HasHistoricalChannelModel(channelID int, modelName string, startTimestamp int64) (bool, error) {
	modelsByChannel, err := GetHistoricalChannelModels([]int{channelID}, startTimestamp)
	if err != nil {
		return false, err
	}
	_, exists := modelsByChannel[channelID][modelName]
	return exists, nil
}

// don't use iota, avoid change log type value
const (
	LogTypeUnknown = 0
	LogTypeTopup   = 1
	LogTypeConsume = 2
	LogTypeManage  = 3
	LogTypeSystem  = 4
	LogTypeError   = 5
	LogTypeRefund  = 6
	LogTypeLogin   = 7
)

func ensureLogRequestId(log *Log) {
	if log != nil && log.RequestId == "" {
		log.RequestId = common.NewRequestId()
	}
}

func createLog(log *Log) error {
	ensureLogRequestId(log)
	return LOG_DB.Create(log).Error
}

func clickHouseLogOrder(prefix string) string {
	return prefix + "created_at desc, " + prefix + "request_id desc"
}

func assignDisplayLogIds(logs []*Log, startIdx int) {
	for i := range logs {
		logs[i].Id = startIdx + i + 1
	}
}

func formatUserLogs(logs []*Log, startIdx int) {
	for i := range logs {
		logs[i].ChannelName = ""
		logs[i].Other = formatLogOtherJSON(logs[i].Other, logOtherVisibilityUser)
	}
	assignDisplayLogIds(logs, startIdx)
}

// FormatAdminLogs removes root-only diagnostics while retaining operational
// admin_info. Root callers must not pass their results through this formatter.
func FormatAdminLogs(logs []*Log) {
	for i := range logs {
		logs[i].Other = formatLogOtherJSON(logs[i].Other, logOtherVisibilityAdmin)
	}
}

// FormatRootLogs normalizes legacy metadata into the current scoped shape
// without removing root-only diagnostics.
func FormatRootLogs(logs []*Log) {
	for i := range logs {
		logs[i].Other = formatLogOtherJSON(logs[i].Other, logOtherVisibilityRoot)
	}
}

func GetLogByTokenId(tokenId int) (logs []*Log, err error) {
	order := "id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("")
	}
	err = LOG_DB.Model(&Log{}).Where("token_id = ?", tokenId).Order(order).Limit(common.MaxRecentItems).Find(&logs).Error
	formatUserLogs(logs, 0)
	return logs, err
}

func RecordLog(userId int, logType int, content *common.Message) {
	if logType == LogTypeConsume && !common.LogConsumeEnabled {
		return
	}
	username, _ := GetUsernameById(userId, false)
	other := NewLogOther()
	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      logType,
		Content:   other.setContent([]*common.Message{content}),
		Other:     other.JSONString(),
	}
	err := createLog(log)
	if err != nil {
		common.SysLog(common.LogText("failed to record log: %s", err.Error()))
	}
}

// RecordLogWithAdminInfo stores operator metadata under other.admin_info and
// an optional, user-visible operation descriptor under other.op for localization.
func RecordLogWithAdminInfo(userId int, logType int, content string, adminInfo *AuditAdminInfo, operation *AuditOperation, request ...*gin.Context) {
	if logType == LogTypeConsume && !common.LogConsumeEnabled {
		return
	}
	username, _ := GetUsernameById(userId, false)
	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      logType,
		Content:   content,
	}
	if logType == LogTypeManage {
		var c *gin.Context
		if len(request) > 0 {
			c = request[0]
		}
		actorRole := 0
		if c != nil {
			actorRole = c.GetInt("role")
		}
		RecordAuditLog(c, AuditLog{UserId: userId, Username: username, ActorRole: actorRole, Category: AuditCategoryOperation, Content: content, Other: AuditOther{AdminInfo: adminInfo, Op: operation}, Success: true})
		return
	}
	if len(request) > 0 && request[0] != nil {
		log.RequestId = request[0].GetString(common.RequestIdKey)
	}
	if adminInfo != nil || operation != nil {
		data, err := common.Marshal(AuditOther{AdminInfo: adminInfo, Op: operation})
		if err != nil {
			common.SysError(common.LogText("failed to encode log admin info: %s", err.Error()))
			return
		}
		log.Other = string(data)
	}
	if err := createLog(log); err != nil {
		common.SysLog(common.LogText("failed to record log: %s", err.Error()))
	}
}

// RecordLoginLog writes new login events to the independent audit table.
// username 由调用方传入（登录流程已持有用户对象），避免额外的数据库查询。
// content 为英文兜底文本（用于导出）；action+params 供前端本地化渲染。
// other 包含 login_method、user_agent 等结构化信息。
func RecordLoginLog(userId, actorRole int, username string, content string, ip string, action string, params map[string]any, other AuditOther, request ...*gin.Context) {
	other.Op = &AuditOperation{Action: action, Params: params}
	var c *gin.Context
	if len(request) > 0 {
		c = request[0]
	}
	RecordAuditLog(c, AuditLog{UserId: userId, Username: username, ActorRole: actorRole, Category: AuditCategoryLogin, Action: action, Content: content, Ip: ip, Other: other, Success: true})
}

// RecordOperationAuditLog writes new operation/security events to the audit table.
// logUserId 为日志归属者，管理审计日志应归属实际操作者；目标资源/用户放入
// action params。username 内部按 logUserId 查询。content 为英文兜底文本（供导出使用）。
// action+params 写入 Other.op，供前端本地化渲染（普通用户可见，不含敏感信息）。
// adminInfo 存放操作者身份（写入 Other.admin_info，普通用户查询时剥离）；
// auditInfo 存放路由/方法/结果等中间件兜底信息（写入 Other.audit_info，普通用户查询时剥离）。
func RecordOperationAuditLog(logUserId, actorRole int, content string, ip string, action string, params map[string]any, adminInfo *AuditAdminInfo, auditInfo *AuditRequestInfo, request ...*gin.Context) {
	username, _ := GetUsernameById(logUserId, false)
	other := AuditOther{
		Op:        &AuditOperation{Action: action, Params: params},
		AdminInfo: adminInfo,
		AuditInfo: auditInfo,
	}
	var c *gin.Context
	if len(request) > 0 {
		c = request[0]
	}
	category := AuditCategoryOperation
	if adminInfo == nil {
		category = AuditCategorySecurity
	}
	status, success := 200, true
	if auditInfo != nil {
		status = auditInfo.Status
		success = auditInfo.Success
	}
	RecordAuditLog(c, AuditLog{UserId: logUserId, Username: username, ActorRole: actorRole, Category: category, Action: action, Content: content, Ip: ip, Status: status, Success: success, Other: other})
}

func RecordTopupLog(userId int, content *common.Message, callerIp string, paymentMethod string, callbackPaymentMethod string) {
	username, _ := GetUsernameById(userId, false)
	other := NewLogOther()
	other.MergeAdmin(map[string]any{
		"server_ip":               common.GetIp(),
		"node_name":               common.NodeName,
		"caller_ip":               callerIp,
		"payment_method":          paymentMethod,
		"callback_payment_method": callbackPaymentMethod,
		"version":                 common.Version,
	})
	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      LogTypeTopup,
		Content:   other.setContent([]*common.Message{content}),
		Ip:        callerIp,
		Other:     other.JSONString(),
	}
	err := createLog(log)
	if err != nil {
		common.SysLog(common.LogText("failed to record topup log: %s", err.Error()))
	}
}

// shouldRecordLogIP reports whether request and error logs keep the client IP.
// An administrator-forced setting overrides each user's privacy preference.
func shouldRecordLogIP(userId int) bool {
	if operation_setting.GetLogSetting().ForceRecordIP {
		return true
	}
	settingMap, err := GetUserSetting(userId, false)
	return err == nil && settingMap.RecordIpLog
}

func RecordErrorLog(c *gin.Context, userId int, channelId int, modelName string, tokenName string, content string, tokenId int, useTimeSeconds int,
	isStream bool, group string, other *LogOther) {
	logger.LogInfo(c, common.LogText("record error log: userId=%d, channelId=%d, modelName=%s, tokenName=%s, content=%s", userId, channelId, modelName, tokenName, common.LocalLogPreview(content)))
	username := c.GetString("username")
	requestId := c.GetString(common.RequestIdKey)
	upstreamRequestId := c.GetString(common.UpstreamRequestIdKey)
	otherStr := other.JSONString()
	// 判断是否需要记录 IP
	needRecordIp := shouldRecordLogIP(userId)
	log := &Log{
		UserId:           userId,
		Username:         username,
		CreatedAt:        common.GetTimestamp(),
		Type:             LogTypeError,
		Content:          content,
		PromptTokens:     0,
		CompletionTokens: 0,
		TokenName:        tokenName,
		ModelName:        modelName,
		Quota:            0,
		ChannelId:        channelId,
		TokenId:          tokenId,
		UseTime:          useTimeSeconds,
		IsStream:         isStream,
		Group:            group,
		Ip: func() string {
			if needRecordIp {
				return c.ClientIP()
			}
			return ""
		}(),
		RequestId:         requestId,
		UpstreamRequestId: upstreamRequestId,
		Other:             otherStr,
	}
	err := createLog(log)
	if err != nil {
		logger.LogError(c, common.LogText("failed to record log: %s", err.Error()))
	}
}

type RecordConsumeLogParams struct {
	ChannelId        int               `json:"channel_id"`
	PromptTokens     int               `json:"prompt_tokens"`
	CompletionTokens int               `json:"completion_tokens"`
	ModelName        string            `json:"model_name"`
	TokenName        string            `json:"token_name"`
	Quota            int               `json:"quota"`
	Content          []*common.Message `json:"content"`
	TokenId          int               `json:"token_id"`
	UseTimeSeconds   int               `json:"use_time_seconds"`
	IsStream         bool              `json:"is_stream"`
	Group            string            `json:"group"`
	Other            *LogOther         `json:"other"`
}

func RecordCachedConsumeLog(c *gin.Context, userID int, modelName string, source *RequestCapture) {
	if c == nil || source == nil || !common.LogConsumeEnabled {
		return
	}
	other := NewLogOther()
	other.SetPublic("cache_hit", true)
	other.SetPublic("cache_source_capture_id", source.Id)
	other.SetPublic("cache_source_request_id", source.RequestId)
	RecordConsumeLog(c, userID, RecordConsumeLogParams{
		ChannelId:        source.ChannelId,
		PromptTokens:     0,
		CompletionTokens: 0,
		ModelName:        modelName,
		TokenName:        c.GetString("token_name"),
		Quota:            0,
		Content:          []*common.Message{common.NewMessage("Response reused from cache", nil)},
		TokenId:          common.GetContextKeyInt(c, constant.ContextKeyTokenId),
		UseTimeSeconds:   0,
		IsStream:         common.GetContextKeyBool(c, constant.ContextKeyIsStream),
		Group:            common.GetContextKeyString(c, constant.ContextKeyUsingGroup),
		Other:            other,
	})
}

func RecordConsumeLog(c *gin.Context, userId int, params RecordConsumeLogParams) {
	// Request plugin report hooks read what the request settled, whether or
	// not consume logs are kept.
	common.SetContextKey(c, constant.ContextKeyConsumeLog, &params)
	if !common.LogConsumeEnabled {
		return
	}
	logger.LogInfo(c, common.LogText("record consume log: userId=%d, params=%s", userId, common.GetJsonString(params)))
	username := c.GetString("username")
	requestId := c.GetString(common.RequestIdKey)
	upstreamRequestId := c.GetString(common.UpstreamRequestIdKey)
	createdAt := common.GetTimestamp()
	other := params.Other
	content := other.setContent(params.Content)
	otherStr := other.JSONString()
	// 判断是否需要记录 IP
	needRecordIp := shouldRecordLogIP(userId)
	log := &Log{
		UserId:           userId,
		Username:         username,
		CreatedAt:        createdAt,
		Type:             LogTypeConsume,
		Content:          content,
		PromptTokens:     params.PromptTokens,
		CompletionTokens: params.CompletionTokens,
		TokenName:        params.TokenName,
		ModelName:        params.ModelName,
		Quota:            params.Quota,
		ChannelId:        params.ChannelId,
		TokenId:          params.TokenId,
		UseTime:          params.UseTimeSeconds,
		IsStream:         params.IsStream,
		Group:            params.Group,
		Ip: func() string {
			if needRecordIp {
				return c.ClientIP()
			}
			return ""
		}(),
		RequestId:         requestId,
		UpstreamRequestId: upstreamRequestId,
		Other:             otherStr,
	}
	err := createLog(log)
	if err != nil {
		logger.LogError(c, common.LogText("failed to record log: %s", err.Error()))
	}
	if common.DataExportEnabled {
		var cacheReadTokens, cacheCreationTokens int
		if other != nil {
			cacheReadTokens, _ = other.public["cache_tokens"].(int)
			// The settlement path already normalizes the cache creation total.
			// Do not add the 5m/1h breakdown again or infer tokens from prices.
			cacheCreationTokens, _ = other.public["cache_write_tokens"].(int)
		}
		LogQuotaData(QuotaDataLogParams{
			UserID:              userId,
			Username:            username,
			ModelName:           params.ModelName,
			Quota:               params.Quota,
			CreatedAt:           createdAt,
			TokenUsed:           params.PromptTokens + params.CompletionTokens,
			CacheReadTokens:     int64(cacheReadTokens),
			CacheCreationTokens: int64(cacheCreationTokens),
			UseGroup:            params.Group,
			TokenID:             params.TokenId,
			ChannelID:           params.ChannelId,
			NodeName:            common.NodeName,
		})
	}
}

type RecordTaskBillingLogParams struct {
	UserId    int
	LogType   int
	Content   []*common.Message
	ChannelId int
	ModelName string
	Quota     int
	TokenId   int
	Group     string
	Other     *LogOther
	NodeName  string // 任务发起节点；为空时回退当前节点
}

func RecordTaskBillingLog(params RecordTaskBillingLogParams) {
	if params.LogType == LogTypeConsume && !common.LogConsumeEnabled {
		return
	}
	username, _ := GetUsernameById(params.UserId, false)
	tokenName := ""
	if params.TokenId > 0 {
		if token, err := GetTokenById(params.TokenId); err == nil {
			tokenName = token.Name
		}
	}
	createdAt := common.GetTimestamp()
	other := params.Other
	log := &Log{
		UserId:    params.UserId,
		Username:  username,
		CreatedAt: createdAt,
		Type:      params.LogType,
		Content:   other.setContent(params.Content),
		TokenName: tokenName,
		ModelName: params.ModelName,
		Quota:     params.Quota,
		ChannelId: params.ChannelId,
		TokenId:   params.TokenId,
		Group:     params.Group,
		Other:     other.JSONString(),
	}
	err := createLog(log)
	if err != nil {
		common.SysLog(common.LogText("failed to record task billing log: %s", err.Error()))
	}
	if params.LogType == LogTypeConsume && common.DataExportEnabled {
		nodeName := params.NodeName
		if nodeName == "" {
			nodeName = common.NodeName
		}
		LogQuotaData(QuotaDataLogParams{
			UserID:    params.UserId,
			Username:  username,
			ModelName: params.ModelName,
			Quota:     params.Quota,
			CreatedAt: createdAt,
			UseGroup:  params.Group,
			TokenID:   params.TokenId,
			ChannelID: params.ChannelId,
			NodeName:  nodeName,
		})
	}
}

// LogFilter is the usage-log search shared by the log list and the log export.
// Username and Channel are administrator filters.
type LogFilter struct {
	Type              int
	StartTimestamp    int64
	EndTimestamp      int64
	ModelName         string
	Username          string
	TokenName         string
	Channel           int
	Group             string
	RequestId         string
	UpstreamRequestId string
}

func (f LogFilter) apply(tx *gorm.DB) (*gorm.DB, error) {
	var err error
	if f.Type != LogTypeUnknown {
		tx = tx.Where("logs.type = ?", f.Type)
	}
	if tx, err = applyExplicitLogTextFilter(tx, "logs.model_name", f.ModelName); err != nil {
		return nil, err
	}
	if tx, err = applyExplicitLogTextFilter(tx, "logs.username", f.Username); err != nil {
		return nil, err
	}
	if f.TokenName != "" {
		tx = tx.Where("logs.token_name = ?", f.TokenName)
	}
	if f.RequestId != "" {
		tx = tx.Where("logs.request_id = ?", f.RequestId)
	}
	if f.UpstreamRequestId != "" {
		tx = tx.Where("logs.upstream_request_id = ?", f.UpstreamRequestId)
	}
	if f.StartTimestamp != 0 {
		tx = tx.Where("logs.created_at >= ?", f.StartTimestamp)
	}
	if f.EndTimestamp != 0 {
		tx = tx.Where("logs.created_at <= ?", f.EndTimestamp)
	}
	if f.Channel != 0 {
		tx = tx.Where("logs.channel_id = ?", f.Channel)
	}
	if f.Group != "" {
		tx = tx.Where("logs."+logGroupCol+" = ?", f.Group)
	}
	return tx, nil
}

func GetAllLogs(filter LogFilter, startIdx int, num int) (logs []*Log, total int64, err error) {
	tx, err := filter.apply(LOG_DB)
	if err != nil {
		return nil, 0, err
	}
	err = tx.Model(&Log{}).Count(&total).Error
	if err != nil {
		return nil, 0, err
	}
	order := "logs.created_at desc, logs.id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("logs.")
	}
	err = tx.Order(order).Limit(num).Offset(startIdx).Find(&logs).Error
	if err != nil {
		return nil, 0, err
	}
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		assignDisplayLogIds(logs, startIdx)
	}

	channelIds := types.NewSet[int]()
	for _, log := range logs {
		if log.ChannelId != 0 {
			channelIds.Add(log.ChannelId)
		}
	}

	if channelIds.Len() > 0 {
		var channels []struct {
			Id   int    `gorm:"column:id"`
			Name string `gorm:"column:name"`
		}
		if common.MemoryCacheEnabled {
			// Cache get channel
			for _, channelId := range channelIds.Items() {
				if cacheChannel, err := CacheGetChannel(channelId); err == nil {
					channels = append(channels, struct {
						Id   int    `gorm:"column:id"`
						Name string `gorm:"column:name"`
					}{
						Id:   channelId,
						Name: cacheChannel.Name,
					})
				}
			}
		} else {
			// Bulk query channels from DB
			if err = DB.Table("channels").Select("id, name").Where("id IN ?", channelIds.Items()).Find(&channels).Error; err != nil {
				return logs, total, err
			}
		}
		channelMap := make(map[int]string, len(channels))
		for _, channel := range channels {
			channelMap[channel.Id] = channel.Name
		}
		for i := range logs {
			logs[i].ChannelName = channelMap[logs[i].ChannelId]
		}
	}

	return logs, total, err
}

const logSearchCountLimit = 10000

func GetUserLogs(userId int, filter LogFilter, startIdx int, num int) (logs []*Log, total int64, err error) {
	tx, err := filter.apply(LOG_DB.Where("logs.user_id = ?", userId))
	if err != nil {
		return nil, 0, err
	}
	err = tx.Model(&Log{}).Limit(logSearchCountLimit).Count(&total).Error
	if err != nil {
		common.SysError(common.LogText("failed to count user logs: %s", err.Error()))
		return nil, 0, common.NewMessage("Failed to query logs")
	}
	order := "logs.id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("logs.")
	}
	err = tx.Order(order).Limit(num).Offset(startIdx).Find(&logs).Error
	if err != nil {
		common.SysError(common.LogText("failed to search user logs: %s", err.Error()))
		return nil, 0, common.NewMessage("Failed to query logs")
	}

	formatUserLogs(logs, startIdx)
	return logs, total, err
}

// StreamAllLogs calls fn with each log matching filter, newest first, as an
// administrator with role sees it. Rows are read one at a time, so an export
// never holds the whole result in memory.
func StreamAllLogs(ctx context.Context, filter LogFilter, role int, fn func(*Log) error) error {
	tx, err := filter.apply(LOG_DB.WithContext(ctx))
	if err != nil {
		return err
	}
	visibility := logOtherVisibilityAdmin
	if role >= common.RoleRootUser {
		visibility = logOtherVisibilityRoot
	}
	channelNames := make(map[int]string)
	return streamLogBatches(tx, "logs.created_at desc, logs.id desc", 100, func(logs []*Log) error {
		requestIDs := make([]string, 0, len(logs))
		seenRequestIDs := make(map[string]struct{}, len(logs))
		for _, log := range logs {
			if log.RequestId == "" {
				continue
			}
			if _, seen := seenRequestIDs[log.RequestId]; seen {
				continue
			}
			seenRequestIDs[log.RequestId] = struct{}{}
			requestIDs = append(requestIDs, log.RequestId)
		}
		capturesByRequestID := make(map[string][]*RequestCapture, len(requestIDs))
		if len(requestIDs) > 0 {
			var captures []*RequestCapture
			if err := LOG_DB.WithContext(ctx).Where("request_id IN ?", requestIDs).Order("created_at asc, id asc").Find(&captures).Error; err != nil {
				return err
			}
			if err := hydrateRequestCaptureBodies(captures); err != nil {
				return err
			}
			for _, capture := range captures {
				capturesByRequestID[capture.RequestId] = append(capturesByRequestID[capture.RequestId], capture)
			}
			for _, attempts := range capturesByRequestID {
				CollapseRequestCaptureBodies(attempts)
			}
		}
		for _, log := range logs {
			if log.ChannelId != 0 {
				name, ok := channelNames[log.ChannelId]
				if !ok {
					if channel, err := CacheGetChannel(log.ChannelId); err == nil {
						name = channel.Name
					}
					channelNames[log.ChannelId] = name
				}
				log.ChannelName = name
			}
			log.RequestCaptures = capturesByRequestID[log.RequestId]
			log.Other = formatLogOtherJSON(log.Other, visibility)
			if err := fn(log); err != nil {
				return err
			}
		}
		return nil
	})
}

// StreamUserLogs is StreamAllLogs for one user's own logs, shaped like the
// user log list.
func StreamUserLogs(ctx context.Context, userId int, filter LogFilter, fn func(*Log) error) error {
	tx, err := filter.apply(LOG_DB.WithContext(ctx).Where("logs.user_id = ?", userId))
	if err != nil {
		return err
	}
	count := 0
	return streamLogs(tx, "logs.id desc", func(log *Log) error {
		count++
		log.Id = count
		log.ChannelName = ""
		log.Other = formatLogOtherJSON(log.Other, logOtherVisibilityUser)
		return fn(log)
	})
}

func streamLogBatches(tx *gorm.DB, order string, batchSize int, fn func([]*Log) error) error {
	if batchSize <= 0 {
		batchSize = 100
	}
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("logs.")
	}
	for offset := 0; ; offset += batchSize {
		var logs []*Log
		if err := tx.Model(&Log{}).Order(order).Limit(batchSize).Offset(offset).Find(&logs).Error; err != nil {
			return err
		}
		if len(logs) == 0 {
			return nil
		}
		if err := fn(logs); err != nil {
			return err
		}
		if len(logs) < batchSize {
			return nil
		}
	}
}

func streamLogs(tx *gorm.DB, order string, fn func(*Log) error) error {
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("logs.")
	}
	rows, err := tx.Model(&Log{}).Order(order).Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var log Log
		if err := LOG_DB.ScanRows(rows, &log); err != nil {
			return err
		}
		if err := fn(&log); err != nil {
			return err
		}
	}
	return rows.Err()
}

type Stat struct {
	Quota int `json:"quota"`
	Rpm   int `json:"rpm"`
	Tpm   int `json:"tpm"`
}

type PublicRuntimeStats struct {
	Requests        int64
	Tokens          int64
	SuccessRequests int64
}

// GetPublicRuntimeStats groups consume and error logs by gateway request ID.
// A request is successful when any attempt has a consume log, which preserves
// the final outcome after upstream fallback instead of counting each attempt.
func GetPublicRuntimeStats() (PublicRuntimeStats, error) {
	stats := PublicRuntimeStats{}
	requestResults := make(map[string]bool)

	rows, err := LOG_DB.Model(&Log{}).
		Select("id, request_id, type, prompt_tokens, completion_tokens").
		Where("type IN ?", []int{LogTypeConsume, LogTypeError}).
		Rows()
	if err != nil {
		return stats, err
	}
	defer rows.Close()

	for rows.Next() {
		var log Log
		if err := LOG_DB.ScanRows(rows, &log); err != nil {
			return stats, err
		}
		requestID := log.RequestId
		if requestID == "" {
			requestID = fmt.Sprintf("log:%d", log.Id)
		}
		if _, exists := requestResults[requestID]; !exists {
			requestResults[requestID] = false
		}
		if log.Type == LogTypeConsume {
			requestResults[requestID] = true
			stats.Tokens += int64(log.PromptTokens) + int64(log.CompletionTokens)
		}
	}
	if err := rows.Err(); err != nil {
		return stats, err
	}

	stats.Requests = int64(len(requestResults))
	for _, successful := range requestResults {
		if successful {
			stats.SuccessRequests++
		}
	}
	return stats, nil
}

type PublicUsageTrendPoint struct {
	Date             string   `json:"date"`
	CumulativeTokens int64    `json:"cumulative_tokens"`
	SuccessRate      *float64 `json:"success_rate"`
}

// GetPublicUsageTrend returns 14 UTC dates including today. Token totals include
// all retained consume logs up to the end of each date (or now for today).
// Request success rates count each gateway request once on its outcome day.
func GetPublicUsageTrend(ctx context.Context, now time.Time) ([]PublicUsageTrendPoint, error) {
	const days = 14
	const day = 24 * time.Hour
	start := now.UTC().Truncate(day).Add(-(days - 1) * day)
	startTimestamp := start.Unix()
	logs := LOG_DB.WithContext(ctx).Model(&Log{})

	// Aggregate older usage in the database; only recent request IDs are needed
	// for the per-day success rates.
	var cumulativeTokens int64
	if err := logs.Session(&gorm.Session{}).
		Select("COALESCE(SUM(prompt_tokens), 0) + COALESCE(SUM(completion_tokens), 0)").
		Where("created_at < ? AND type = ?", startTimestamp, LogTypeConsume).
		Row().Scan(&cumulativeTokens); err != nil {
		return nil, err
	}

	rows, err := logs.
		Select("created_at, request_id, type, COALESCE(prompt_tokens, 0), COALESCE(completion_tokens, 0)").
		Where("created_at >= ? AND created_at <= ? AND type IN ?", startTimestamp, now.Unix(), []int{LogTypeConsume, LogTypeError}).
		Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var buckets [days]PublicRuntimeStats
	type outcome struct {
		day     int
		success bool
	}
	outcomes := make(map[string]outcome)
	for rows.Next() {
		var createdAt, promptTokens, completionTokens int64
		var requestID sql.NullString
		var logType int
		if err := rows.Scan(&createdAt, &requestID, &logType, &promptTokens, &completionTokens); err != nil {
			return nil, err
		}

		dayIndex := int((createdAt - startTimestamp) / int64(day/time.Second))
		bucket := &buckets[dayIndex]
		success := logType == LogTypeConsume
		if success {
			bucket.Tokens += promptTokens + completionTokens
		}
		if requestID.String == "" {
			bucket.Requests++
			if success {
				bucket.SuccessRequests++
			}
			continue
		}

		previous, exists := outcomes[requestID.String]
		if !exists || (success && !previous.success) || (success == previous.success && dayIndex > previous.day) {
			outcomes[requestID.String] = outcome{day: dayIndex, success: success}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for _, result := range outcomes {
		bucket := &buckets[result.day]
		bucket.Requests++
		if result.success {
			bucket.SuccessRequests++
		}
	}

	points := make([]PublicUsageTrendPoint, days)
	for i := range points {
		bucket := buckets[i]
		cumulativeTokens += bucket.Tokens
		points[i] = PublicUsageTrendPoint{
			Date:             start.Add(time.Duration(i) * day).Format(time.DateOnly),
			CumulativeTokens: cumulativeTokens,
		}
		if bucket.Requests > 0 {
			points[i].SuccessRate = new(float64(bucket.SuccessRequests) / float64(bucket.Requests) * 100)
		}
	}
	return points, nil
}

func SumUsedQuota(logType int, startTimestamp int64, endTimestamp int64, modelName string, username string, tokenName string, channel int, group string) (stat Stat, err error) {
	tx := LOG_DB.Table("logs").Select("COALESCE(sum(quota), 0) quota")

	// 为rpm和tpm创建单独的查询
	rpmTpmQuery := LOG_DB.Table("logs").Select("count(*) rpm, COALESCE(sum(prompt_tokens), 0) + COALESCE(sum(completion_tokens), 0) tpm")

	if tx, err = applyExplicitLogTextFilter(tx, "username", username); err != nil {
		return stat, err
	}
	if rpmTpmQuery, err = applyExplicitLogTextFilter(rpmTpmQuery, "username", username); err != nil {
		return stat, err
	}
	if tokenName != "" {
		tx = tx.Where("token_name = ?", tokenName)
		rpmTpmQuery = rpmTpmQuery.Where("token_name = ?", tokenName)
	}
	if startTimestamp != 0 {
		tx = tx.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("created_at <= ?", endTimestamp)
	}
	if tx, err = applyExplicitLogTextFilter(tx, "model_name", modelName); err != nil {
		return stat, err
	}
	if rpmTpmQuery, err = applyExplicitLogTextFilter(rpmTpmQuery, "model_name", modelName); err != nil {
		return stat, err
	}
	if channel != 0 {
		tx = tx.Where("channel_id = ?", channel)
		rpmTpmQuery = rpmTpmQuery.Where("channel_id = ?", channel)
	}
	if group != "" {
		tx = tx.Where(logGroupCol+" = ?", group)
		rpmTpmQuery = rpmTpmQuery.Where(logGroupCol+" = ?", group)
	}

	tx = tx.Where("type = ?", LogTypeConsume)
	rpmTpmQuery = rpmTpmQuery.Where("type = ?", LogTypeConsume)

	// 只统计最近60秒的rpm和tpm
	rpmTpmQuery = rpmTpmQuery.Where("created_at >= ?", time.Now().Add(-60*time.Second).Unix())

	// 执行查询
	if err := tx.Scan(&stat).Error; err != nil {
		common.SysError(common.LogText("failed to query log stat: %s", err.Error()))
		return stat, common.NewMessage("Failed to query statistics")
	}
	var rateStat struct {
		Rpm int
		Tpm int
	}
	if err := rpmTpmQuery.Scan(&rateStat).Error; err != nil {
		common.SysError(common.LogText("failed to query rpm/tpm stat: %s", err.Error()))
		return stat, common.NewMessage("Failed to query statistics")
	}
	stat.Rpm = rateStat.Rpm
	stat.Tpm = rateStat.Tpm

	return stat, nil
}

func SumUsedToken(logType int, startTimestamp int64, endTimestamp int64, modelName string, username string, tokenName string) (token int) {
	tx := LOG_DB.Table("logs").Select("COALESCE(sum(prompt_tokens), 0) + COALESCE(sum(completion_tokens), 0)")
	if username != "" {
		tx = tx.Where("username = ?", username)
	}
	if tokenName != "" {
		tx = tx.Where("token_name = ?", tokenName)
	}
	if startTimestamp != 0 {
		tx = tx.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("created_at <= ?", endTimestamp)
	}
	if modelName != "" {
		tx = tx.Where("model_name = ?", modelName)
	}
	tx.Where("type = ?", LogTypeConsume).Scan(&token)
	return token
}

func oldLogQuery(ctx context.Context, targetTimestamp int64, requestHistory bool) *gorm.DB {
	query := LOG_DB.WithContext(ctx).Model(&Log{}).Where("created_at < ?", targetTimestamp)
	if requestHistory {
		query = query.Where("type IN ?", []int{LogTypeConsume, LogTypeError})
	}
	return query
}

func CountOldLog(ctx context.Context, targetTimestamp int64) (int64, error) {
	return countOldLog(ctx, targetTimestamp, false)
}

func CountOldRequestHistoryLogs(ctx context.Context, targetTimestamp int64) (int64, error) {
	return countOldLog(ctx, targetTimestamp, true)
}

func countOldLog(ctx context.Context, targetTimestamp int64, requestHistory bool) (int64, error) {
	var total int64
	err := oldLogQuery(ctx, targetTimestamp, requestHistory).Count(&total).Error
	return total, err
}

func DeleteOldLogBatch(ctx context.Context, targetTimestamp int64, limit int) (int64, error) {
	return deleteOldLogBatch(ctx, targetTimestamp, limit, false)
}

func DeleteOldRequestHistoryLogBatch(ctx context.Context, targetTimestamp int64, limit int) (int64, error) {
	return deleteOldLogBatch(ctx, targetTimestamp, limit, true)
}

func deleteOldLogBatch(ctx context.Context, targetTimestamp int64, limit int, requestHistory bool) (int64, error) {
	if limit <= 0 {
		limit = 100
	}
	if nil != ctx.Err() {
		return 0, ctx.Err()
	}

	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		// ClickHouse DELETE is a heavy mutation that rewrites data parts, so
		// per-batch mutations would be pathologically slow. Remove all matching
		// rows in a single synchronous mutation regardless of limit; the reported
		// count lets the caller's progress loop complete in one pass.
		total, err := countOldLog(ctx, targetTimestamp, requestHistory)
		if err != nil || total == 0 {
			return 0, err
		}
		statement := "ALTER TABLE logs DELETE WHERE created_at < ?"
		args := []any{targetTimestamp}
		if requestHistory {
			statement += " AND type IN ?"
			args = append(args, []int{LogTypeConsume, LogTypeError})
		}
		if err := LOG_DB.WithContext(ctx).Exec(statement+" SETTINGS mutations_sync = 1", args...).Error; err != nil {
			return 0, err
		}
		return total, nil
	}

	// DELETE LIMIT is not portable. Select IDs first and reapply the cutoff
	// and scope when deleting, including when another worker already ran.
	var ids []int
	if err := oldLogQuery(ctx, targetTimestamp, requestHistory).Order("created_at, id").Limit(min(limit, 500)).Pluck("id", &ids).Error; err != nil || len(ids) == 0 {
		return 0, err
	}
	result := oldLogQuery(ctx, targetTimestamp, requestHistory).Where("id IN ?", ids).Delete(&Log{})
	if nil != result.Error {
		return 0, result.Error
	}
	return result.RowsAffected, nil
}
