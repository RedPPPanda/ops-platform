// Package extensions defines the platform SPI for optional monitoring and
// automation capabilities.
//
// The package intentionally contains contracts only. Providers must use the
// capability interfaces supplied by the platform instead of reaching into
// GORM, SMTP, Prometheus clients, or process globals directly.
package extensions

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

const ContractVersion = "v1"

// StableObjectKey creates a bounded, deterministic identity component for
// extension state. It is useful when a natural identity is made from several
// user-controlled strings and therefore may exceed the state column limit.
func StableObjectKey(parts ...string) string {
	payload := strings.Join(parts, "\x00")
	digest := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(digest[:])
}

const (
	RuntimeBuiltin     = "builtin"
	RuntimeDeclarative = "declarative"
	RuntimeExternal    = "external"
)

var manifestKeyPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Manifest is the stable identity and capability declaration of an extension.
// Key is the extension identity; it is deliberately separate from a legacy
// scheduled-task type so a future provider can be used by more than one task.
type Manifest struct {
	ContractVersion string   `json:"contract_version"`
	Key             string   `json:"key"`
	Version         string   `json:"version"`
	Name            string   `json:"name"`
	Runtime         string   `json:"runtime"`
	Provider        string   `json:"provider"`
	Capabilities    []string `json:"capabilities,omitempty"`
	Dependencies    []string `json:"dependencies,omitempty"`
}

func (manifest Manifest) Validate() error {
	if strings.TrimSpace(manifest.ContractVersion) == "" {
		return fmt.Errorf("extension contract_version is required")
	}
	if strings.TrimSpace(manifest.ContractVersion) != ContractVersion {
		return fmt.Errorf("unsupported extension contract_version: %s", manifest.ContractVersion)
	}
	if key := strings.TrimSpace(manifest.Key); key == "" || !manifestKeyPattern.MatchString(key) {
		return fmt.Errorf("extension key must contain only letters, numbers, '.', '_' or '-'")
	}
	if strings.TrimSpace(manifest.Version) == "" {
		return fmt.Errorf("extension %s version is required", manifest.Key)
	}
	if strings.TrimSpace(manifest.Name) == "" {
		return fmt.Errorf("extension %s name is required", manifest.Key)
	}
	switch strings.ToLower(strings.TrimSpace(manifest.Runtime)) {
	case RuntimeBuiltin, RuntimeDeclarative, RuntimeExternal:
	default:
		return fmt.Errorf("extension %s has unsupported runtime: %s", manifest.Key, manifest.Runtime)
	}
	if strings.TrimSpace(manifest.Provider) == "" {
		return fmt.Errorf("extension %s provider is required", manifest.Key)
	}
	if err := validateUniqueNames("capability", manifest.Capabilities); err != nil {
		return fmt.Errorf("extension %s: %w", manifest.Key, err)
	}
	if err := validateUniqueNames("dependency", manifest.Dependencies); err != nil {
		return fmt.Errorf("extension %s: %w", manifest.Key, err)
	}
	return nil
}

func validateUniqueNames(kind string, values []string) error {
	seen := map[string]struct{}{}
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" {
			return fmt.Errorf("%s cannot be empty", kind)
		}
		if _, exists := seen[value]; exists {
			return fmt.Errorf("duplicate %s: %s", kind, value)
		}
		seen[value] = struct{}{}
	}
	return nil
}

type FindingIdentity struct {
	ClusterID   uint   `json:"cluster_id,omitempty"`
	ObjectType  string `json:"object_type"`
	ObjectKey   string `json:"object_key"`
	SubjectType string `json:"subject_type,omitempty"`
	SubjectKey  string `json:"subject_key,omitempty"`
}

func (identity FindingIdentity) Validate() error {
	if strings.TrimSpace(identity.ObjectType) == "" {
		return fmt.Errorf("finding object_type is required")
	}
	if strings.TrimSpace(identity.ObjectKey) == "" {
		return fmt.Errorf("finding object_key is required")
	}
	if identity.SubjectType != "" && identity.SubjectKey == "" {
		return fmt.Errorf("finding subject_key is required when subject_type is set")
	}
	return nil
}

type FindingLink struct {
	Route  string       `json:"route"`
	Params models.JSONB `json:"params,omitempty"`
}

type Finding struct {
	ExtensionKey string          `json:"extension_key"`
	RuleKey      string          `json:"rule_key"`
	Identity     FindingIdentity `json:"identity"`
	DisplayID    string          `json:"display_id,omitempty"`
	State        string          `json:"state"`
	// Notify defaults to true when omitted. Providers can return observations
	// such as a GPFS below-threshold sample with Notify=false: the platform
	// still persists the observation, but does not claim or deliver it.
	Notify     *bool        `json:"notify,omitempty"`
	Severity   string       `json:"severity"`
	DedupKey   string       `json:"dedup_key"`
	ObservedAt time.Time    `json:"observed_at"`
	Evidence   models.JSONB `json:"evidence,omitempty"`
	// DataQuality is the quality of the data for this finding's object. It is
	// deliberately separate from EvaluationResult.Quality, which describes
	// the complete evaluation and may contain unrelated partial objects.
	DataQuality DataQuality   `json:"data_quality,omitempty"`
	Links       []FindingLink `json:"links,omitempty"`
	Message     string        `json:"message"`
}

func (finding Finding) Validate() error {
	if strings.TrimSpace(finding.ExtensionKey) == "" {
		return fmt.Errorf("finding extension_key is required")
	}
	if strings.TrimSpace(finding.RuleKey) == "" {
		return fmt.Errorf("finding rule_key is required")
	}
	if err := finding.Identity.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(finding.State) == "" {
		return fmt.Errorf("finding state is required")
	}
	if strings.TrimSpace(finding.DedupKey) == "" {
		return fmt.Errorf("finding dedup_key is required")
	}
	if finding.ObservedAt.IsZero() {
		return fmt.Errorf("finding observed_at is required")
	}
	if strings.TrimSpace(finding.DataQuality.Status) != "" {
		if err := finding.DataQuality.Validate(); err != nil {
			return err
		}
	}
	for _, link := range finding.Links {
		if strings.TrimSpace(link.Route) == "" {
			return fmt.Errorf("finding link route is required")
		}
	}
	return nil
}

type DataQuality struct {
	Status  string       `json:"status"`
	Code    string       `json:"code,omitempty"`
	Message string       `json:"message,omitempty"`
	Scope   models.JSONB `json:"scope,omitempty"`
}

func (quality DataQuality) Validate() error {
	if strings.TrimSpace(quality.Status) == "" {
		return fmt.Errorf("data quality status is required")
	}
	return nil
}

type EvaluationRequest struct {
	ExtensionKey string             `json:"extension_key"`
	Config       models.JSONB       `json:"config"`
	Scope        models.JSONB       `json:"scope,omitempty"`
	Now          time.Time          `json:"now"`
	Snapshot     EvaluationSnapshot `json:"snapshot"`
	Runtime      Runtime            `json:"-"`
}

// EvaluationSnapshot fixes the time boundary shared by all implementations
// participating in one evaluation. It is intentionally different from a
// metric's source timestamp and from an alert event/notification timestamp.
type EvaluationSnapshot struct {
	ID                 string    `json:"evaluation_id"`
	EvaluatedAt        time.Time `json:"evaluated_at"`
	SnapshotCutoff     time.Time `json:"snapshot_cutoff"`
	CurrentStateCutoff time.Time `json:"current_state_cutoff,omitempty"`
}

func NewEvaluationSnapshot(extensionKey string, evaluatedAt time.Time) EvaluationSnapshot {
	return NewEvaluationSnapshotAtCutoff(extensionKey, evaluatedAt, evaluatedAt)
}

// NewEvaluationSnapshotAtCutoff keeps the wall-clock time at which an
// evaluation is performed separate from the latest source/state boundary it
// is allowed to read.  This is used by compatibility comparisons whose legacy
// evaluator has a durable completion boundary that is slightly older than
// the current task start time.
func NewEvaluationSnapshotAtCutoff(extensionKey string, evaluatedAt, snapshotCutoff time.Time) EvaluationSnapshot {
	return NewEvaluationSnapshotAtCutoffs(extensionKey, evaluatedAt, snapshotCutoff, snapshotCutoff)
}

// NewEvaluationSnapshotAtCutoffs keeps the immutable observation boundary
// separate from the latest safe boundary for mutable current-state rows. A
// compatibility evaluator may refresh JobCurrent rows while it runs; the
// completed-run boundary can include those rows without making newly-created
// historical samples visible to the same evaluation.
func NewEvaluationSnapshotAtCutoffs(extensionKey string, evaluatedAt, snapshotCutoff, currentStateCutoff time.Time) EvaluationSnapshot {
	evaluatedAt = evaluatedAt.UTC()
	snapshotCutoff = snapshotCutoff.UTC()
	if snapshotCutoff.IsZero() {
		snapshotCutoff = evaluatedAt
	}
	currentStateCutoff = currentStateCutoff.UTC()
	if currentStateCutoff.IsZero() {
		currentStateCutoff = snapshotCutoff
	}
	return EvaluationSnapshot{
		ID:                 "eval:" + StableObjectKey(strings.TrimSpace(extensionKey), evaluatedAt.Format(time.RFC3339Nano), snapshotCutoff.Format(time.RFC3339Nano), currentStateCutoff.Format(time.RFC3339Nano)),
		EvaluatedAt:        evaluatedAt,
		SnapshotCutoff:     snapshotCutoff,
		CurrentStateCutoff: currentStateCutoff,
	}
}

func (request EvaluationRequest) WithSnapshot() EvaluationRequest {
	if request.Now.IsZero() {
		return request
	}
	if request.Snapshot.ID == "" || request.Snapshot.EvaluatedAt.IsZero() || request.Snapshot.SnapshotCutoff.IsZero() {
		request.Snapshot = NewEvaluationSnapshot(request.ExtensionKey, request.Now)
	} else {
		request.Snapshot.EvaluatedAt = request.Snapshot.EvaluatedAt.UTC()
		request.Snapshot.SnapshotCutoff = request.Snapshot.SnapshotCutoff.UTC()
		request.Snapshot.CurrentStateCutoff = request.Snapshot.CurrentStateCutoff.UTC()
		if request.Snapshot.CurrentStateCutoff.IsZero() {
			request.Snapshot.CurrentStateCutoff = request.Snapshot.SnapshotCutoff
		}
	}
	return request
}

func (request EvaluationRequest) Validate() error {
	if strings.TrimSpace(request.ExtensionKey) == "" {
		return fmt.Errorf("extension_key is required")
	}
	if request.Now.IsZero() {
		return fmt.Errorf("evaluation now is required")
	}
	if request.Snapshot.ID != "" {
		if request.Snapshot.EvaluatedAt.IsZero() || request.Snapshot.SnapshotCutoff.IsZero() {
			return fmt.Errorf("evaluation snapshot timestamps are required")
		}
	}
	return nil
}

type EvaluationResult struct {
	Findings []Finding     `json:"findings,omitempty"`
	Quality  []DataQuality `json:"quality,omitempty"`
	Stats    models.JSONB  `json:"stats,omitempty"`
}

func (result EvaluationResult) Validate() error {
	for _, finding := range result.Findings {
		if err := finding.Validate(); err != nil {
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

func (result EvaluationResult) ValidateFor(extensionKey string) error {
	if err := result.Validate(); err != nil {
		return err
	}
	for _, finding := range result.Findings {
		if strings.TrimSpace(finding.ExtensionKey) != strings.TrimSpace(extensionKey) {
			return fmt.Errorf("finding extension_key %q does not match request %q", finding.ExtensionKey, extensionKey)
		}
	}
	return nil
}

// Provider is the domain-specific part of an extension. It produces findings
// and data-quality information; scheduling, state transitions, recipient
// resolution, and delivery persistence remain platform responsibilities.
type Provider interface {
	Manifest() Manifest
	Evaluate(context.Context, EvaluationRequest) (EvaluationResult, error)
}

// NotificationFormatter is an optional provider capability. Providers that
// produce user-facing findings implement it to group findings and render
// transport-neutral notification requests. The platform still owns logical
// recipient resolution, delivery persistence, retry, and cooldown state.
type NotificationFormatter interface {
	FormatNotifications(context.Context, EvaluationRequest, []Finding) ([]NotificationRequest, error)
}

// HealthChecker is optional so an external provider can report its own
// version and readiness without making health checks part of every provider's
// mandatory evaluation path.
type HealthChecker interface {
	Health(context.Context) HealthStatus
}

type HealthStatus struct {
	Status       string       `json:"status"`
	Version      string       `json:"version,omitempty"`
	Message      string       `json:"message,omitempty"`
	Capabilities []string     `json:"capabilities,omitempty"`
	Details      models.JSONB `json:"details,omitempty"`
}

// Runtime is the capability bundle passed to a provider. A provider should
// only use the capabilities it declares in Manifest.Capabilities.
type Runtime struct {
	Metrics                   MetricsQuerier
	JobHealth                 JobHealthDataSource
	JobHealthObservations     JobHealthObservationSource
	JobHealthNotifications    JobHealthNotificationFormatter
	StorageQuota              StorageQuotaAlertDataSource
	StorageQuotaNotifications StorageQuotaAlertNotificationFormatter
	SlurmOOMRisk              SlurmOOMRiskDataSource
	SlurmOOMRiskNotifications SlurmOOMRiskNotificationFormatter
	State                     StateStore
	ShadowValidation          ShadowValidationStore
	NotificationOutcomes      NotificationOutcomeStore
	Notifications             NotificationSender
	Logger                    EventLogger
}

// TaskRequest and TaskResult are the compatibility boundary used while the
// existing scheduler is migrated to Provider-based extensions.
type TaskRequest struct {
	Key    string
	Config models.JSONB
}

type TaskResult struct {
	Message string
	Status  string
	Details models.JSONB
}

type TaskHandler interface {
	Type() string
	Manifest() Manifest
	Normalize(models.JSONB) (models.JSONB, error)
	Execute(context.Context, TaskRequest) (TaskResult, error)
}

// DependencyProvider is optional. It lets the generic extension evaluation
// task derive its configuration-module dependencies from the selected
// provider, while legacy task handlers continue to use Manifest.Dependencies.
type DependencyProvider interface {
	DependencyKeys(models.JSONB) []string
}

func sortedManifestKeys(manifests []Manifest) []Manifest {
	result := append([]Manifest(nil), manifests...)
	sort.Slice(result, func(i, j int) bool { return result[i].Key < result[j].Key })
	return result
}
