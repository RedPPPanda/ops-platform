package extensions

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

// ShadowSupplementProvider is an optional migration capability for provider
// facts that do not fit the v1 flat Finding/Rule object without inventing a
// second public rule DSL. A supplement is diagnostic only: the platform
// persists it in the shadow namespace and never turns it into a live finding
// or notification.
type ShadowSupplementProvider interface {
	BuildShadowSupplement(context.Context, EvaluationRequest) (ShadowSupplementResult, error)
}

type ShadowSupplementRecord struct {
	ClusterID      uint
	ObjectType     string         `json:"object_type"`
	ObjectIdentity ObjectIdentity `json:"object_identity"`
	Data           models.JSONB   `json:"data,omitempty"`
}

type ShadowSupplementResult struct {
	Key             string                   `json:"key"`
	ComparisonPhase string                   `json:"comparison_phase"`
	ComparedAt      time.Time                `json:"compared_at"`
	Records         []ShadowSupplementRecord `json:"records,omitempty"`
	// Diagnostics are historical provider facts that must be retained for
	// observation/validation but must never be written into extension_states.
	// This keeps telemetry (including non-risk nodes) separate from the frozen
	// Incident State model.
	Diagnostics []ShadowSupplementRecord `json:"diagnostics,omitempty"`
	Stats       models.JSONB             `json:"stats,omitempty"`
}

func (result ShadowSupplementResult) Validate() error {
	if strings.TrimSpace(result.Key) == "" {
		return fmt.Errorf("shadow supplement key is required")
	}
	if normalized := normalizeShadowComparisonPhase(result.ComparisonPhase); normalized == "" {
		return fmt.Errorf("unsupported shadow supplement comparison phase: %s", result.ComparisonPhase)
	}
	if result.ComparedAt.IsZero() {
		return fmt.Errorf("shadow supplement compared_at is required")
	}
	seen := map[string]struct{}{}
	for _, record := range result.Records {
		if record.ClusterID == 0 {
			return fmt.Errorf("shadow supplement %s record cluster_id is required", result.Key)
		}
		if strings.TrimSpace(record.ObjectType) == "" {
			return fmt.Errorf("shadow supplement %s record object_type is required", result.Key)
		}
		if err := record.ObjectIdentity.Validate(); err != nil {
			return err
		}
		if _, exists := seen[record.ObjectIdentity.Key]; exists {
			return fmt.Errorf("duplicate shadow supplement object identity: %s", record.ObjectIdentity.Key)
		}
		seen[record.ObjectIdentity.Key] = struct{}{}
	}
	for _, record := range result.Diagnostics {
		if record.ClusterID == 0 {
			return fmt.Errorf("shadow supplement %s diagnostic cluster_id is required", result.Key)
		}
		if strings.TrimSpace(record.ObjectType) == "" {
			return fmt.Errorf("shadow supplement %s diagnostic object_type is required", result.Key)
		}
		if err := record.ObjectIdentity.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// PersistShadowSupplementResult uses the same extension_states table as the
// existing Shadow/State comparison, but under the shadow extension key and a
// provider-declared supplement rule key. It never calls ClaimNotification.
func PersistShadowSupplementResult(ctx context.Context, state StateStore, extensionKey string, result ShadowSupplementResult) error {
	if state == nil {
		return fmt.Errorf("shadow supplement state store is required")
	}
	if strings.TrimSpace(extensionKey) == "" {
		return fmt.Errorf("shadow supplement extension key is required")
	}
	if err := result.Validate(); err != nil {
		return err
	}
	for _, record := range result.Records {
		data := models.JSONB{
			"shadow":            true,
			"shadow_supplement": true,
			"supplement_key":    result.Key,
			"extension_key":     extensionKey,
			"comparison_phase":  normalizedShadowResultPhase(result.ComparisonPhase),
			"object_identity":   record.ObjectIdentity,
			"supplement_data":   record.Data,
			"compared_at":       result.ComparedAt.UTC(),
		}
		key := StateKey{
			ExtensionKey: ShadowExtensionKey(extensionKey),
			RuleKey:      result.Key,
			ClusterID:    record.ClusterID,
			ObjectType:   record.ObjectType,
			ObjectKey:    record.ObjectIdentity.Key,
		}
		if err := state.Observe(ctx, key, StateObservation{ObservedAt: timePointer(result.ComparedAt), Data: data}); err != nil {
			return err
		}
	}
	return nil
}

// SortShadowSupplementRecords is a small deterministic helper for providers
// that assemble records from maps before returning a supplement.
func SortShadowSupplementRecords(records []ShadowSupplementRecord) {
	sort.Slice(records, func(i, j int) bool {
		if records[i].ClusterID != records[j].ClusterID {
			return records[i].ClusterID < records[j].ClusterID
		}
		if records[i].ObjectType != records[j].ObjectType {
			return records[i].ObjectType < records[j].ObjectType
		}
		return records[i].ObjectIdentity.Key < records[j].ObjectIdentity.Key
	})
}
