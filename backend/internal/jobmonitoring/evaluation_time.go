package jobmonitoring

import (
	"context"
	"time"
)

type evaluationTimeContextKey struct{}

// WithEvaluationTime fixes one observation boundary for every cluster handled
// by the same scheduled task run.
func WithEvaluationTime(ctx context.Context, at time.Time) context.Context {
	return context.WithValue(ctx, evaluationTimeContextKey{}, at.UTC())
}

// EvaluationTime returns the task-wide observation boundary when one exists.
func EvaluationTime(ctx context.Context) (time.Time, bool) {
	at, ok := ctx.Value(evaluationTimeContextKey{}).(time.Time)
	return at, ok && !at.IsZero()
}
