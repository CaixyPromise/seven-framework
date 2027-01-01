package infrastructure

import (
	"context"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/notification/domain"
	dbstore "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/datasource/store"
	"github.com/jmoiron/sqlx"
)

func (r *Repository) ClaimAttempt(ctx context.Context, id string, attempt int) (bool, error) {
	db := dbstore.SQLXExecutor(ctx, r.db)
	res, err := db.ExecContext(ctx, db.Rebind(r.inboxSQL(`UPDATE sys_notification_delivery SET status='SENDING',updateTime=NOW() WHERE deliveryId=? AND retryCount=? AND status='PENDING' AND isDeleted=0`)), id, attempt)
	if err != nil {
		return false, err
	}
	count, err := res.RowsAffected()
	return count == 1, err
}

// Stale mail may already have been accepted by SMTP. Never enqueue it blindly.
func (r *Repository) SweepMail(ctx context.Context, scope string, before time.Time) error {
	db := dbstore.SQLXExecutor(ctx, r.db)
	const standalone = `SELECT d.deliveryId FROM sys_notification_delivery d JOIN sys_notification_channel c ON c.channelCode=d.channelCode AND c.isDeleted=0 WHERE (c.scopeId=? OR (c.scopeId IS NULL AND ?='local')) AND d.channelType='EMAIL' AND d.status='SENDING' AND d.updateTime<? AND d.isDeleted=0 AND d.externalTargetId IS NULL AND d.notificationId IS NULL ORDER BY d.updateTime LIMIT 50`
	const linked = `SELECT d.deliveryId FROM sys_notification_delivery d JOIN sys_notification c ON c.id=d.notificationId WHERE (c.scopeId=? OR (c.scopeId IS NULL AND ?='local')) AND d.channelType='EMAIL' AND d.status='SENDING' AND d.updateTime<? AND d.isDeleted=0 AND d.notificationId IS NOT NULL ORDER BY d.updateTime LIMIT 50`
	for _, query := range []string{standalone, linked} {
		var ids []string
		err := sqlx.SelectContext(ctx, db, &ids, db.Rebind(r.inboxSQL(query)), scope, scope, before)
		if err != nil {
			return err
		}
		for _, id := range ids {
			_, err = db.ExecContext(ctx, db.Rebind(r.inboxSQL(`UPDATE sys_notification_delivery SET status='UNKNOWN',lastError='SMTP_INTERRUPTED',nextRetryAt=NULL,updateTime=NOW() WHERE deliveryId=? AND status='SENDING' AND updateTime<? AND isDeleted=0`)), id, before)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *Repository) ResetMail(ctx context.Context, id string, attempt int, traceID string) (bool, error) {
	db := dbstore.SQLXExecutor(ctx, r.db)
	result, err := db.ExecContext(ctx, db.Rebind(r.inboxSQL(`UPDATE sys_notification_delivery SET traceId=?,status='PENDING',nextRetryAt=NOW(),lastError=NULL,updateTime=NOW() WHERE deliveryId=? AND status='FAILED' AND retryCount=? AND lastError='SMTP_TEMPORARY' AND isDeleted=0`)), traceID, id, attempt)
	if err != nil {
		return false, err
	}
	c, err := result.RowsAffected()
	return c == 1, err
}

func (r *Repository) DeliveryOverview(ctx context.Context, scope string) (domain.DeliveryOverview, error) {
	db := dbstore.SQLXExecutor(ctx, r.db)
	var result domain.DeliveryOverview
	// Count disjoint ownership paths separately. A channel cannot grant access to
	// a delivery whose notification or external target belongs to another scope.
	const counts = `SELECT COUNT(CASE WHEN d.status='PENDING' THEN 1 END),
 COUNT(CASE WHEN d.status='SENDING' THEN 1 END),COUNT(CASE WHEN d.status='FAILED' THEN 1 END),
 COUNT(CASE WHEN d.status='UNKNOWN' THEN 1 END) FROM sys_notification_delivery d `
	const active = ` WHERE d.isDeleted=0 AND d.status IN ('PENDING','SENDING','FAILED','UNKNOWN')
 AND (owner.scopeId=? OR (owner.scopeId IS NULL AND ?='local')) `
	const channel = counts + `JOIN sys_notification_channel owner ON owner.channelCode=d.channelCode` + active + ` AND d.notificationId IS NULL AND d.externalTargetId IS NULL AND owner.isDeleted=0`
	const notification = counts + `JOIN sys_notification owner ON owner.id=d.notificationId` + active + ` AND d.externalTargetId IS NULL`
	const external = counts + `JOIN sys_notification_external_target owner ON owner.id=d.externalTargetId` + active
	for _, query := range []string{channel, notification, external} {
		var v domain.DeliveryOverview
		if err := db.QueryRowxContext(ctx, db.Rebind(r.inboxSQL(query)), scope, scope).Scan(&v.Waiting, &v.Sending, &v.Failed, &v.Unknown); err != nil {
			return domain.DeliveryOverview{}, err
		}
		result.Waiting += v.Waiting
		result.Sending += v.Sending
		result.Failed += v.Failed
		result.Unknown += v.Unknown
	}
	return result, nil
}
