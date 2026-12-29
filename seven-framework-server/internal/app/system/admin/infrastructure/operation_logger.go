package infrastructure

import (
	"context"
	"crypto/rand"
	stdjson "encoding/json"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	adminfacade "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/system/admin/facade"
	apperrors "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/common/errors"
	jsoncompat "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/common/json"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/common/response"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/datasource/store"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/config"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/securitycontext"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/xcontext"
	"github.com/cloudwego/hertz/pkg/app"
)

type operationLogSink interface {
	SaveLogAsync(context.Context, adminfacade.OperationLogEntry)
	CheckAuditStorage(context.Context) error
	SaveLog(context.Context, adminfacade.OperationLogEntry) error
}

type OperationLogger struct {
	retry   func(context.Context, adminfacade.OperationLogEntry) (string, error)
	service operationLogSink
	cfg     config.RequestLoggingConfig
}

func NewOperationLogger(service operationLogSink, cfg config.RequestLoggingConfig) *OperationLogger {
	if service == nil {
		return nil
	}
	return &OperationLogger{service: service, cfg: cfg}
}

// BindAuditRetry enables the existing durable task queue for failed final inserts.
func (l *OperationLogger) BindAuditRetry(enqueue func(context.Context, adminfacade.OperationLogEntry) (string, error)) {
	l.retry = enqueue
}

func (l *OperationLogger) Wrap(spec adminfacade.OperationLogSpec, handler app.HandlerFunc) app.HandlerFunc {
	if l == nil || l.service == nil {
		return handler
	}
	return func(ctx context.Context, reqCtx *app.RequestContext) {
		startedAt := time.Now().UTC()
		entry := adminfacade.OperationLogEntry{
			OperationType: spec.Operation,
			OperationDesc: strings.TrimSpace(spec.Description),
			MethodName:    strings.TrimSpace(string(reqCtx.Path())),
			RequestMethod: strings.TrimSpace(string(reqCtx.Method())),
			RequestURL:    strings.TrimSpace(string(reqCtx.Path())),
			TraceID:       xcontext.TraceID(reqCtx),
			RequestIP:     xcontext.ResolveClientIP(reqCtx),
			UserAgent:     strings.TrimSpace(string(reqCtx.UserAgent())),
			OperationTime: startedAt,
			Status:        1,
		}
		if entry.OperationDesc == "" {
			entry.OperationDesc = spec.Operation.Description()
		}
		if user := securitycontext.Get(reqCtx); user != nil && !user.IsAnonymous {
			entry.UserID = user.UserID
			entry.UserName = strings.TrimSpace(user.Username)
			entry.NickName = strings.TrimSpace(user.Nickname)
		}
		entry.Browser, entry.OS = detectUserAgent(entry.UserAgent)
		if spec.IncludeParams {
			entry.RequestParams = l.captureRequestParams(reqCtx, spec.OmitQuery)
			if entry.UserName == "" && spec.Operation == adminfacade.OperationTypeUserLogin {
				entry.UserName = extractUserAccount(entry.RequestParams)
			}
		}
		for _, enricher := range spec.Enrichers {
			if enricher != nil {
				enricher.Enrich(ctx, reqCtx, &entry)
			}
		}

		critical := requiresAudit(spec, entry.RequestMethod)
		committed := false
		if critical {
			entry.AuditKey = rand.Text()
			checkCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			err := l.service.CheckAuditStorage(checkCtx)
			cancel()
			if err != nil {
				entry.Status = 0
				entry.ExecutionTime = time.Since(startedAt).Milliseconds()
				l.retryAudit(entry, reqCtx.FullPath())
				response.Error(reqCtx, apperrors.ServiceUnavailable("暂时无法记录操作，请稍后重试"))
				return
			}
			if spec.MutationAudit {
				ctx = adminfacade.WithMutationAudit(ctx, func(txCtx context.Context) error {
					// Nested writes share one audit. A rolled-back transaction (including
					// a serialization retry) never suppresses the next attempt.
					_, first, managed, err := store.GetOrCreateTransactionResource(txCtx, "audit:"+entry.AuditKey, func() (any, error) { return true, nil })
					if err != nil || !managed {
						return apperrors.ServiceUnavailable("暂时无法记录操作，请稍后重试")
					}
					if !first || committed {
						return nil
					}
					item := entry
					item.ExecutionTime = time.Since(startedAt).Milliseconds()
					item.RequestParams = appendStepUpProofAuditMetadata(item.RequestParams, reqCtx, l.cfg)
					if err := l.appendAudit(txCtx, item); err != nil {
						log.Printf("operation_audit_rollback key=%s", entry.AuditKey)
						return apperrors.ServiceUnavailable("暂时无法记录操作，请稍后重试")
					}
					store.RegisterAfterCommit(txCtx, func() { committed = true })
					return nil
				})
			}
		}

		defer func() {
			recovered := recover()
			if committed {
				if recovered != nil {
					panic(recovered)
				}
				return
			}
			entry.ExecutionTime = time.Since(startedAt).Milliseconds()
			if recovered != nil {
				entry.Status, entry.ErrorMsg = 0, "操作异常中断"
			} else if code, message := xcontext.ResponseError(reqCtx); code != 0 {
				entry.Status, entry.ErrorMsg = 0, maskInlineSecrets(message, l.cfg, "error")
			} else if statusCode := reqCtx.Response.StatusCode(); statusCode >= 400 {
				entry.Status, entry.ErrorMsg = 0, fmt.Sprintf("HTTP %d", statusCode)
			}
			applyLoginPunishmentAuditStatus(reqCtx, &entry)
			if spec.IncludeResult && recovered == nil {
				entry.ResponseResult = l.captureResponseResult(reqCtx)
			}
			for _, enricher := range spec.CompletionEnrichers {
				if enricher != nil {
					enricher.Enrich(ctx, reqCtx, &entry)
				}
			}
			entry.RequestParams = appendStepUpProofAuditMetadata(entry.RequestParams, reqCtx, l.cfg)
			entry.RequestParams = appendLoginPunishmentAuditMetadata(entry.RequestParams, reqCtx, l.cfg)
			if critical {
				if err := l.appendAudit(context.Background(), entry); err != nil {
					l.retryAudit(entry, reqCtx.FullPath())
				}
			} else {
				l.service.SaveLogAsync(context.Background(), entry)
			}
			if recovered != nil {
				panic(recovered)
			}
		}()

		handler(ctx, reqCtx)
	}
}

// Some sensitive operations (role assignments, credential rotation) use OTHER.
// Treat logged mutations as critical by default, including those without an enum.
func requiresAudit(spec adminfacade.OperationLogSpec, method string) bool {
	switch spec.Operation {
	case adminfacade.OperationTypeDataExport, adminfacade.OperationTypeUserLogin:
		return true
	case adminfacade.OperationTypeFileUpload:
		return false
	}
	return !spec.QueryOnly && method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
}

func (l *OperationLogger) appendAudit(ctx context.Context, entry adminfacade.OperationLogEntry) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return l.service.SaveLog(ctx, entry)
}

// Retry only an immutable event summary. Never enqueue request bodies, session
// data, raw paths or business commands.
func (l *OperationLogger) retryAudit(entry adminfacade.OperationLogEntry, route string) {
	if l.retry != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		id, err := l.retry(ctx, adminfacade.OperationLogEntry{
			AuditKey: entry.AuditKey, UserID: entry.UserID, OperationType: entry.OperationType,
			OperationDesc: entry.OperationDesc, MethodName: route, RequestURL: route, RequestMethod: entry.RequestMethod,
			TraceID: entry.TraceID, OperationTime: entry.OperationTime, ExecutionTime: entry.ExecutionTime, Status: entry.Status,
		})
		if err == nil {
			log.Printf("operation_audit_queued key=%s task=%s", entry.AuditKey, id)
			return
		}
	}
	log.Printf("operation_audit_failed key=%s type=%s actor=%d status=%d", entry.AuditKey, entry.OperationType, entry.UserID, entry.Status)
}

func applyLoginPunishmentAuditStatus(reqCtx *app.RequestContext, entry *adminfacade.OperationLogEntry) {
	if entry == nil || entry.OperationType != adminfacade.OperationTypeUserLogin {
		return
	}
	audit, ok := securitycontext.GetLoginPunishmentAudit(reqCtx)
	if !ok {
		return
	}
	if strings.EqualFold(audit.Outcome, "authenticated") {
		return
	}
	entry.Status = 0
	if strings.TrimSpace(entry.ErrorMsg) == "" && strings.TrimSpace(audit.Outcome) != "" {
		entry.ErrorMsg = "login outcome: " + strings.TrimSpace(audit.Outcome)
	}
}

func appendStepUpProofAuditMetadata(existing string, reqCtx *app.RequestContext, cfg config.RequestLoggingConfig) string {
	metadata, ok := securitycontext.StepUpProofAuditMetadata(reqCtx)
	if !ok {
		return existing
	}
	payload := map[string]any{}
	if strings.TrimSpace(existing) != "" {
		if err := stdjson.Unmarshal([]byte(existing), &payload); err != nil {
			payload["raw"] = maskInlineSecrets(existing, cfg, "raw")
		}
	}
	payload["stepUpProof"] = sanitizePayload(metadata, cfg)
	return marshalPayload(payload)
}

func appendLoginPunishmentAuditMetadata(existing string, reqCtx *app.RequestContext, cfg config.RequestLoggingConfig) string {
	metadata, ok := securitycontext.LoginPunishmentAuditMetadata(reqCtx)
	if !ok {
		return existing
	}
	payload := map[string]any{}
	if strings.TrimSpace(existing) != "" {
		if err := stdjson.Unmarshal([]byte(existing), &payload); err != nil {
			payload["raw"] = maskInlineSecrets(existing, cfg, "raw")
		}
	}
	payload["loginPunishment"] = sanitizePayload(metadata, cfg)
	return marshalPayload(payload)
}

func (l *OperationLogger) captureRequestParams(reqCtx *app.RequestContext, omitQuery bool) string {
	if reqCtx == nil {
		return ""
	}
	payload := map[string]any{}
	if !omitQuery && reqCtx.QueryArgs().Len() > 0 {
		payload["query"] = sanitizePayload(argsToMap(reqCtx.QueryArgs()), l.cfg)
	}
	contentType := strings.ToLower(strings.TrimSpace(string(reqCtx.Request.Header.ContentType())))
	switch {
	case strings.HasPrefix(contentType, "application/json"):
		if body := strings.TrimSpace(string(reqCtx.Request.Body())); body != "" {
			payload["body"] = sanitizeJSONOrRaw([]byte(body), l.cfg)
		}
	case strings.HasPrefix(contentType, "application/x-www-form-urlencoded"):
		if reqCtx.PostArgs().Len() > 0 {
			payload["body"] = sanitizePayload(argsToMap(reqCtx.PostArgs()), l.cfg)
		}
	case contentType != "" && !shouldSkipContentType(contentType, l.cfg.SkipContentTypes):
		if body := strings.TrimSpace(string(reqCtx.Request.Body())); body != "" {
			payload["body"] = sanitizeJSONOrRaw([]byte(body), l.cfg)
		}
	}
	return marshalPayload(payload)
}

func (l *OperationLogger) captureResponseResult(reqCtx *app.RequestContext) string {
	if reqCtx == nil {
		return ""
	}
	contentType := strings.ToLower(strings.TrimSpace(string(reqCtx.Response.Header.ContentType())))
	if strings.Contains(contentType, "text/event-stream") || strings.Contains(contentType, "application/octet-stream") {
		return ""
	}
	if disposition := strings.TrimSpace(string(reqCtx.Response.Header.Peek("Content-Disposition"))); disposition != "" {
		return ""
	}
	body := reqCtx.Response.Body()
	if len(body) == 0 {
		return ""
	}
	return marshalPayload(map[string]any{
		"status": reqCtx.Response.StatusCode(),
		"body":   sanitizeJSONOrRaw(body, l.cfg),
	})
}

func sanitizeJSONOrRaw(raw []byte, cfg config.RequestLoggingConfig) any {
	if cfg.MaxBodyBytes > 0 && len(raw) > cfg.MaxBodyBytes {
		marker := "malformed_json_omitted"
		if stdjson.Valid(raw) {
			marker = "valid_json_omitted"
		}
		return map[string]any{"raw": marker, "truncated": true}
	}
	var parsed any
	if err := stdjson.Unmarshal(raw, &parsed); err == nil {
		return sanitizePayload(parsed, cfg)
	}
	_, truncated := jsoncompat.ClipLargePayload(raw, cfg.MaxBodyBytes)
	return map[string]any{
		"raw":       "malformed_json_omitted",
		"truncated": truncated,
	}
}

func sanitizePayload(value any, cfg config.RequestLoggingConfig) any {
	return sanitizeOperationPayload(jsoncompat.NormalizeForJSON(value), cfg, "")
}

func sanitizeOperationPayload(value any, cfg config.RequestLoggingConfig, fieldName string) any {
	if shouldMaskOperationField(fieldName, cfg.MaskedFields) {
		return "******"
	}
	switch typed := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, child := range typed {
			result[key] = sanitizeOperationPayload(child, cfg, key)
		}
		if keyName, ok := stringFromAny(result["key"]); ok && isMaskedFieldName(keyName, cfg.MaskedFields) {
			result["value"] = "******"
		}
		return result
	case []any:
		result := make([]any, len(typed))
		for i := range typed {
			result[i] = sanitizeOperationPayload(typed[i], cfg, fieldName)
		}
		return result
	case string:
		return maskInlineSecrets(typed, cfg, fieldName)
	default:
		return value
	}
}

func stringFromAny(value any) (string, bool) {
	typed, ok := value.(string)
	return typed, ok
}

func isMaskedFieldName(name string, maskedFields []string) bool {
	normalized := strings.ToLower(strings.TrimSpace(name))
	if isOperationVisibleField(normalized) {
		return false
	}
	if normalized == "" {
		return false
	}
	for _, marker := range operationLogSensitiveMarkers(maskedFields) {
		if marker != "" && strings.Contains(normalized, marker) {
			return true
		}
	}
	return false
}

func shouldMaskOperationField(name string, maskedFields []string) bool {
	normalized := strings.ToLower(strings.TrimSpace(name))
	if normalized == "" || isOperationVisibleField(normalized) {
		return false
	}
	switch normalized {
	case "code", "authorization_code", "issensitive":
		return true
	}
	return isMaskedFieldName(normalized, maskedFields)
}

func isOperationVisibleField(normalized string) bool {
	return normalized == "configkey" || normalized == "config_key" || normalized == "key"
}

func operationLogSensitiveMarkers(maskedFields []string) []string {
	result := []string{
		"password",
		"passwd",
		"pwd",
		"token",
		"secret",
		"credential",
		"captcha",
		"code_verifier",
		"codeverifier",
		"access_token",
		"refreshtoken",
		"refresh_token",
		"id_token",
		"otp",
		"one_time_password",
		"onetimepassword",
		"signature",
		"clientdata",
		"client_data",
		"authenticatordata",
		"authenticator_data",
		"assertion",
		"authorization",
		"bearer",
		"code",
		"authcode",
		"auth_code",
		"authorizationcode",
		"authorization_code",
		"private_key",
		"apikey",
		"api_key",
		"access_key",
		"configvalue",
		"config_value",
		"sessionref",
		"sessionrefs",
		"session_ref",
		"session_refs",
	}
	for _, item := range maskedFields {
		normalized := strings.ToLower(strings.TrimSpace(item))
		if normalized != "" {
			result = append(result, normalized)
		}
	}
	return result
}

func maskInlineSecrets(value string, cfg config.RequestLoggingConfig, fieldName string) string {
	masked := value
	if isMaskedFieldName(fieldName, cfg.MaskedFields) {
		return "******"
	}
	for _, marker := range operationLogSensitiveMarkers(cfg.MaskedFields) {
		if marker == "" {
			continue
		}
		patterns := []*regexp.Regexp{
			regexp.MustCompile(`(?i)("` + regexp.QuoteMeta(marker) + `"\s*:\s*)("[^"]*"|'[^']*'|[0-9]+|true|false|null|[^\s,;}\]]+)`),
			regexp.MustCompile(`(?i)(^|[{\s,;])(` + regexp.QuoteMeta(marker) + `\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;}\]]+)`),
			regexp.MustCompile(`(?i)(^|[{\s,;])(` + regexp.QuoteMeta(marker) + `\s+)([^\s,;}\]]+)`),
		}
		if !isExactOperationLogTextMarker(marker) {
			patterns = append(patterns,
				regexp.MustCompile(`(?i)("[A-Za-z0-9_.-]*`+regexp.QuoteMeta(marker)+`[A-Za-z0-9_.-]*"\s*:\s*)("[^"]*"|'[^']*'|[0-9]+|true|false|null|[^\s,;}\]]+)`),
				regexp.MustCompile(`(?i)(^|[{\s,;])([A-Za-z0-9_.-]*`+regexp.QuoteMeta(marker)+`[A-Za-z0-9_.-]*\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;}\]]+)`),
			)
		}
		for _, pattern := range patterns {
			masked = pattern.ReplaceAllStringFunc(masked, func(match string) string {
				groups := pattern.FindStringSubmatch(match)
				switch len(groups) {
				case 3:
					return groups[1] + `"******"`
				case 4:
					return groups[1] + groups[2] + `******`
				default:
					return match
				}
			})
		}
	}
	return masked
}

func isExactOperationLogTextMarker(marker string) bool {
	switch strings.ToLower(strings.TrimSpace(marker)) {
	case "code", "authcode", "auth_code", "authorizationcode", "authorization_code":
		return true
	default:
		return false
	}
}

func marshalPayload(value any) string {
	if value == nil {
		return ""
	}
	typed, ok := value.(map[string]any)
	if ok && len(typed) == 0 {
		return ""
	}
	raw, err := stdjson.Marshal(jsoncompat.NormalizeForJSON(value))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func argsToMap(args interface{ VisitAll(func(key, value []byte)) }) map[string]any {
	result := map[string]any{}
	args.VisitAll(func(key, value []byte) {
		name := string(key)
		current, exists := result[name]
		if !exists {
			result[name] = string(value)
			return
		}
		switch typed := current.(type) {
		case []any:
			result[name] = append(typed, string(value))
		default:
			result[name] = []any{typed, string(value)}
		}
	})
	return result
}

func shouldSkipContentType(contentType string, skipContentTypes []string) bool {
	normalized := strings.ToLower(strings.TrimSpace(contentType))
	for _, item := range skipContentTypes {
		if candidate := strings.ToLower(strings.TrimSpace(item)); candidate != "" && strings.HasPrefix(normalized, candidate) {
			return true
		}
	}
	return false
}

func detectUserAgent(userAgent string) (string, string) {
	value := strings.ToLower(strings.TrimSpace(userAgent))
	browser := "Unknown"
	switch {
	case strings.Contains(value, "edg/"):
		browser = "Edge"
	case strings.Contains(value, "chrome/"):
		browser = "Chrome"
	case strings.Contains(value, "firefox/"):
		browser = "Firefox"
	case strings.Contains(value, "safari/") && !strings.Contains(value, "chrome/"):
		browser = "Safari"
	}
	os := "Unknown"
	switch {
	case strings.Contains(value, "windows"):
		os = "Windows"
	case strings.Contains(value, "mac os x"):
		os = "macOS"
	case strings.Contains(value, "android"):
		os = "Android"
	case strings.Contains(value, "iphone"), strings.Contains(value, "ipad"), strings.Contains(value, "ios"):
		os = "iOS"
	case strings.Contains(value, "linux"):
		os = "Linux"
	}
	return browser, os
}

func extractUserAccount(requestParams string) string {
	if strings.TrimSpace(requestParams) == "" {
		return ""
	}
	var payload map[string]any
	if err := stdjson.Unmarshal([]byte(requestParams), &payload); err != nil {
		return ""
	}
	body, ok := payload["body"].(map[string]any)
	if !ok {
		return ""
	}
	if value := strings.TrimSpace(toString(body["userAccount"])); value != "" {
		return value
	}
	return strings.TrimSpace(toString(body["username"]))
}

func toString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	default:
		return fmt.Sprint(typed)
	}
}
