package challenge

import (
	"context"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/challenge/domain"
	infra "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/challenge/infrastructure"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/cache"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/xcontext"
)

// EmailGuard rechecks the committed step on the worker, including after a resend.
func EmailGuard(c cache.Manager) func(context.Context, xcontext.EmailAttempt) (bool, error) {
	repo := infra.NewSessionRepository(c)
	return func(ctx context.Context, a xcontext.EmailAttempt) (bool, error) {
		s, err := repo.GetSession(ctx, a.Session)
		if err != nil || s == nil {
			return false, err
		}
		return a.Version != "" && s.ChallengeState == domain.ChallengeStatePending && (s.ExpiresAt == nil || s.ExpiresAt.After(time.Now())) && s.SessionContext["email.version."+a.Step] == a.Version, nil
	}
}
