package extensions

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestNewObservationPreservesSourceAndObservationTimes(t *testing.T) {
	sourceTime := time.Date(2026, 9, 14, 8, 0, 0, 0, time.FixedZone("source", 8*60*60))
	observedAt := time.Date(2026, 9, 14, 8, 2, 0, 0, time.FixedZone("collector", 8*60*60))
	observation, err := NewObservation(
		"node",
		ObjectIdentity{Key: "cluster=25/node=cnode01", Fields: models.JSONB{"cluster_id": 25, "node": "cnode01"}},
		"memory_usage_percent",
		95.0,
		models.JSONB{"node": "cnode01"},
		sourceTime,
		observedAt,
		DataQuality{Status: DataQualityOK},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !observation.SourceTimestamp.Equal(sourceTime.UTC()) {
		t.Fatalf("source timestamp = %s, want %s", observation.SourceTimestamp, sourceTime.UTC())
	}
	if !observation.ObservedAt.Equal(observedAt.UTC()) {
		t.Fatalf("observed at = %s, want %s", observation.ObservedAt, observedAt.UTC())
	}
	if observation.SourceTimestamp.Equal(observation.ObservedAt) {
		t.Fatal("source timestamp and observed_at must remain distinguishable")
	}
}

func TestObservationRejectsMissingIdentityTimeAndNonFiniteValue(t *testing.T) {
	now := time.Date(2026, 9, 14, 8, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		value  any
		mutate func(*Observation)
	}{
		{name: "missing identity", value: 1, mutate: func(observation *Observation) { observation.ObjectIdentity.Key = "" }},
		{name: "missing source time", value: 1, mutate: func(observation *Observation) { observation.SourceTimestamp = time.Time{} }},
		{name: "missing observed time", value: 1, mutate: func(observation *Observation) { observation.ObservedAt = time.Time{} }},
		{name: "nan", value: math.NaN(), mutate: func(*Observation) {}},
		{name: "infinity", value: math.Inf(1), mutate: func(*Observation) {}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			observation := Observation{
				ObjectType:      "job",
				ObjectIdentity:  ObjectIdentity{Key: "job-1"},
				MetricKey:       "risk",
				Value:           testCase.value,
				SourceTimestamp: now,
				ObservedAt:      now,
				DataQuality:     DataQuality{Status: DataQualityOK},
			}
			testCase.mutate(&observation)
			if err := observation.Validate(); err == nil {
				t.Fatal("expected invalid observation to be rejected")
			}
		})
	}
}

func TestObservationAcceptsJSONNumber(t *testing.T) {
	now := time.Date(2026, 9, 14, 8, 0, 0, 0, time.UTC)
	observation, err := NewObservation("job", ObjectIdentity{Key: "job-1"}, "memory", json.Number("123.5"), nil, now, now, DataQuality{Status: DataQualityOK})
	if err != nil {
		t.Fatal(err)
	}
	if observation.MetricKey != "memory" {
		t.Fatalf("metric key = %q", observation.MetricKey)
	}
}
