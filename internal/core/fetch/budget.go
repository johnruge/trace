package fetch

import (
	"context"
	"errors"
)

// ErrBudget means an allowance is used up. Nothing is wrong with the source.
var ErrBudget = errors.New("the download allowance is used up")

// A Budget limits what one piece of work may download. The rate limit says how
// fast; this says how much.
type Budget interface {
	// Spend is called before every request, including retries and redirects.
	Spend(context.Context) error
	// Received is called with the size of each finished download.
	Received(ctx context.Context, bytes int64) error
}

type budgetKey struct{}

// WithBudget makes every request under this context count against b.
func WithBudget(ctx context.Context, b Budget) context.Context {
	return context.WithValue(ctx, budgetKey{}, b)
}

func budget(ctx context.Context) Budget {
	b, _ := ctx.Value(budgetKey{}).(Budget)
	return b
}
