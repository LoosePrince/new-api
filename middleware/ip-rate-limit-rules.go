package middleware

import (
	"fmt"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/setting/ip_rate_limit_setting"

	"github.com/gin-gonic/gin"
)

// Request surfaces the per-IP rules can be scoped to.
const (
	RateLimitScopeRelay = ip_rate_limit_setting.ScopeRelay
	RateLimitScopeAPI   = ip_rate_limit_setting.ScopeAPI
	RateLimitScopeWeb   = ip_rate_limit_setting.ScopeWeb
)

// IPRateLimitRules enforces the administrator's per-IP rate limit rules for
// one request surface (relay, api or web). Every enabled rule that matches the
// request must pass; each rule counts its own fixed window per client IP, so
// several windows can apply at once. Requests of an authenticated token use
// the token's user group for group-scoped rules; anonymous requests match only
// rules without a group filter.
func IPRateLimitRules(scope string) func(c *gin.Context) {
	return func(c *gin.Context) {
		rules := ip_rate_limit_setting.ApplicableRules(scope, true)
		if len(rules) == 0 {
			c.Next()
			return
		}
		path := c.Request.URL.Path
		group := common.GetContextKeyString(c, constant.ContextKeyTokenGroup)
		if group == "" {
			group = common.GetContextKeyString(c, constant.ContextKeyUserGroup)
		}
		clientIP := c.ClientIP()

		// Count against every matching rule even after one rejects, so the
		// other windows stay accurate; the strictest rejection is reported.
		var rejected *ip_rate_limit_setting.Rule
		var retryAfter int64
		for i := range rules {
			rule := rules[i]
			if rule.Count <= 0 || !rule.AppliesTo(path, group) {
				continue
			}
			ttl, allowed, err := takeIPRateLimitRule(c, rule, clientIP)
			if err != nil {
				if requestCanceledByClient(c, err) {
					c.AbortWithStatus(statusClientClosedRequest)
					return
				}
				logger.LogError(c.Request.Context(), common.LogText("ip rate limit rule %d (%s) failed: %v", rule.ID, rule.Name, err))
				c.Status(http.StatusInternalServerError)
				c.Abort()
				return
			}
			if !allowed {
				if rejected == nil || ttl > retryAfter {
					rejected, retryAfter = &rules[i], ttl
				}
			}
		}
		if rejected == nil {
			c.Next()
			return
		}

		c.Header("Retry-After", fmt.Sprint(retryAfter))
		c.JSON(http.StatusTooManyRequests, gin.H{
			"error": gin.H{
				"message": i18n.T(c, i18n.MsgIPRateLimitReached, map[string]any{
					"Rule": rejected.Name, "Max": rejected.Count, "Seconds": rejected.WindowSeconds,
				}),
				"type": "rate_limit_error",
				"code": "rate_limit_exceeded",
			},
		})
		c.Abort()
	}
}

// takeIPRateLimitRule counts one request against a rule. It returns the
// current window's remaining seconds and whether the request is allowed.
func takeIPRateLimitRule(c *gin.Context, rule ip_rate_limit_setting.Rule, clientIP string) (int64, bool, error) {
	window := int64(rule.WindowSeconds)
	if common.RedisEnabled && common.RDB != nil {
		key := fmt.Sprintf("%s:rule:%d:%s", redisRateLimitNamespace, rule.ID, clientIP)
		allowed, _, ttl, err := redisFixedWindowTake(c.Request.Context(), key, rule.Count, window)
		if err != nil {
			return 0, false, err
		}
		if !allowed {
			return ttl, false, nil
		}
		return 0, true, nil
	}
	inMemoryRateLimiter.Init(common.RateLimitKeyExpirationDuration)
	key := fmt.Sprintf("IPRL:%d:%s", rule.ID, clientIP)
	if !inMemoryRateLimiter.Request(key, rule.Count, window) {
		return window, false, nil
	}
	return 0, true, nil
}
