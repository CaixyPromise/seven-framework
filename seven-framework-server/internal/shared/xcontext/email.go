package xcontext

import "context"

// EmailAttempt identifies one challenge step without exposing the code in a task.
type EmailAttempt struct{ Session, Step, Version string }
type emailAttemptKey struct{}

func WithEmailAttempt(ctx context.Context, a EmailAttempt) context.Context {
	return context.WithValue(ctx, emailAttemptKey{}, a)
}
func EmailAttemptFrom(ctx context.Context) *EmailAttempt {
	a, ok := ctx.Value(emailAttemptKey{}).(EmailAttempt)
	if !ok {
		return nil
	}
	return &a
}
