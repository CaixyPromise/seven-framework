package facade

import "context"

// RecipientPage resolves a change in the mutation transaction against existing associations.
// Results are ordered, distinct user IDs. A nil page never implies broadcast.
type RecipientPage func(ctx context.Context, after int64, limit int) ([]int64, error)

func Recipient(id int64) RecipientPage {
	return func(_ context.Context, after int64, _ int) ([]int64, error) {
		if id <= after {
			return nil, nil
		}
		return []int64{id}, nil
	}
}

// StageAuthorization persists the recipient snapshot inside the caller's transaction.
// Only the returned local delivery callback may run after commit.
type StageAuthorization func(context.Context, RecipientPage) (func(), error)
