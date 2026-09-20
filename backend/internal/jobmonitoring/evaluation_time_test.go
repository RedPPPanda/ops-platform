package jobmonitoring

import (
	"context"
	"testing"
	"time"
)

func TestEvaluationTimeRoundTripUsesUTC(t *testing.T) {
	want := time.Date(2026, 9, 9, 12, 30, 0, 123456000, time.FixedZone("CST", 8*60*60))
	got, ok := EvaluationTime(WithEvaluationTime(context.Background(), want))
	if !ok || !got.Equal(want) || got.Location() != time.UTC {
		t.Fatalf("EvaluationTime() = %v,%v, want UTC equivalent of %v", got, ok, want)
	}
}

func TestEvaluationTimeMissing(t *testing.T) {
	if _, ok := EvaluationTime(context.Background()); ok {
		t.Fatal("EvaluationTime() unexpectedly found a value")
	}
}
