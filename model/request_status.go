package model

import (
	"database/sql"
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// GetRequestStatusMetrics buckets logged outcomes of requests sent to a channel.
// The newest row (by timestamp, then log ID) determines the request's outcome and
// bucket. Legacy rows without request IDs each describe a separate sample.
func GetRequestStatusMetrics(startTimestamp, endTimestamp, bucketSeconds int64) ([]ChannelStatusMetric, error) {
	if bucketSeconds <= 0 {
		return nil, errors.New("request status bucket must be positive")
	}

	rows, err := LOG_DB.Model(&Log{}).
		Select("request_id, type, channel_id, COALESCE(use_time, 0), created_at, CASE WHEN type = ? OR other LIKE ? THEN other ELSE '' END", LogTypeError, `%"stream_status"%`).
		Where("created_at >= ? AND created_at <= ? AND type IN ? AND channel_id > 0",
			startTimestamp, endTimestamp, []int{LogTypeConsume, LogTypeError}).
		Order("created_at DESC, id DESC").Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type bucketKey struct {
		channelID int
		day       int64
		typ       int
	}
	seen := make(map[string]struct{})
	buckets := make(map[bucketKey]ChannelStatusMetric)
	for rows.Next() {
		var log Log
		var requestID, other sql.NullString
		if err := rows.Scan(&requestID, &log.Type, &log.ChannelId, &log.UseTime, &log.CreatedAt, &other); err != nil {
			return nil, err
		}
		if requestID.String != "" {
			if _, exists := seen[requestID.String]; exists {
				continue
			}
			seen[requestID.String] = struct{}{}
		}

		outcome := log.Type
		if strings.Contains(other.String, `"stream_status"`) || strings.Contains(other.String, `"request_policy"`) {
			var record struct {
				Stream struct {
					Status         string `json:"status"`
					ResponseStatus string `json:"response_status"`
				} `json:"stream_status"`
				AdminInfo struct {
					Policy []struct {
						Decision struct {
							Action string `json:"action"`
						} `json:"decision"`
					} `json:"request_policy"`
				} `json:"admin_info"`
			}
			if common.UnmarshalJsonStr(other.String, &record) == nil {
				policy := record.AdminInfo.Policy
				if outcome == LogTypeError && len(policy) > 0 && policy[len(policy)-1].Decision.Action == "retry" {
					// An explicit retry has no final sample until a later outcome is logged.
					continue
				}
				stream := record.Stream
				if stream.ResponseStatus == "failed" || stream.Status == "error" {
					outcome = LogTypeError
				}
			}
		}

		key := bucketKey{log.ChannelId, log.CreatedAt - log.CreatedAt%bucketSeconds, outcome}
		metric := buckets[key]
		metric.ChannelID, metric.Day, metric.Type = key.channelID, key.day, key.typ
		metric.Count++
		metric.UseTime += int64(log.UseTime)
		metric.LastActivity = max(metric.LastActivity, log.CreatedAt)
		buckets[key] = metric
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	metrics := make([]ChannelStatusMetric, 0, len(buckets))
	for _, metric := range buckets {
		metrics = append(metrics, metric)
	}
	return metrics, nil
}
