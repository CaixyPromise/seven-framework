package smoke

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/external_login/domain"
	external "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/external_login/infrastructure"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/datasource"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/config"
)

// Use only the disposable smoke database. No provider requests or live tokens.
func verifyOAuthStorage(t *testing.T, driver, dsn string) {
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
	repo, err := external.NewRepository(db)
	check(t, err)
	rollback := errors.New("discard OAuth fixture")
	err = db.Transactor().WithinTransaction(context.Background(), func(ctx context.Context) error {
		now := time.Now().UTC().Truncate(time.Second)
		identity := &domain.ExternalIdentity{ProviderCode: "github", ExternalSubject: "smoke", UserID: 123, FirstLinkedAt: now}
		check(t, repo.InsertIdentity(ctx, identity, 123))
		stored, err := repo.FindIdentityBySubject(ctx, "github", "", "smoke")
		check(t, err)
		if stored == nil || identity.ID <= 0 || stored.ID != identity.ID {
			t.Fatal("OAuth identity ID mismatch")
		}
		token := &domain.OAuthToken{ProviderCode: "github", UserID: 123, IdentityID: identity.ID, TokenPurpose: domain.TokenPurposeLogin, Scopes: []string{"read:user"}, ScopeHash: "smoke", TokenSetCiphertext: "fixture", TokenSetEDEK: "fixture", TokenSetWrapKeyRef: "fixture", AccessExpiresAt: &now, Version: 1}
		check(t, repo.InsertToken(ctx, token))
		active, err := repo.FindActiveToken(ctx, "github", stored.ID, 123, domain.TokenPurposeLogin, "smoke")
		check(t, err)
		if active == nil || token.ID <= 0 || active.ID != token.ID {
			t.Fatal("OAuth token ID mismatch")
		}
		for status, want := range map[int]int64{domain.TokenStatusActive: 0, domain.TokenStatusExpired: 1} {
			_, total, err := repo.ListTokens(ctx, domain.TokenQuery{IdentityID: &identity.ID, Status: &status, AsOf: now})
			check(t, err)
			if total != want {
				t.Fatalf("OAuth status %d got %d want %d", status, total, want)
			}
		}
		owned, err := repo.OwnedIdentity(ctx, 123, identity.ID, true)
		check(t, err)
		if owned == nil {
			t.Fatal("missing owned identity")
		}
		ok, err := repo.RevokeRejectedGrant(ctx, token.ID, 1, now)
		check(t, err)
		if !ok {
			t.Fatal("revocation failed")
		}
		token.AccessExpiresAt = nil
		ok, err = repo.ReplaceRevokedGrant(ctx, token)
		check(t, err)
		if !ok || token.Version != 3 || token.ID != active.ID {
			t.Fatal("reauthorization failed")
		}
		ok, err = repo.RevokeRejectedGrant(ctx, token.ID, 1, now)
		check(t, err)
		if ok {
			t.Fatal("late 401 revoked new grant")
		}
		legacy := *token
		legacy.ID = 0
		legacy.ScopeHash = "legacy"
		check(t, repo.InsertToken(ctx, &legacy))
		orphan := legacy
		orphan.ID = 0
		orphan.UserID++
		orphan.ScopeHash = "orphan"
		check(t, repo.InsertToken(ctx, &orphan))
		findings, err := repo.AuditGrants(ctx)
		check(t, err)
		if len(findings) != 2 {
			t.Fatalf("unexpected audit: %+v", findings)
		}
		for _, f := range findings {
			if (f.ID == orphan.ID) != (f.Reason == "invalid_identity") {
				t.Fatal("wrong audit classification")
			}
			check(t, repo.ChangeGrantAudit(ctx, f, "smoke", false))
			f.Version++
			if repo.ChangeGrantAudit(ctx, f, "wrong", true) == nil {
				t.Fatal("accepted unrelated marker")
			}
			check(t, repo.ChangeGrantAudit(ctx, f, "smoke", true))
		}
		n, err := repo.RevokeTokensByIdentity(ctx, identity.ID, now, "smoke")
		check(t, err)
		if n != 3 {
			t.Fatalf("revoked %d", n)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("OAuth fixture transaction: %v", err)
	}
	t.Log("OAuth identity, token IDs and expiry filters verified")
}
