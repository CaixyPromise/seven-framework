package infrastructure

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/observability/domain"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/datasource/store"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/security/crypto/secretvalue"
)

// AlertStore participates in the same SQLX transaction as Framework Outbox.
type AlertStore struct {
	DB    store.SQLX
	Scope string
	Keys  secretvalue.Service
}
type sealedBook struct {
	Scope    string
	Revision int
	Book     domain.AlertBook
}

func (s AlertStore) Read(ctx context.Context, dst *domain.AlertBook) (int, error) {
	var rev int
	var raw string
	err := store.SQLXExecutor(ctx, s.DB).QueryRowxContext(ctx, s.DB.Rebind("SELECT revision,payload FROM observability_alerts WHERE scope=?"), s.Scope).Scan(&rev, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var key secretvalue.SecretValue
	if err = json.Unmarshal([]byte(raw), &key); err != nil || key.CiphertextB64 == "" || key.Plain != "" {
		return 0, errors.New("invalid alert envelope")
	}
	plain, err := s.Keys.DecryptBytes(ctx, key)
	if err != nil {
		return 0, err
	}
	var record sealedBook
	if json.Unmarshal(plain, &record) != nil || record.Scope != s.Scope || record.Revision != rev {
		return 0, errors.New("alert state scope or revision mismatch")
	}
	*dst = record.Book
	return rev, nil
}
func (s AlertStore) Write(ctx context.Context, prev int, b *domain.AlertBook) error {
	plain, err := json.Marshal(sealedBook{s.Scope, prev + 1, *b})
	if err != nil {
		return err
	}
	key, err := s.Keys.EncryptBytes(ctx, plain)
	if err != nil || key.CiphertextB64 == "" || key.EDEKB64 == "" || key.WrapKeyRef == "" || key.Plain != "" {
		return errors.New("alert encryption unavailable")
	}
	data, err := json.Marshal(key)
	if err != nil {
		return err
	}
	db := store.SQLXExecutor(ctx, s.DB)
	if prev == 0 {
		_, err = db.ExecContext(ctx, s.DB.Rebind("INSERT INTO observability_alerts(scope,revision,payload) VALUES(?,1,?)"), s.Scope, string(data))
		if err != nil {
			if rev, e := s.Read(ctx, &domain.AlertBook{}); e == nil && rev > 0 {
				return domain.ErrAlertConflict
			}
		}
		return err
	}
	res, err := db.ExecContext(ctx, s.DB.Rebind("UPDATE observability_alerts SET payload=?, revision=revision+1 WHERE scope=? AND revision=?"), string(data), s.Scope, prev)
	if err != nil {
		return err
	}
	count, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return domain.ErrAlertConflict
	}
	return nil
}
