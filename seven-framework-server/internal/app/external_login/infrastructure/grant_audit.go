package infrastructure

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/external_login/domain"
)

// GrantFinding deliberately excludes credentials, user profiles and raw scopes.
type GrantFinding struct {
	ID      int64  `json:"tokenId,string"`
	Version int    `json:"version"`
	Reason  string `json:"reason"`
}

// AuditGrants reads metadata only. A newer grant takes precedence within a scope set.
func (r *Repository) AuditGrants(ctx context.Context) ([]GrantFinding, error) {
	db, err := r.requireExecutor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryxContext(ctx, r.rebind(db, `SELECT t.id,t.version,t.identityId,t.scopeJson,t.scopeHash,i.id
 FROM sys_external_oauth_token t LEFT JOIN sys_external_user_identity i
 ON i.id=t.identityId AND i.userId=t.userId AND i.providerCode=t.providerCode AND i.isDeleted=0 AND i.status=0
 WHERE t.isDeleted=0 AND t.status=0 AND t.revokedAt IS NULL AND t.tokenPurpose='LOGIN'
 ORDER BY t.identityId,t.updateTime DESC,t.id DESC`))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GrantFinding{}
	seen := map[string]bool{}
	var last int64
	for rows.Next() {
		var f GrantFinding
		var identity int64
		var matched sql.NullInt64
		var raw sql.NullString
		var hash string
		if err := rows.Scan(&f.ID, &f.Version, &identity, &raw, &hash, &matched); err != nil {
			return nil, err
		}
		if !matched.Valid {
			f.Reason = "invalid_identity"
		} else {
			if last != identity {
				clear(seen)
				last = identity
			}
			key := "hash:" + hash
			var scopes []string
			if raw.Valid && json.Unmarshal([]byte(raw.String), &scopes) == nil && len(scopes) > 0 {
				for i := range scopes {
					scopes[i] = strings.TrimSpace(scopes[i])
				}
				slices.Sort(scopes)
				normalized, _ := json.Marshal(slices.Compact(scopes))
				key = string(normalized)
			}
			if !seen[key] {
				seen[key] = true
				continue
			}
			f.Reason = "duplicate_scope"
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// ChangeGrantAudit isolates a reviewed row or undoes that exact isolation.
// The version and unique marker prevent rollback of normal revocations or subsequent grants.
func (r *Repository) ChangeGrantAudit(ctx context.Context, f GrantFinding, marker string, undo bool) error {
	if marker == "" || f.ID <= 0 || f.Version < 0 || r.transactor == nil {
		return fmt.Errorf("invalid audit operation")
	}
	return r.transactor.WithinTransaction(ctx, func(tx context.Context) error {
		db, err := r.requireExecutor(tx)
		if err != nil {
			return err
		}
		var metadata sql.NullString
		err = db.QueryRowxContext(tx, r.rebind(db, `SELECT metadataJson FROM sys_external_oauth_token WHERE id=? AND version=? AND isDeleted=0 AND tokenPurpose='LOGIN' FOR UPDATE`), f.ID, f.Version).Scan(&metadata)
		if err != nil {
			return err
		}
		values := map[string]json.RawMessage{}
		if metadata.Valid && (json.Unmarshal([]byte(metadata.String), &values) != nil || values == nil) {
			return fmt.Errorf("invalid metadata")
		}
		const key = "oauthAudit"
		status := domain.TokenStatusRevoked
		var revoked any = time.Now().UTC()
		if undo {
			var stored string
			if json.Unmarshal(values[key], &stored) != nil || stored != marker {
				return fmt.Errorf("audit marker mismatch")
			}
			delete(values, key)
			status = domain.TokenStatusActive
			revoked = nil
		} else {
			findings, err := r.AuditGrants(tx)
			if err != nil {
				return err
			}
			if !slices.Contains(findings, f) || values[key] != nil {
				return fmt.Errorf("finding changed, repeat audit")
			}
			values[key], _ = json.Marshal(marker)
		}
		var meta any
		if len(values) > 0 {
			b, err := json.Marshal(values)
			if err != nil {
				return err
			}
			meta = string(b)
		}
		prior := domain.TokenStatusActive
		if undo {
			prior = domain.TokenStatusRevoked
		}
		res, err := db.ExecContext(tx, r.rebind(db, `UPDATE sys_external_oauth_token SET status=?,revokedAt=?,metadataJson=?,version=version+1 WHERE id=? AND version=? AND status=? AND isDeleted=0`), status, revoked, meta, f.ID, f.Version, prior)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil || n != 1 {
			return fmt.Errorf("grant was changed")
		}
		return nil
	})
}
