package extensions

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

// Data-quality statuses are intentionally small in v1. Providers may attach
// a more specific Code and Scope, but the platform only needs to distinguish
// usable data from data that must not drive an evaluation.
const (
	DataQualityOK         = "ok"
	DataQualityPartial    = "partial"
	DataQualityStale      = "stale"
	DataQualityIncomplete = "incomplete"
	DataQualityInvalid    = "invalid"
	DataQualityMissing    = "missing"
)

// ObjectIdentity is the stable identity of the object to which an
// Observation belongs. Key is a bounded, deterministic key used for joins and
// state; Fields retain the source identity components needed for display,
// filtering, and later migration. A provider must not use a display label as
// the only identity when that label is not unique within its cluster.
type ObjectIdentity struct {
	Key    string       `json:"key"`
	Fields models.JSONB `json:"fields,omitempty"`
}

func (identity ObjectIdentity) Validate() error {
	if strings.TrimSpace(identity.Key) == "" {
		return fmt.Errorf("observation object_identity.key is required")
	}
	return nil
}

// Observation is the common provider output consumed by the future rule
// evaluator. The two timestamps have deliberately different meanings:
//
//   - SourceTimestamp is the time represented by the source sample. For a
//     derived/windowed metric it is the source evaluation time or window end,
//     as declared by the provider's capability.
//   - ObservedAt is when the provider obtained or constructed this
//     Observation. It is not a replacement for SourceTimestamp.
//
// Both timestamps are serialized as UTC. The contract does not require
// ObservedAt to be after SourceTimestamp because source clocks and processing
// paths can have small amounts of skew.
type Observation struct {
	ObjectType      string         `json:"object_type"`
	ObjectIdentity  ObjectIdentity `json:"object_identity"`
	MetricKey       string         `json:"metric_key"`
	Value           any            `json:"value"`
	Dimensions      models.JSONB   `json:"dimensions,omitempty"`
	SourceTimestamp time.Time      `json:"source_timestamp"`
	ObservedAt      time.Time      `json:"observed_at"`
	DataQuality     DataQuality    `json:"data_quality"`
}

func (observation Observation) Validate() error {
	if strings.TrimSpace(observation.ObjectType) == "" {
		return fmt.Errorf("observation object_type is required")
	}
	if err := observation.ObjectIdentity.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(observation.MetricKey) == "" {
		return fmt.Errorf("observation metric_key is required")
	}
	if err := validateObservationValue(observation.Value); err != nil {
		return err
	}
	if observation.SourceTimestamp.IsZero() {
		return fmt.Errorf("observation source_timestamp is required")
	}
	if observation.ObservedAt.IsZero() {
		return fmt.Errorf("observation observed_at is required")
	}
	if err := observation.DataQuality.Validate(); err != nil {
		return err
	}
	return nil
}

// NewObservation normalizes timestamps to UTC and validates the scalar value
// boundary. Providers should use it instead of constructing observations by
// hand so the source-time/observation-time distinction remains consistent.
func NewObservation(
	objectType string,
	identity ObjectIdentity,
	metricKey string,
	value any,
	dimensions models.JSONB,
	sourceTimestamp time.Time,
	observedAt time.Time,
	quality DataQuality,
) (Observation, error) {
	observation := Observation{
		ObjectType:      strings.TrimSpace(objectType),
		ObjectIdentity:  identity,
		MetricKey:       strings.TrimSpace(metricKey),
		Value:           value,
		Dimensions:      dimensions,
		SourceTimestamp: sourceTimestamp.UTC(),
		ObservedAt:      observedAt.UTC(),
		DataQuality:     quality,
	}
	if err := observation.Validate(); err != nil {
		return Observation{}, err
	}
	return observation, nil
}

func validateObservationValue(value any) error {
	if value == nil {
		return fmt.Errorf("observation value is required")
	}
	switch typed := value.(type) {
	case string, bool:
		return nil
	case json.Number:
		if strings.TrimSpace(typed.String()) == "" {
			return fmt.Errorf("observation value number is empty")
		}
		parsed, err := typed.Float64()
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
			return fmt.Errorf("observation value number must be finite")
		}
		return nil
	case float32:
		if math.IsNaN(float64(typed)) || math.IsInf(float64(typed), 0) {
			return fmt.Errorf("observation value number must be finite")
		}
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return fmt.Errorf("observation value number must be finite")
		}
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return nil
	default:
		return fmt.Errorf("observation value must be a scalar, got %T", value)
	}
	return nil
}

type ObservationResult struct {
	Observations []Observation `json:"observations,omitempty"`
	Quality      []DataQuality `json:"quality,omitempty"`
	Stats        models.JSONB  `json:"stats,omitempty"`
}

func (result ObservationResult) Validate() error {
	for _, observation := range result.Observations {
		if err := observation.Validate(); err != nil {
			return err
		}
	}
	for _, quality := range result.Quality {
		if err := quality.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// ObservationRequest is the bridge between the current extension runtime and
// the public provider-output contract. Config and Runtime are intentionally
// kept here so the first migration can reuse the existing data adapters while
// the rule/state/notification engines are introduced incrementally.
type ObservationRequest struct {
	ExtensionKey string             `json:"extension_key"`
	Config       models.JSONB       `json:"config"`
	Scope        models.JSONB       `json:"scope,omitempty"`
	Now          time.Time          `json:"now"`
	Snapshot     EvaluationSnapshot `json:"snapshot"`
	Runtime      Runtime            `json:"-"`
}

func (request ObservationRequest) Validate() error {
	if strings.TrimSpace(request.ExtensionKey) == "" {
		return fmt.Errorf("observation extension_key is required")
	}
	if request.Now.IsZero() {
		return fmt.Errorf("observation now is required")
	}
	if request.Snapshot.ID != "" && (request.Snapshot.EvaluatedAt.IsZero() || request.Snapshot.SnapshotCutoff.IsZero()) {
		return fmt.Errorf("observation snapshot timestamps are required")
	}
	return nil
}

// ObservationSource is optional on a Provider. It is separate from
// Provider.Evaluate so the existing finding/state path can run in parallel
// while providers begin producing the standard input for the common rule
// engine.
type ObservationSource interface {
	Observe(context.Context, ObservationRequest) (ObservationResult, error)
}
