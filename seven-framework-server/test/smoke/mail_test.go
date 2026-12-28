package smoke

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/notification/domain"
	mail "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/notification/infrastructure"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/datasource"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/config"
)

// Use only the disposable smoke database. No provider requests or live tokens.
func verifyMailStorage(t *testing.T, driver, dsn string) {
	t.Helper()
	cfg := config.DatasourceConfig{Driver: driver}
	if driver == "mysql" {
		cfg.MySQL.Enabled = true
		cfg.MySQL.DSN = dsn
	} else {
		cfg.Postgres.Enabled = true
		cfg.Postgres.DSN = dsn
	}
	db, err := datasource.NewProvider(cfg, nil)
	check(t, err)
	defer db.Close()
	repo := mail.NewRepository(db.SQLX())
	rollback := errors.New("discard mail fixture")
	err = db.Transactor().WithinTransaction(context.Background(), func(ctx context.Context) error {
		id := "smoke-mail"
		d := &domain.Delivery{ID: 1234567, DeliveryID: id, RequestDigest: "smoke", SceneCode: "QA", ChannelCode: "mock-default", ChannelType: "EMAIL", TemplateCode: "qa", Target: "qa@example.test", TargetMasked: "q***", ContentTier: "PUBLIC", Status: "FAILED", RetryCount: 1, LastError: "SMTP_TEMPORARY"}
		check(t, repo.InsertDelivery(ctx, d))
		assert := func(want bool) func(bool, error) {
			return func(got bool, e error) {
				t.Helper()
				check(t, e)
				if got != want {
					t.Fatalf("changed=%v want %v", got, want)
				}
			}
		}
		assert(false)(repo.ResetMail(ctx, id, 0, ""))
		assert(true)(repo.ResetMail(ctx, id, 1, ""))
		assert(false)(repo.ResetMail(ctx, id, 1, ""))
		assert(false)(repo.ClaimAttempt(ctx, id, 0))
		assert(true)(repo.ClaimAttempt(ctx, id, 1))
		assert(false)(repo.ClaimAttempt(ctx, id, 1))
		check(t, repo.SweepMail(ctx, "other", time.Now().Add(time.Hour)))
		v, e := repo.DeliveryOverview(ctx, "local")
		check(t, e)
		if v.Sending < 1 {
			t.Fatal("missing scoped sending mail")
		}
		check(t, repo.SweepMail(ctx, "local", time.Now().Add(time.Hour)))
		after, e := repo.DeliveryOverview(ctx, "local")
		check(t, e)
		if after.Unknown != v.Unknown+1 {
			t.Fatal("interrupted mail not recovered")
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
