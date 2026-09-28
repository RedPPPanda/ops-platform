package extensions

import (
	"context"
	"fmt"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

type MetricsQueryRequest struct {
	DataSourceKey string
	ClusterID     uint
	ClusterCode   string
	Query         string
	At            *time.Time
	Start         *time.Time
	End           *time.Time
	Step          time.Duration
}

type MetricSample struct {
	Value      float64
	ObservedAt time.Time
}

type MetricSeries struct {
	Labels  map[string]string
	Samples []MetricSample
}

type MetricsQueryResponse struct {
	Series   []MetricSeries
	Warnings []string
}

type MetricsQuerier interface {
	Query(context.Context, MetricsQueryRequest) (MetricsQueryResponse, error)
}

// JobHealthQuery is the public read contract for the built-in Job Health
// extension. The adapter owns the current-job and alert-event stores; the
// provider only receives correlated, freshness-checked records.
type JobHealthQuery struct {
	RuleKeys     []string
	ClusterCodes []string
	Now          time.Time
	MaxAge       time.Duration
}

type JobHealthAlertRecord struct {
	Rule       models.AlertRule
	Event      models.AlertEvent
	Job        models.JobCurrent
	JobID      string
	ObservedAt time.Time
}

type JobHealthQueryResult struct {
	Records []JobHealthAlertRecord
	Stats   models.JSONB
	Quality []DataQuality
}

type JobHealthDataSource interface {
	Query(context.Context, JobHealthQuery) (JobHealthQueryResult, error)
}

type JobHealthNotificationFormatter interface {
	Format(context.Context, EvaluationRequest, []Finding) ([]NotificationRequest, error)
}

// StorageQuotaAlertQuery is the public read contract for the optional GPFS
// extension. It consumes the existing archived sample model and does not make
// GPFS a required datasource or configuration dependency.
type StorageQuotaAlertQuery struct {
	ClusterCodes []string
	Filesystem   string
	Fileset      string
	QuotaScope   string
	Now          time.Time
	MaxAge       time.Duration
}

type StorageQuotaAlertRecord struct {
	Sample      models.StorageQuotaSample
	Ratio       float64
	ObservedAt  time.Time
	IdentityKey string
}

type StorageQuotaAlertQueryResult struct {
	Records []StorageQuotaAlertRecord
	Stats   models.JSONB
	Quality []DataQuality
}

type StorageQuotaAlertDataSource interface {
	Query(context.Context, StorageQuotaAlertQuery) (StorageQuotaAlertQueryResult, error)
}

type StorageQuotaAlertNotificationFormatter interface {
	Format(context.Context, EvaluationRequest, []Finding) ([]NotificationRequest, error)
}

type SlurmOOMRiskQuery struct {
	Config models.JSONB
	Now    time.Time
}

type SlurmOOMRiskNode struct {
	Node                     string
	Instance                 string
	InternalJobID            string
	PredictedGrowthBytes     float64
	CurrentMemoryBytes       *float64
	NodeMemoryUsageRatio     *float64
	NodeMemoryAvailableBytes *float64
	ObservedAt               time.Time
}

type SlurmOOMRiskRecord struct {
	ClusterID              uint
	ClusterCode            string
	JobID                  string
	User                   string
	InternalJobIDs         []string
	JobName                string
	Partition              string
	Nodes                  []SlurmOOMRiskNode
	ObservedAt             time.Time
	RunningStateObservedAt time.Time
}

type SlurmOOMRiskQueryResult struct {
	Records []SlurmOOMRiskRecord
	Stats   models.JSONB
	Quality []DataQuality
}

type SlurmOOMRiskDataSource interface {
	Query(context.Context, SlurmOOMRiskQuery) (SlurmOOMRiskQueryResult, error)
}

type SlurmOOMRiskNotificationFormatter interface {
	Format(context.Context, EvaluationRequest, []Finding) ([]NotificationRequest, error)
}

type StateKey struct {
	ExtensionKey string
	RuleKey      string
	ClusterID    uint
	ObjectType   string
	ObjectKey    string
}

func (key StateKey) Validate() error {
	if strings.TrimSpace(key.ExtensionKey) == "" || strings.TrimSpace(key.RuleKey) == "" || strings.TrimSpace(key.ObjectType) == "" || strings.TrimSpace(key.ObjectKey) == "" {
		return fmt.Errorf("state key requires extension_key, rule_key, object_type and object_key")
	}
	return nil
}

type StateRecord struct {
	Key                   StateKey
	SchemaVersion         int
	Version               int64
	Data                  models.JSONB
	LastObservedAt        *time.Time
	LastNotificationAt    *time.Time
	NotificationSequence  int64
	NextRetryAt           *time.Time
	LastError             string
	PendingClaimID        string
	PendingClaimExpiresAt *time.Time
}

// PendingNotificationIdempotencyKey is stored in the common state payload
// while a notification claim is in flight or waiting for retry. It lets a
// provider rebuild the exact same notification request after a failure or a
// worker restart, even though NotificationSequence also counts claim
// attempts.
const PendingNotificationIdempotencyKey = "pending_notification_idempotency_key"

// PendingNotificationKey returns the durable idempotency key for the current
// unfinished notification attempt, if one exists.
func PendingNotificationKey(state StateRecord) string {
	value := strings.TrimSpace(fmt.Sprint(state.Data[PendingNotificationIdempotencyKey]))
	if value == "" || value == "<nil>" {
		return ""
	}
	return value
}

type StateObservation struct {
	ObservedAt *time.Time
	Data       models.JSONB
}

type NotificationClaimRequest struct {
	ClaimKey       string
	Now            time.Time
	Lease          time.Duration
	Cooldown       time.Duration
	IdempotencyKey string
}

type NotificationClaim struct {
	ClaimID   string
	ClaimKey  string
	ExpiresAt time.Time
	State     StateRecord
}

// StateStore implementations must make ClaimNotification atomic with the
// cooldown and pending-claim checks. A read followed by a separate write is
// not a valid implementation when multiple workers may evaluate the same key.
type StateStore interface {
	Get(context.Context, StateKey) (StateRecord, bool, error)
	Observe(context.Context, StateKey, StateObservation) error
	ClaimNotification(context.Context, StateKey, NotificationClaimRequest) (NotificationClaim, bool, error)
	MarkNotificationSucceeded(context.Context, StateKey, string, uint, time.Time) error
	MarkNotificationFailed(context.Context, StateKey, string, time.Time, string) error
}

// StateRetentionStore is an optional platform capability for removing old
// extension observations after the provider's configured retention window.
// Cleanup must never remove an active notification claim.
type StateRetentionStore interface {
	Cleanup(context.Context, string, time.Time, int) error
}

// StateScanner is an optional read-only capability used by shadow state
// evaluation to find objects that disappeared from the current observation
// set. A missing object can mean recovery, but only when the Provider reports
// an authoritative complete data set; the shadow engine owns that check.
type StateScanner interface {
	List(context.Context, StateQuery) ([]StateRecord, error)
}

type StateQuery struct {
	ExtensionKey string
	RuleKey      string
	ObjectType   string
}

type RecipientRef struct {
	Type string
	Key  string
}

type NotificationRequest struct {
	ExtensionKey          string
	RuleKey               string
	GroupKey              string
	IdempotencyKey        string
	FindingKeys           []string
	Recipients            []RecipientRef
	Subject               string
	Content               string
	ContentType           string
	RepeatIntervalSeconds int
	InlineImages          []NotificationInlineImage
	Metadata              models.JSONB
}

type NotificationInlineImage struct {
	ContentID string `json:"content_id"`
	Filename  string `json:"filename"`
	MimeType  string `json:"mime_type"`
	Data      string `json:"data"`
}

type NotificationResult struct {
	DeliveryID     uint
	Status         string
	SentAt         *time.Time
	ProviderStatus int
	ResponseBody   string
	ProviderError  string
}

// NotificationSender accepts logical recipients, never provider-owned email
// addresses. The platform notification layer decides whether a recipient is
// a fixed development address or is resolved through the formal user API.
type NotificationSender interface {
	Send(context.Context, NotificationRequest) (NotificationResult, error)
}

// NotificationOutcome is the durable observation of one notification plan's
// real delivery side effect. It is intentionally separate from Rule/State
// equivalence: sender failures are operational evidence, not rule mismatches.
type NotificationOutcome struct {
	ExtensionKey         string
	RuleKey              string
	ComparisonPhase      string
	ComparedAt           time.Time
	OutcomeAt            time.Time
	ClusterID            uint
	GroupKey             string
	IdempotencyKey       string
	FindingKeys          []string
	PreparationStatus    string
	SenderCalled         bool
	DeliveryID           uint
	DeliveryStatus       string
	ProviderStatus       int
	ResponseBody         string
	ProviderError        string
	LastError            string
	NextRetryAt          *time.Time
	LastNotificationAt   *time.Time
	NotificationSequence int64
}

// NotificationOutcomeStore keeps delivery outcomes durable without making
// the active State store pretend that an external sender is part of the rule
// equivalence calculation.
type NotificationOutcomeStore interface {
	RecordNotificationOutcomes(context.Context, []NotificationOutcome) error
}

type NotificationOutcomeRetentionStore interface {
	CleanupNotificationOutcomes(context.Context, string, time.Time, int) error
}

type EventLogger interface {
	Event(context.Context, string, string, models.JSONB)
}
