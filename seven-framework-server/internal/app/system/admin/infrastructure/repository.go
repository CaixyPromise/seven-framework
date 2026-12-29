package infrastructure

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/system/admin/domain"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/datasource/store"
	"github.com/jmoiron/sqlx"
)

var operationLogSQL = store.MustNewPostgresRenderer([]string{
	"userId", "userName", "nickName", "operationType", "operationDesc", "methodName", "requestMethod", "requestUrl",
	"traceId", "requestParams", "responseResult", "requestIp", "requestLocation", "userAgent", "operationTime",
	"executionTime", "errorMsg", "auditKey", "isAudit", "createTime", "updateTime", "isDeleted",
}, "isDeleted", "isAudit")

type Repository struct {
	db *sqlx.DB
}

func NewRepository(provider store.Provider) (*Repository, error) {
	if provider == nil {
		return nil, fmt.Errorf("system admin repository requires datasource provider")
	}
	return &Repository{db: provider.SQLX()}, nil
}

func (r *Repository) executor(ctx context.Context) store.SQLX {
	return operationLogSQL.Executor(ctx, r.db)
}

func (r *Repository) requireExecutor(ctx context.Context) (store.SQLX, error) {
	exec := r.executor(ctx)
	if exec == nil {
		return nil, fmt.Errorf("system admin repository datasource is not configured")
	}
	return exec, nil
}

type operationLogRow struct {
	ID              int64          `db:"id"`
	UserID          sql.NullInt64  `db:"userId"`
	UserName        sql.NullString `db:"userName"`
	NickName        sql.NullString `db:"nickName"`
	OperationType   string         `db:"operationType"`
	OperationDesc   sql.NullString `db:"operationDesc"`
	MethodName      sql.NullString `db:"methodName"`
	RequestMethod   sql.NullString `db:"requestMethod"`
	RequestURL      sql.NullString `db:"requestUrl"`
	TraceID         sql.NullString `db:"traceId"`
	RequestParams   sql.NullString `db:"requestParams"`
	ResponseResult  sql.NullString `db:"responseResult"`
	RequestIP       sql.NullString `db:"requestIp"`
	RequestLocation sql.NullString `db:"requestLocation"`
	UserAgent       sql.NullString `db:"userAgent"`
	Browser         sql.NullString `db:"browser"`
	OS              sql.NullString `db:"os"`
	OperationTime   sql.NullTime   `db:"operationTime"`
	ExecutionTime   sql.NullInt64  `db:"executionTime"`
	Status          int            `db:"status"`
	ErrorMsg        sql.NullString `db:"errorMsg"`
	CreateTime      sql.NullTime   `db:"createTime"`
	UpdateTime      sql.NullTime   `db:"updateTime"`
	IsDeleted       bool           `db:"isDeleted"`
}

// Both schemas bound the indexed fields by characters. PostgreSQL also rejects
// NUL, and MySQL TEXT limits the encoded bytes of the JSON, not its rune count.
func logField(value string, limit int) string {
	value = strings.ToValidUTF8(strings.ReplaceAll(value, "\x00", ""), "\uFFFD")
	if len(value) <= limit {
		return value
	}
	for i := range value {
		if limit == 0 {
			return value[:i]
		}
		limit--
	}
	return value
}

func logPayload(value string) string {
	if len(value) > 65535 {
		return `{"truncated":true}`
	}
	value = logField(value, 65535)
	if len(value) > 65535 {
		return `{"truncated":true}`
	}
	return value
}

// CheckAuditStorage checks the table and INSERT permission without writing a row.
func (r *Repository) CheckAuditStorage(ctx context.Context) error {
	exec, err := r.requireExecutor(ctx)
	if err != nil {
		return err
	}
	_, err = exec.ExecContext(ctx, exec.Rebind("INSERT INTO sys_operation_log (operationType, status, isAudit, auditKey) SELECT 'OTHER', 0, TRUE, NULL WHERE FALSE"))
	return err
}

func (r *Repository) InsertOperationLog(ctx context.Context, item *domain.OperationLog) error {
	if item == nil || (item.Status != 0 && item.Status != 1) || item.IsDeleted != 0 {
		return fmt.Errorf("invalid operation log")
	}
	exec, err := r.requireExecutor(ctx)
	if err != nil {
		return err
	}
	query := exec.Rebind(`
INSERT INTO sys_operation_log (
	userId, userName, nickName, operationType, operationDesc, methodName, requestMethod, requestUrl,
	traceId, requestParams, responseResult, requestIp, requestLocation, userAgent, browser, os, operationTime,
	executionTime, status, errorMsg, createTime, updateTime, isDeleted, isAudit, auditKey
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	args := []any{
		nullIfZero(item.UserID),
		nullIfBlank(logField(item.UserName, 64)),
		nullIfBlank(logField(item.NickName, 64)),
		logField(strings.TrimSpace(item.OperationType), 64),
		nullIfBlank(logField(item.OperationDesc, 255)),
		nullIfBlank(logField(item.MethodName, 255)),
		nullIfBlank(logField(item.RequestMethod, 16)),
		nullIfBlank(logField(item.RequestURL, 512)),
		nullIfBlank(logField(item.TraceID, 64)),
		nullIfBlank(logPayload(item.RequestParams)),
		nullIfBlank(logPayload(item.ResponseResult)),
		nullIfBlank(logField(item.RequestIP, 64)),
		nullIfBlank(logField(item.RequestLocation, 128)),
		nullIfBlank(logField(item.UserAgent, 512)),
		nullIfBlank(logField(item.Browser, 64)),
		nullIfBlank(logField(item.OS, 64)),
		timeOrNow(item.OperationTime),
		nullIfZero(item.ExecutionTime),
		item.Status,
		nullIfBlank(logField(item.ErrorMsg, 4096)),
		timeOrNow(item.CreateTime),
		timeOrNow(item.UpdateTime),
		false, item.AuditKey != "", nullIfBlank(item.AuditKey),
	}
	_, err = exec.ExecContext(ctx, query, args...)
	if err == nil {
		return nil
	}
	// A lost acknowledgement can cause a retry. Only the server-generated
	// key identifies the same event. A client may reuse a trace ID.
	if item.AuditKey != "" && store.SQLXFromContext(ctx) == nil {
		var status int
		if lookupErr := exec.QueryRowxContext(ctx, exec.Rebind("SELECT status FROM sys_operation_log WHERE auditKey = ?"), item.AuditKey).Scan(&status); lookupErr == nil && status == item.Status {
			return nil
		}
	}
	return fmt.Errorf("insert operation log: %w", err)
}

func (r *Repository) FindOperationLogByID(ctx context.Context, id int64) (*domain.OperationLog, error) {
	exec, err := r.requireExecutor(ctx)
	if err != nil {
		return nil, err
	}
	var row operationLogRow
	query := exec.Rebind(`
SELECT id, userId, userName, nickName, operationType, operationDesc, methodName, requestMethod, requestUrl,
	traceId, requestParams, responseResult, requestIp, requestLocation, userAgent, browser, os, operationTime, executionTime,
	status, errorMsg, createTime, updateTime, isDeleted
FROM sys_operation_log
WHERE id = ? AND isDeleted = 0 AND status IN (0, 1)
LIMIT 1`)
	if err := sqlx.GetContext(ctx, exec, &row, query, id); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("find operation log by id: %w", err)
	}
	item := mapOperationLog(row)
	return &item, nil
}

func (r *Repository) QueryOperationLogs(ctx context.Context, query domain.OperationLogPageQuery) ([]domain.OperationLog, int64, error) {
	exec, err := r.requireExecutor(ctx)
	if err != nil {
		return nil, 0, err
	}
	current := query.Current
	if current <= 0 {
		current = 1
	}
	size := query.Size
	if size <= 0 {
		size = 10
	}
	whereParts := []string{"isDeleted = 0", "status IN (0, 1)"}
	args := make([]any, 0, 8)
	if query.UserID > 0 {
		whereParts = append(whereParts, "userId = ?")
		args = append(args, query.UserID)
	}
	if opType := strings.TrimSpace(query.OperationType); opType != "" {
		whereParts = append(whereParts, "operationType = ?")
		args = append(args, opType)
	}
	if username := strings.TrimSpace(query.Username); username != "" {
		whereParts = append(whereParts, "userName LIKE ?")
		args = append(args, "%"+username+"%")
	}
	if method := strings.TrimSpace(query.RequestMethod); method != "" {
		whereParts = append(whereParts, "requestMethod = ?")
		args = append(args, strings.ToUpper(method))
	}
	if requestURL := strings.TrimSpace(query.RequestURL); requestURL != "" {
		whereParts = append(whereParts, "requestUrl LIKE ?")
		args = append(args, "%"+requestURL+"%")
	}
	if query.ExecutionTimeMin != nil {
		whereParts = append(whereParts, "executionTime >= ?")
		args = append(args, *query.ExecutionTimeMin)
	}
	if query.ExecutionTimeMax != nil {
		whereParts = append(whereParts, "executionTime <= ?")
		args = append(args, *query.ExecutionTimeMax)
	}
	if query.StartTime != nil {
		whereParts = append(whereParts, "operationTime >= ?")
		args = append(args, query.StartTime.UTC())
	}
	if query.EndTime != nil {
		whereParts = append(whereParts, "operationTime <= ?")
		args = append(args, query.EndTime.UTC())
	}
	whereSQL := strings.Join(whereParts, " AND ")
	var total int64
	if err := sqlx.GetContext(ctx, exec, &total, exec.Rebind(`SELECT COUNT(1) FROM sys_operation_log WHERE `+whereSQL), args...); err != nil {
		return nil, 0, fmt.Errorf("count operation logs: %w", err)
	}
	if total == 0 {
		return []domain.OperationLog{}, 0, nil
	}
	offset := (current - 1) * size
	rows := make([]operationLogRow, 0)
	querySQL := exec.Rebind(`
SELECT id, userId, userName, nickName, operationType, operationDesc, methodName, requestMethod, requestUrl,
	traceId, requestParams, responseResult, requestIp, requestLocation, userAgent, browser, os, operationTime, executionTime,
	status, errorMsg, createTime, updateTime, isDeleted
FROM sys_operation_log
WHERE ` + whereSQL + `
ORDER BY operationTime DESC, id DESC
LIMIT ? OFFSET ?`)
	queryArgs := append(append([]any{}, args...), size, offset)
	if err := sqlx.SelectContext(ctx, exec, &rows, querySQL, queryArgs...); err != nil {
		return nil, 0, fmt.Errorf("query operation logs: %w", err)
	}
	items := make([]domain.OperationLog, 0, len(rows))
	for _, row := range rows {
		items = append(items, mapOperationLog(row))
	}
	return items, total, nil
}

func (r *Repository) DeleteOperationLogsBeforeDays(ctx context.Context, days int) (int64, error) {
	exec, err := r.requireExecutor(ctx)
	if err != nil {
		return 0, err
	}
	before := time.Now().UTC().AddDate(0, 0, -days)
	result, err := exec.ExecContext(ctx, exec.Rebind(`DELETE FROM sys_operation_log WHERE operationTime < ? AND isAudit = FALSE`), before)
	if err != nil {
		return 0, fmt.Errorf("clean operation logs: %w", err)
	}
	return result.RowsAffected()
}

func (r *Repository) DeleteOperationLogsByTimeRange(ctx context.Context, start, end string) (int64, error) {
	exec, err := r.requireExecutor(ctx)
	if err != nil {
		return 0, err
	}
	result, err := exec.ExecContext(ctx, exec.Rebind(`DELETE FROM sys_operation_log WHERE operationTime >= ? AND operationTime <= ? AND isAudit = FALSE`), start, end)
	if err != nil {
		return 0, fmt.Errorf("delete operation logs by time range: %w", err)
	}
	return result.RowsAffected()
}

func mapOperationLog(row operationLogRow) domain.OperationLog {
	deleted := 0
	if row.IsDeleted {
		deleted = 1
	}
	return domain.OperationLog{
		ID:              row.ID,
		UserID:          nullableInt64(row.UserID),
		UserName:        nullableString(row.UserName),
		NickName:        nullableString(row.NickName),
		OperationType:   strings.TrimSpace(row.OperationType),
		OperationDesc:   nullableString(row.OperationDesc),
		MethodName:      nullableString(row.MethodName),
		RequestMethod:   nullableString(row.RequestMethod),
		RequestURL:      nullableString(row.RequestURL),
		TraceID:         nullableString(row.TraceID),
		RequestParams:   nullableString(row.RequestParams),
		ResponseResult:  nullableString(row.ResponseResult),
		RequestIP:       nullableString(row.RequestIP),
		RequestLocation: nullableString(row.RequestLocation),
		UserAgent:       nullableString(row.UserAgent),
		Browser:         nullableString(row.Browser),
		OS:              nullableString(row.OS),
		OperationTime:   nullableTime(row.OperationTime),
		ExecutionTime:   nullableInt64(row.ExecutionTime),
		Status:          row.Status,
		ErrorMsg:        nullableString(row.ErrorMsg),
		CreateTime:      nullableTime(row.CreateTime),
		UpdateTime:      nullableTime(row.UpdateTime),
		IsDeleted:       deleted,
	}
}

func nullableString(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return strings.TrimSpace(value.String)
}

func nullableTime(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	t := value.Time.UTC()
	return &t
}

func nullableInt64(value sql.NullInt64) int64 {
	if !value.Valid {
		return 0
	}
	return value.Int64
}

func nullIfBlank(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return strings.TrimSpace(value)
}

func nullIfZero(value int64) any {
	if value == 0 {
		return nil
	}
	return value
}

func timeOrNow(value *time.Time) time.Time {
	if value != nil {
		return value.UTC()
	}
	return time.Now().UTC()
}
