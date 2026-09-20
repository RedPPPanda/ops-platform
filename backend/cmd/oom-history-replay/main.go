package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

const (
	defaultStart       = "2026-09-09T00:00:00Z"
	defaultEnd         = "2026-09-16T02:00:00Z"
	defaultObservation = "2026-09-16T03:00:00Z"
	defaultStepSeconds = 300
	defaultNodeStep    = 60
	thresholdRatio     = 0.60
	cooldown           = 12 * time.Hour
)

type replayConfig struct {
	Config struct {
		Query struct {
			RiskTemplate          string `json:"risk_template"`
			RunningStateTemplate  string `json:"running_state_template"`
			CoverageTemplate      string `json:"coverage_template"`
			CurrentMemoryTemplate string `json:"current_memory_template"`
			NodeUsageTemplate     string `json:"node_usage_template"`
			NodeAvailableTemplate string `json:"node_available_template"`
		} `json:"query"`
	} `json:"config"`
}

type prometheusResponse struct {
	Status    string `json:"status"`
	ErrorType string `json:"errorType"`
	Error     string `json:"error"`
	Data      struct {
		ResultType string             `json:"resultType"`
		Result     []prometheusSeries `json:"result"`
	} `json:"data"`
}

type prometheusSeries struct {
	Metric map[string]string   `json:"metric"`
	Values [][]json.RawMessage `json:"values"`
}

type sample struct {
	At    time.Time `json:"at"`
	Value float64   `json:"value"`
}

type seriesIndex map[string][]sample

// cgroupSeriesIndex keeps the labels that are intentionally discarded by the
// scalar seriesIndex.  It is used only by the offline node-OOM analysis so
// array_display_id and the internal cgroup job_id remain distinguishable.
type cgroupSeriesIndex map[string][]cgroupSeries

type cgroupSeries struct {
	Cluster        string
	Instance       string
	InternalJobID  string
	ArrayDisplayID string
	User           string
	Values         []sample
}

type runningStateSample struct {
	Sample    sample
	JobID     string
	User      string
	JobName   string
	Partition string
}

type runningStateIndex map[string][]runningStateSample

type riskPoint struct {
	At             time.Time `json:"at"`
	Cluster        string    `json:"cluster"`
	Instance       string    `json:"instance"`
	Node           string    `json:"node"`
	JobID          string    `json:"job_id"`
	User           string    `json:"user"`
	InternalJobID  string    `json:"internal_job_id"`
	ArrayDisplayID string    `json:"array_display_id,omitempty"`
	PredictedBytes float64   `json:"predicted_growth_bytes"`
}

type nodeJobKey struct {
	Cluster  string
	Instance string
	Node     string
	JobID    string
	User     string
}

type riskEvent struct {
	Key            nodeJobKey
	First          riskPoint
	Last           time.Time
	PointCount     int
	InternalJobIDs []string
}

type jobRecord struct {
	ClusterID            int
	Cluster              string
	JobID                string
	User                 string
	Start                time.Time
	End                  time.Time
	FinalState           string
	Reason               string
	NodesSpec            string
	ReqMem               string
	MemoryLimitSet       *bool
	AllocatedMemoryBytes *float64
	JobMemoryBytes       *float64
	FromCurrent          bool
}

type eventReport struct {
	AlertTime                             time.Time  `json:"alert_time"`
	Cluster                               string     `json:"cluster"`
	Instance                              string     `json:"instance"`
	Node                                  string     `json:"node"`
	JobID                                 string     `json:"job_id"`
	InternalJobID                         string     `json:"internal_job_id,omitempty"`
	User                                  string     `json:"user"`
	AlertNodeMemoryUsageRatio             *float64   `json:"alert_node_memory_usage_ratio,omitempty"`
	After10mMaxNodeMemoryUsageRatio       *float64   `json:"after_10m_max_node_memory_usage_ratio,omitempty"`
	After20mMaxNodeMemoryUsageRatio       *float64   `json:"after_20m_max_node_memory_usage_ratio,omitempty"`
	After40mMaxNodeMemoryUsageRatio       *float64   `json:"after_40m_max_node_memory_usage_ratio,omitempty"`
	After60mMaxNodeMemoryUsageRatio       *float64   `json:"after_60m_max_node_memory_usage_ratio,omitempty"`
	BeforeJobEndMaxNodeUsageRatio         *float64   `json:"before_job_end_max_node_usage_ratio,omitempty"`
	PostWindowDataComplete                bool       `json:"post_window_data_complete"`
	JobStart                              *time.Time `json:"job_start,omitempty"`
	JobEnd                                *time.Time `json:"job_end,omitempty"`
	JobFinalState                         string     `json:"job_final_state"`
	JobReason                             string     `json:"job_reason,omitempty"`
	FinalStateKnown                       bool       `json:"final_state_known"`
	TerminalStateKnown                    bool       `json:"terminal_state_known"`
	AlertWithinRecordedRun                *bool      `json:"alert_within_recorded_run,omitempty"`
	OOMTime                               *time.Time `json:"oom_time,omitempty"`
	Classification                        string     `json:"classification"`
	PredictedGrowthBytesAtAlert           float64    `json:"predicted_growth_bytes_at_alert"`
	AlertJobCgroupMemoryCurrentBytes      *float64   `json:"alert_job_cgroup_memory_current_bytes,omitempty"`
	Recent20mJobMemoryGrowthBytes         *float64   `json:"recent_20m_job_memory_growth_bytes,omitempty"`
	Recent20mJobGrowthSlopeBytesPerSecond *float64   `json:"recent_20m_job_growth_slope_bytes_per_second,omitempty"`
	Recent20mHistoryComplete              bool       `json:"recent_20m_history_complete"`
	RiskPointCount                        int        `json:"risk_point_count"`
	RiskLastTime                          time.Time  `json:"risk_last_time"`
	VmstatOOMKillBefore                   *float64   `json:"vmstat_oom_kill_before,omitempty"`
	VmstatOOMKillAfter                    *float64   `json:"vmstat_oom_kill_after,omitempty"`
	VmstatOOMKillDelta                    *float64   `json:"vmstat_oom_kill_delta,omitempty"`
	VmstatOOMKillIncreased                *bool      `json:"vmstat_oom_kill_increased,omitempty"`
	OOMCapturedBeforeEnd                  bool       `json:"oom_captured_before_end"`
	OOMLeadSeconds                        *float64   `json:"oom_lead_seconds,omitempty"`
	IdentityFallback                      bool       `json:"identity_fallback"`
}

type jobSummary struct {
	Cluster        string
	JobID          string
	User           string
	FirstAlert     time.Time
	Nodes          []string
	Classification string
	FinalState     string
	OOMTime        *time.Time
	AlertCount     int
	MaxPost60      *float64
}

type notificationDecision struct {
	At                   time.Time `json:"at"`
	Cluster              string    `json:"cluster"`
	Instance             string    `json:"instance,omitempty"`
	Node                 string    `json:"node,omitempty"`
	User                 string    `json:"user"`
	JobID                string    `json:"job_id"`
	PredictedGrowthBytes float64   `json:"predicted_growth_bytes"`
	NodeMemoryUsageRatio *float64  `json:"node_memory_usage_ratio,omitempty"`
}

type notificationBatch struct {
	At       time.Time `json:"at"`
	Cluster  string    `json:"cluster"`
	User     string    `json:"user"`
	JobCount int       `json:"job_count"`
	JobIDs   []string  `json:"job_ids"`
}

type ruleReport struct {
	ObservationWindow        string                 `json:"observation_window"`
	PredictionHorizon        string                 `json:"prediction_horizon"`
	RawRiskSamples           int                    `json:"raw_risk_samples"`
	InvalidRiskSamples       int                    `json:"invalid_risk_samples"`
	InvalidRiskReasons       map[string]int         `json:"invalid_risk_reasons"`
	DedupedRiskSamples       int                    `json:"deduped_risk_samples"`
	NodeJobRiskEvents        int                    `json:"node_job_risk_events"`
	UniqueRiskJobs           int                    `json:"unique_risk_jobs"`
	ValidRunningRiskEvents   int                    `json:"valid_running_risk_events"`
	ValidRunningRiskJobs     int                    `json:"valid_running_risk_jobs"`
	TheoreticalNotifications int                    `json:"theoretical_notifications"`
	NotificationBatches      int                    `json:"notification_batches"`
	CategoryEventCounts      map[string]int         `json:"category_event_counts"`
	CategoryJobCounts        map[string]int         `json:"category_job_counts"`
	Events                   []eventReport          `json:"events"`
	JobSummaries             []jobSummary           `json:"job_summaries"`
	Notifications            []notificationDecision `json:"notifications"`
	NotificationBatchList    []notificationBatch    `json:"notification_batches_detail"`
	CapturedOOMJobs          int                    `json:"captured_oom_jobs"`
	MissedOOMJobs            int                    `json:"missed_oom_jobs"`
	KnownOOMJobs             int                    `json:"known_oom_jobs"`
	OOMCaptureRate           float64                `json:"oom_capture_rate"`
	MedianLeadSeconds        *float64               `json:"median_lead_seconds,omitempty"`
	P90LeadSeconds           *float64               `json:"p90_lead_seconds,omitempty"`
	LongLeadCases            []leadCase             `json:"long_lead_cases"`
}

type leadCase struct {
	Cluster             string    `json:"cluster"`
	JobID               string    `json:"job_id"`
	User                string    `json:"user"`
	Node                string    `json:"node"`
	AlertTime           time.Time `json:"alert_time"`
	OOMTime             time.Time `json:"oom_time"`
	LeadSeconds         float64   `json:"lead_seconds"`
	AlertNodeUsageRatio *float64  `json:"alert_node_usage_ratio,omitempty"`
	NodeUsageAtOOM      *float64  `json:"node_usage_at_oom,omitempty"`
	NodeMaxBeforeOOM    *float64  `json:"node_max_before_oom,omitempty"`
	Post60Max           *float64  `json:"post_60m_max,omitempty"`
	RiskPointCount      int       `json:"risk_point_count"`
	RiskSpanSeconds     float64   `json:"risk_span_seconds"`
	VmstatOOMKillDelta  *float64  `json:"vmstat_oom_kill_delta,omitempty"`
	Interpretation      string    `json:"interpretation"`
}

type oomReverseReport struct {
	TotalOOMJobs              int            `json:"total_oom_jobs"`
	OldCaptured               int            `json:"old_captured"`
	OldMissed                 int            `json:"old_missed"`
	OldCaptureRate            float64        `json:"old_capture_rate"`
	CurrentCaptured           int            `json:"current_captured"`
	CurrentMissed             int            `json:"current_missed"`
	CurrentCaptureRate        float64        `json:"current_capture_rate"`
	OldAndCurrentCaptured     int            `json:"old_and_current_captured"`
	OnlyOldCaptured           int            `json:"only_old_captured"`
	OnlyCurrentCaptured       int            `json:"only_current_captured"`
	NodeReached95BeforeOOM    int            `json:"node_reached_95_before_oom"`
	NodeNotReached95BeforeOOM int            `json:"node_not_reached_95_before_oom"`
	NodeReached95Unknown      int            `json:"node_reached_95_unknown"`
	VmstatIncreased           int            `json:"vmstat_increased"`
	VmstatNoIncrease          int            `json:"vmstat_no_increase"`
	VmstatUnknown             int            `json:"vmstat_unknown"`
	Jobs                      []oomJobReport `json:"jobs"`
}

type oomJobReport struct {
	Cluster                 string     `json:"cluster"`
	JobID                   string     `json:"job_id"`
	User                    string     `json:"user"`
	OOMTime                 time.Time  `json:"oom_time"`
	Nodes                   []string   `json:"nodes"`
	OldAlertTime            *time.Time `json:"old_alert_time,omitempty"`
	CurrentAlertTime        *time.Time `json:"current_alert_time,omitempty"`
	OldLeadSeconds          *float64   `json:"old_lead_seconds,omitempty"`
	CurrentLeadSeconds      *float64   `json:"current_lead_seconds,omitempty"`
	OldCaptured             bool       `json:"old_captured"`
	CurrentCaptured         bool       `json:"current_captured"`
	NodeMaxBeforeOOM        *float64   `json:"node_max_before_oom,omitempty"`
	NodeReached95           *bool      `json:"node_reached95,omitempty"`
	NodeObservationComplete bool       `json:"node_observation_complete"`
	VmstatDelta             *float64   `json:"vmstat_delta,omitempty"`
	VmstatIncreased         *bool      `json:"vmstat_increased,omitempty"`
}

type nodeOOMJobEvidence struct {
	Cluster                  string     `json:"cluster"`
	Instance                 string     `json:"instance"`
	Node                     string     `json:"node"`
	JobID                    string     `json:"job_id"`
	InternalJobID            string     `json:"internal_job_id,omitempty"`
	ArrayDisplayID           string     `json:"array_display_id,omitempty"`
	User                     string     `json:"user"`
	JobRecordKnown           bool       `json:"job_record_known"`
	JobStart                 *time.Time `json:"job_start,omitempty"`
	JobEnd                   *time.Time `json:"job_end,omitempty"`
	FinalState               string     `json:"final_state,omitempty"`
	StateCategory            string     `json:"state_category"`
	CgroupMemoryBeforeBytes  *float64   `json:"cgroup_memory_before_bytes,omitempty"`
	CgroupMemoryPostMinBytes *float64   `json:"cgroup_memory_post_min_bytes,omitempty"`
	CgroupMemoryDropBytes    *float64   `json:"cgroup_memory_drop_bytes,omitempty"`
	CgroupMemoryDropRatio    *float64   `json:"cgroup_memory_drop_ratio,omitempty"`
	CgroupWindowComplete     bool       `json:"cgroup_window_complete"`
	JobEndedNearIncident     bool       `json:"job_ended_near_incident"`
	CgroupDropEvidence       bool       `json:"cgroup_drop_evidence"`
	AbnormalEndEvidence      bool       `json:"abnormal_end_evidence"`
	NormalCompleted          bool       `json:"normal_completed"`
	CoLocatedOnly            bool       `json:"co_located_only"`
	StrongAttribution        bool       `json:"strong_attribution"`
	AttributionClass         string     `json:"attribution_class"`
	ProbableNodeOOM          bool       `json:"probable_node_oom"`
	Evidence                 string     `json:"evidence"`
}

type nodeOOMIncident struct {
	Cluster               string               `json:"cluster"`
	Instance              string               `json:"instance"`
	Node                  string               `json:"node"`
	At                    time.Time            `json:"event_time"`
	CounterBefore         float64              `json:"counter_before"`
	CounterAfter          float64              `json:"counter_after"`
	CounterDelta          float64              `json:"counter_delta"`
	CounterIncrementTimes []time.Time          `json:"counter_increment_times"`
	PrePressurePeakRatio  *float64             `json:"oom_before_node_peak_ratio,omitempty"`
	PrePressureBand       string               `json:"oom_before_node_pressure_band"`
	Post30mMinRatio       *float64             `json:"post_30m_node_min_ratio,omitempty"`
	NodeDropRatio         *float64             `json:"node_drop_ratio,omitempty"`
	NodeDropAtLeast5pp    bool                 `json:"node_drop_at_least_5pp"`
	NodeDropAtLeast10pp   bool                 `json:"node_drop_at_least_10pp"`
	PreWindowComplete     bool                 `json:"pre_window_complete"`
	PostWindowComplete    bool                 `json:"post_window_complete"`
	StrongNodeEvidence    bool                 `json:"strong_node_evidence"`
	Classification        string               `json:"classification"`
	AssociatedJobs        []nodeOOMJobEvidence `json:"associated_jobs"`
}

type probableNodeOOMJob struct {
	Cluster             string               `json:"cluster"`
	JobID               string               `json:"job_id"`
	User                string               `json:"user"`
	FinalState          string               `json:"final_state,omitempty"`
	StateCategory       string               `json:"state_category"`
	Nodes               []string             `json:"nodes"`
	IncidentCount       int                  `json:"incident_count"`
	FirstIncidentTime   time.Time            `json:"first_incident_time"`
	LastIncidentTime    time.Time            `json:"last_incident_time"`
	NodePeakMaxRatio    float64              `json:"node_peak_max_ratio"`
	NodeDropMaxRatio    float64              `json:"node_drop_max_ratio"`
	CgroupDropMaxBytes  float64              `json:"cgroup_drop_max_bytes"`
	CgroupDropMaxRatio  float64              `json:"cgroup_drop_max_ratio"`
	SlurmOUTOFMEMORY    bool                 `json:"slurm_out_of_memory"`
	CgroupDropEvidence  bool                 `json:"cgroup_drop_evidence"`
	AbnormalEndEvidence bool                 `json:"abnormal_end_evidence"`
	NormalCompleted     bool                 `json:"normal_completed"`
	CoLocatedOnly       bool                 `json:"co_located_only"`
	StrongAttribution   bool                 `json:"strong_attribution"`
	AttributionClass    string               `json:"attribution_class"`
	BaselineCaptured    bool                 `json:"baseline_captured"`
	BaselineAlertTime   *time.Time           `json:"baseline_alert_time,omitempty"`
	B5GiBCaptured       bool                 `json:"b5gib_captured"`
	B5GiBAlertTime      *time.Time           `json:"b5gib_alert_time,omitempty"`
	B5Node90Captured    bool                 `json:"b5gib_or_node_ge_90pct_captured"`
	B5Node90AlertTime   *time.Time           `json:"b5gib_or_node_ge_90pct_alert_time,omitempty"`
	B5Node95Captured    bool                 `json:"b5gib_or_node_ge_95pct_captured"`
	B5Node95AlertTime   *time.Time           `json:"b5gib_or_node_ge_95pct_alert_time,omitempty"`
	Evidence            []nodeOOMJobEvidence `json:"evidence"`
}

type oomRuleEfficiency struct {
	Rule                                    string   `json:"rule"`
	RiskJobIDs                              int      `json:"risk_job_ids"`
	TheoreticalNotifications                int      `json:"theoretical_notifications"`
	NotificationBatches                     int      `json:"notification_batches"`
	ConfirmedSlurmOOMTotal                  int      `json:"confirmed_slurm_oom_total"`
	ConfirmedSlurmOOMCaptured               int      `json:"confirmed_slurm_oom_captured"`
	HighRiskWarningJobs                     int      `json:"high_risk_warning_jobs"`
	PotentialFalsePositiveJobs              int      `json:"potential_false_positive_jobs"`
	APlusBEffectiveRiskJobs                 int      `json:"a_plus_b_effective_risk_jobs"`
	ProbableNodeOOMJobs                     int      `json:"probable_node_oom_jobs"`
	ProbableNodeOOMCaptured                 int      `json:"probable_node_oom_captured"`
	StrongAttributionProbableJobs           int      `json:"strong_attribution_probable_jobs"`
	StrongAttributionProbableCaptured       int      `json:"strong_attribution_probable_captured"`
	WeakAttributionProbableJobs             int      `json:"weak_attribution_probable_jobs"`
	WeakAttributionProbableCaptured         int      `json:"weak_attribution_probable_captured"`
	CombinedEffectiveJobs                   int      `json:"combined_effective_jobs"`
	CombinedEffectiveJobsCaptured           int      `json:"combined_effective_jobs_captured"`
	NotificationBatchesPerCapturedSlurmOOM  float64  `json:"notification_batches_per_captured_slurm_oom"`
	NotificationBatchesPerCapturedAPlusB    float64  `json:"notification_batches_per_captured_a_plus_b"`
	NotificationBatchesPerCapturedProbable  float64  `json:"notification_batches_per_captured_probable_node_oom"`
	NotificationBatchesPerCapturedEffective float64  `json:"notification_batches_per_captured_effective_event"`
	MedianLeadSeconds                       *float64 `json:"median_lead_seconds,omitempty"`
	P90LeadSeconds                          *float64 `json:"p90_lead_seconds,omitempty"`
}

type oomRuleComparison struct {
	ReplayWindow                      string            `json:"replay_window"`
	Baseline                          oomRuleEfficiency `json:"baseline_20m_20m"`
	B5GiB                             oomRuleEfficiency `json:"b5gib"`
	B5GiBOrNode90                     oomRuleEfficiency `json:"b5gib_or_node_usage_ge_90pct"`
	B5GiBOrNode95                     oomRuleEfficiency `json:"b5gib_or_node_usage_ge_95pct"`
	TheoreticalNotificationReduction  int               `json:"theoretical_notification_reduction"`
	NotificationBatchReduction        int               `json:"notification_batch_reduction"`
	NotificationBatchReductionPercent float64           `json:"notification_batch_reduction_percent"`
	AdditionalSlurmOOMMissed          int               `json:"additional_slurm_oom_missed"`
	B5ToNode90AdditionalBatches       int               `json:"b5_to_node90_additional_batches"`
	B5ToNode95AdditionalBatches       int               `json:"b5_to_node95_additional_batches"`
	B5ToNode90RecoveredSlurmOOM       int               `json:"b5_to_node90_recovered_slurm_oom"`
	B5ToNode95RecoveredSlurmOOM       int               `json:"b5_to_node95_recovered_slurm_oom"`
}

type nodeOOMReport struct {
	AnalysisWindow                        string               `json:"analysis_window"`
	ReadOnly                              bool                 `json:"read_only"`
	Heuristics                            map[string]string    `json:"heuristics"`
	CounterIncidentCount                  int                  `json:"counter_incident_count"`
	CounterIncidentsWithoutCompleteWindow int                  `json:"counter_incidents_without_complete_window"`
	Pressure90IncidentCount               int                  `json:"pressure_90_incident_count"`
	Pressure95IncidentCount               int                  `json:"pressure_95_incident_count"`
	StrongNodeIncidentCount               int                  `json:"strong_node_incident_count"`
	NodeDropAtLeast5ppCount               int                  `json:"node_drop_at_least_5pp_count"`
	NodeDropAtLeast10ppCount              int                  `json:"node_drop_at_least_10pp_count"`
	ProbableNodeOOMJobCount               int                  `json:"probable_node_oom_job_count"`
	ProbableNonSlurmOOMJobCount           int                  `json:"probable_non_slurm_oom_job_count"`
	ProbableJobsByState                   map[string]int       `json:"probable_jobs_by_state"`
	ProbableJobsByAttribution             map[string]int       `json:"probable_jobs_by_attribution"`
	ProbableJobsWithCgroupDrop            int                  `json:"probable_jobs_with_cgroup_drop"`
	ProbableJobsWithAbnormalEnd           int                  `json:"probable_jobs_with_abnormal_end"`
	ProbableJobsWithCgroupAndAbnormalEnd  int                  `json:"probable_jobs_with_cgroup_and_abnormal_end"`
	ProbableJobsCoLocatedOnly             int                  `json:"probable_jobs_co_located_only"`
	ProbableJobsNormalCompleted           int                  `json:"probable_jobs_normal_completed"`
	StrongAttributionProbableJobs         int                  `json:"strong_attribution_probable_jobs"`
	WeakAttributionProbableJobs           int                  `json:"weak_attribution_probable_jobs"`
	BaselineCapturedProbableNodeOOMJobs   int                  `json:"baseline_captured_probable_node_oom_jobs"`
	B5GiBCapturedProbableNodeOOMJobs      int                  `json:"b5gib_captured_probable_node_oom_jobs"`
	BaselineCapturedProbableNonSlurmJobs  int                  `json:"baseline_captured_probable_non_slurm_jobs"`
	B5GiBCapturedProbableNonSlurmJobs     int                  `json:"b5gib_captured_probable_non_slurm_jobs"`
	RuleComparison                        oomRuleComparison    `json:"rule_comparison"`
	Incidents                             []nodeOOMIncident    `json:"incidents"`
	ProbableJobs                          []probableNodeOOMJob `json:"probable_jobs"`
}

// oomGroundTruthReport is an offline-only classification of Slurm
// OUT_OF_MEMORY records.  It deliberately does not change the production OOM
// rule or notification path.  The report keeps node-level evidence separate
// from the Slurm accounting fact so a cgroup/job OOM is not silently treated
// as a node-wide memory exhaustion event.
type oomGroundTruthReport struct {
	AnalysisWindow       string                         `json:"analysis_window"`
	ReadOnly             bool                           `json:"read_only"`
	Population           int                            `json:"population"`
	ClassCounts          map[string]int                 `json:"class_counts"`
	ClassCountsByCluster map[string]map[string]int      `json:"class_counts_by_cluster"`
	Definitions          map[string]string              `json:"definitions"`
	TimeSemantics        map[string]string              `json:"time_semantics"`
	DataSources          map[string]string              `json:"data_sources"`
	MetadataCoverage     oomGroundTruthMetadataCoverage `json:"metadata_coverage"`
	EvidenceSummary      oomGroundTruthEvidenceSummary  `json:"evidence_summary"`
	LowAtMinus5Jobs      []oomGroundTruthLowPressureJob `json:"oom_minus5_below_60_jobs"`
	RuleComparisons      []oomGroundTruthRuleComparison `json:"rule_comparisons"`
	Jobs                 []oomGroundTruthJob            `json:"jobs"`
}

type oomGroundTruthMetadataCoverage struct {
	ReqMemPresent                 int  `json:"req_mem_present"`
	MemoryLimitSetKnown           int  `json:"memory_limit_set_known"`
	MemoryLimitSetTrue            int  `json:"memory_limit_set_true"`
	MemoryLimitSetFalse           int  `json:"memory_limit_set_false"`
	AllocatedMemoryBytesPresent   int  `json:"allocated_memory_bytes_present"`
	JobMemoryBytesPresent         int  `json:"job_memory_bytes_present"`
	CgroupHardLimitBytesAvailable bool `json:"cgroup_hard_limit_bytes_available"`
	AllocTRESAvailable            bool `json:"alloc_tres_available"`
}

type oomGroundTruthEvidenceSummary struct {
	NodeMappingComplete             int `json:"node_mapping_complete"`
	NodeMappingPartialOrAmbiguous   int `json:"node_mapping_partial_or_ambiguous"`
	Pre10mWindowComplete            int `json:"pre10m_window_complete"`
	Post30mWindowComplete           int `json:"post30m_window_complete"`
	VmstatBracketKnown              int `json:"vmstat_bracket_known"`
	VmstatIncreasedNearOOM          int `json:"vmstat_increased_near_oom"`
	NodePrePeakGE90                 int `json:"node_pre_peak_ge_90"`
	NodePrePeakGE95                 int `json:"node_pre_peak_ge_95"`
	NodeDropGE10pp                  int `json:"node_drop_ge_10pp"`
	CgroupSeriesAvailable           int `json:"cgroup_series_available"`
	CgroupDropGE10Percent           int `json:"cgroup_drop_ge_10_percent"`
	NearAnyNodeIncident             int `json:"near_any_node_incident"`
	NearStrongNodeIncident          int `json:"near_strong_node_incident"`
	OOMMinus5Below60                int `json:"oom_minus5_below_60"`
	OOMMinus5Below60WithHighPrePeak int `json:"oom_minus5_below_60_with_high_pre_peak"`
	OOMMinus5Below60WithVmstat      int `json:"oom_minus5_below_60_with_vmstat_increase"`
}

type oomGroundTruthLowPressureJob struct {
	Cluster                string    `json:"cluster"`
	JobID                  string    `json:"job_id"`
	User                   string    `json:"user"`
	OOMTime                time.Time `json:"oom_time"`
	Nodes                  []string  `json:"nodes"`
	AtMinus5MaxRatio       *float64  `json:"at_minus5_max_ratio,omitempty"`
	Pre10mPeakMaxRatio     *float64  `json:"pre10m_peak_max_ratio,omitempty"`
	Classification         string    `json:"classification"`
	ReqMem                 string    `json:"req_mem,omitempty"`
	MemoryLimitSet         *bool     `json:"memory_limit_set,omitempty"`
	AllocatedMemoryBytes   *float64  `json:"allocated_memory_bytes,omitempty"`
	NodeMappingComplete    bool      `json:"node_mapping_complete"`
	VmstatIncreasedNearOOM bool      `json:"vmstat_increased_near_oom"`
	NearStrongNodeIncident bool      `json:"near_strong_node_incident"`
	CgroupDropEvidence     bool      `json:"cgroup_drop_evidence"`
	FinalState             string    `json:"final_state"`
	Evidence               string    `json:"evidence"`
}

type oomGroundTruthRuleComparison struct {
	Rule                                  string  `json:"rule"`
	RiskJobIDs                            int     `json:"risk_job_ids"`
	TheoreticalNotifications              int     `json:"theoretical_notifications"`
	NotificationBatches                   int     `json:"notification_batches"`
	NodeGroundTruthJobs                   int     `json:"node_ground_truth_jobs"`
	NodeGroundTruthJobsInRiskSet          int     `json:"node_ground_truth_jobs_in_risk_set"`
	NodeGroundTruthJobsCaptured           int     `json:"node_ground_truth_jobs_captured"`
	NodeGroundTruthRecall                 float64 `json:"node_ground_truth_recall"`
	NodeGroundTruthPrecisionAmongRiskJobs float64 `json:"node_ground_truth_precision_among_risk_jobs"`
	NodeGroundTruthNotificationBatches    int     `json:"node_ground_truth_notification_batches"`
	NodeGroundTruthNotificationDecisions  int     `json:"node_ground_truth_notification_decisions"`
	NodeGroundTruthNotificationShare      float64 `json:"node_ground_truth_notification_share"`
	SlurmOOMJobs                          int     `json:"slurm_oom_jobs"`
	SlurmOOMJobsCaptured                  int     `json:"slurm_oom_jobs_captured"`
	SlurmOOMRecall                        float64 `json:"slurm_oom_recall"`
}

type oomGroundTruthJob struct {
	Cluster                     string                       `json:"cluster"`
	JobID                       string                       `json:"job_id"`
	User                        string                       `json:"user"`
	StartTime                   *time.Time                   `json:"start_time,omitempty"`
	EndTime                     *time.Time                   `json:"end_time,omitempty"`
	OOMTime                     time.Time                    `json:"oom_time"`
	OOMTimeSource               string                       `json:"oom_time_source"`
	OOMTimeExact                bool                         `json:"oom_time_exact"`
	FinalState                  string                       `json:"final_state"`
	Nodes                       []string                     `json:"nodes"`
	ReqMem                      string                       `json:"req_mem,omitempty"`
	MemoryLimitSet              *bool                        `json:"memory_limit_set,omitempty"`
	AllocatedMemoryBytes        *float64                     `json:"allocated_memory_bytes,omitempty"`
	JobMemoryBytes              *float64                     `json:"job_memory_bytes,omitempty"`
	NodeMappingComplete         bool                         `json:"node_mapping_complete"`
	NodeMappingReason           string                       `json:"node_mapping_reason"`
	AtMinus5MaxRatio            *float64                     `json:"at_minus5_max_ratio,omitempty"`
	AtMinus5AllNodesKnown       bool                         `json:"at_minus5_all_nodes_known"`
	Pre10mAllNodesComplete      bool                         `json:"pre10m_all_nodes_complete"`
	Post30mAllNodesComplete     bool                         `json:"post30m_all_nodes_complete"`
	Classification              string                       `json:"classification"`
	ClassificationReason        string                       `json:"classification_reason"`
	NearAnyNodeIncidentCount    int                          `json:"near_any_node_incident_count"`
	NearStrongNodeIncidentCount int                          `json:"near_strong_node_incident_count"`
	RuleAlertTimes              map[string]*time.Time        `json:"rule_alert_times,omitempty"`
	NodeEvidence                []oomGroundTruthNodeEvidence `json:"node_evidence"`
}

type oomGroundTruthNodeEvidence struct {
	Node                        string     `json:"node"`
	Instances                   []string   `json:"instances,omitempty"`
	Instance                    string     `json:"instance,omitempty"`
	MappingStatus               string     `json:"mapping_status"`
	AtMinus5Ratio               *float64   `json:"at_minus5_ratio,omitempty"`
	AtOOMRatio                  *float64   `json:"at_oom_ratio,omitempty"`
	Pre10mWindowComplete        bool       `json:"pre10m_window_complete"`
	Pre10mPeakRatio             *float64   `json:"pre10m_peak_ratio,omitempty"`
	Post10mWindowComplete       bool       `json:"post10m_window_complete"`
	Post10mMaxRatio             *float64   `json:"post10m_max_ratio,omitempty"`
	Post30mWindowComplete       bool       `json:"post30m_window_complete"`
	Post30mMaxRatio             *float64   `json:"post30m_max_ratio,omitempty"`
	Post30mMinRatio             *float64   `json:"post30m_min_ratio,omitempty"`
	Post60mWindowComplete       bool       `json:"post60m_window_complete"`
	Post60mMaxRatio             *float64   `json:"post60m_max_ratio,omitempty"`
	NodePrePeakGE90             bool       `json:"node_pre_peak_ge_90"`
	NodePrePeakGE95             bool       `json:"node_pre_peak_ge_95"`
	NodeDropRatio               *float64   `json:"node_drop_ratio,omitempty"`
	NodeDropGE10pp              bool       `json:"node_drop_ge_10pp"`
	VmstatBefore                *float64   `json:"vmstat_before,omitempty"`
	VmstatAfter                 *float64   `json:"vmstat_after,omitempty"`
	VmstatDelta                 *float64   `json:"vmstat_delta,omitempty"`
	VmstatBracketKnown          bool       `json:"vmstat_bracket_known"`
	VmstatIncreasedNearOOM      bool       `json:"vmstat_increased_near_oom"`
	CgroupSeriesAvailable       bool       `json:"cgroup_series_available"`
	CgroupMemoryBeforeBytes     *float64   `json:"cgroup_memory_before_bytes,omitempty"`
	CgroupMemoryPost30mMinBytes *float64   `json:"cgroup_memory_post30m_min_bytes,omitempty"`
	CgroupMemoryDropBytes       *float64   `json:"cgroup_memory_drop_bytes,omitempty"`
	CgroupMemoryDropRatio       *float64   `json:"cgroup_memory_drop_ratio,omitempty"`
	CgroupWindowComplete        bool       `json:"cgroup_window_complete"`
	CgroupDropEvidence          bool       `json:"cgroup_drop_evidence"`
	NearAnyNodeIncident         bool       `json:"near_any_node_incident"`
	NearStrongNodeIncident      bool       `json:"near_strong_node_incident"`
	NearestIncidentTime         *time.Time `json:"nearest_incident_time,omitempty"`
	NearestIncidentDeltaSeconds *float64   `json:"nearest_incident_delta_seconds,omitempty"`
	JobEndedAtOOMAnchor         bool       `json:"job_ended_at_oom_anchor"`
	Evidence                    []string   `json:"evidence"`
}

type diffCase struct {
	Cluster          string     `json:"cluster"`
	JobID            string     `json:"job_id"`
	User             string     `json:"user"`
	OldOnly          bool       `json:"old_only"`
	CurrentOnly      bool       `json:"current_only"`
	OldAlertTime     *time.Time `json:"old_alert_time,omitempty"`
	CurrentAlertTime *time.Time `json:"current_alert_time,omitempty"`
	FinalState       string     `json:"final_state"`
	OOMTime          *time.Time `json:"oom_time,omitempty"`
	Nodes            []string   `json:"nodes"`
	OldClass         string     `json:"old_class,omitempty"`
	CurrentClass     string     `json:"current_class,omitempty"`
	Interpretation   string     `json:"interpretation"`
}

type replayReport struct {
	GeneratedAt                   time.Time                           `json:"generated_at"`
	PrometheusURL                 string                              `json:"prometheus_url"`
	ReplayStart                   time.Time                           `json:"replay_start"`
	ReplayEnd                     time.Time                           `json:"replay_end"`
	ObservationEnd                time.Time                           `json:"observation_end"`
	EvaluationStep                string                              `json:"evaluation_step"`
	NodeStep                      string                              `json:"node_step"`
	DetectionSemantics            string                              `json:"detection_semantics"`
	DatabaseCoverage              string                              `json:"database_coverage"`
	Rules                         map[string]ruleReport               `json:"rules"`
	RuleVariants                  map[string]variantReport            `json:"rule_variants,omitempty"`
	OOMReverse                    oomReverseReport                    `json:"oom_reverse"`
	NodeOOM                       nodeOOMReport                       `json:"node_oom_analysis"`
	OOMGroundTruth                oomGroundTruthReport                `json:"oom_ground_truth"`
	B5MissAnalysis                b5MissAnalysisReport                `json:"b5gib_miss_analysis"`
	RiskStratification            riskStratificationReport            `json:"risk_stratification"`
	NotificationAnalysis          notificationAnalysisReport          `json:"notification_analysis"`
	NodeAudienceAnalysis          nodeAudienceAnalysisReport          `json:"node_audience_analysis"`
	NodeAudienceLifecycleAnalysis nodeAudienceLifecycleAnalysisReport `json:"node_audience_lifecycle_analysis"`
	NodeRiskNotificationAnalysis  nodeRiskNotificationAnalysisReport  `json:"node_risk_notification_analysis"`
	CriticalOnlyMissAnalysis      criticalOnlyMissAnalysisReport      `json:"critical_only_miss_analysis"`
	Differences                   []diffCase                          `json:"differences"`
}

type variantSpec struct {
	Name            string
	Description     string
	Kind            string
	Threshold       float64
	GrowthThreshold float64
}

type variantReport struct {
	Name                           string           `json:"name"`
	Description                    string           `json:"description"`
	Rule                           ruleReport       `json:"rule"`
	ExcludedRiskSamples            int              `json:"excluded_risk_samples"`
	ExcludedRiskJobs               int              `json:"excluded_risk_jobs"`
	ExclusionReasons               map[string]int   `json:"exclusion_reasons"`
	InsufficientHistorySamples     int              `json:"insufficient_history_samples"`
	InsufficientHistoryJobs        int              `json:"insufficient_history_jobs"`
	APlusBShare                    float64          `json:"a_plus_b_share"`
	BaselineRiskJobsReduction      int              `json:"baseline_risk_jobs_reduction"`
	BaselineNotificationReduction  int              `json:"baseline_notification_reduction"`
	BaselineBatchReduction         int              `json:"baseline_batch_reduction"`
	AdditionalOOMMissed            int              `json:"additional_oom_missed"`
	BaselineCapturedOOMDropped     []droppedOOMCase `json:"baseline_captured_oom_dropped"`
	TypicalPotentialFalsePositives []eventReport    `json:"typical_potential_false_positives"`
}

type droppedOOMCase struct {
	Cluster                               string    `json:"cluster"`
	JobID                                 string    `json:"job_id"`
	User                                  string    `json:"user"`
	Node                                  string    `json:"node"`
	BaselineAlertTime                     time.Time `json:"baseline_alert_time"`
	DropReason                            string    `json:"drop_reason"`
	AlertNodeMemoryUsageRatio             *float64  `json:"alert_node_memory_usage_ratio,omitempty"`
	AlertJobCgroupMemoryCurrentBytes      *float64  `json:"alert_job_cgroup_memory_current_bytes,omitempty"`
	Recent20mJobMemoryGrowthBytes         *float64  `json:"recent_20m_job_memory_growth_bytes,omitempty"`
	Recent20mJobGrowthSlopeBytesPerSecond *float64  `json:"recent_20m_job_growth_slope_bytes_per_second,omitempty"`
	Recent20mHistoryComplete              bool      `json:"recent_20m_history_complete"`
	PredictedGrowthBytes                  float64   `json:"predicted_growth_bytes"`
}

func main() {
	log.SetFlags(log.LstdFlags)
	promURL := flag.String("prometheus", envOr("PROMETHEUS_URL", "http://127.0.0.1:19090"), "Prometheus base URL")
	configPath := flag.String("config", "configs/scheduled-tasks/slurm_oom_risk_alert.json", "OOM task config")
	startText := flag.String("start", defaultStart, "replay start RFC3339")
	endText := flag.String("end", defaultEnd, "replay end RFC3339")
	observationText := flag.String("observation-end", defaultObservation, "end of follow-up node observations RFC3339")
	step := flag.Int("step", defaultStepSeconds, "risk evaluation step in seconds")
	nodeStep := flag.Int("node-step", defaultNodeStep, "node metric query step in seconds")
	output := flag.String("output", "", "optional JSON output path")
	flag.Parse()

	start, err := time.Parse(time.RFC3339, *startText)
	if err != nil {
		fatalf("invalid start: %v", err)
	}
	end, err := time.Parse(time.RFC3339, *endText)
	if err != nil {
		fatalf("invalid end: %v", err)
	}
	observationEnd, err := time.Parse(time.RFC3339, *observationText)
	if err != nil {
		fatalf("invalid observation-end: %v", err)
	}
	if !start.Before(end) || !end.Before(observationEnd) || *step <= 0 || *nodeStep <= 0 {
		fatalf("invalid replay interval or step")
	}

	configBytes, err := os.ReadFile(*configPath)
	if err != nil {
		fatalf("read config: %v", err)
	}
	var taskConfig replayConfig
	if err := json.Unmarshal(configBytes, &taskConfig); err != nil {
		fatalf("decode config: %v", err)
	}
	if strings.TrimSpace(taskConfig.Config.Query.RiskTemplate) == "" {
		fatalf("config has no risk_template")
	}
	for name, value := range map[string]string{
		"running_state_template":  taskConfig.Config.Query.RunningStateTemplate,
		"coverage_template":       taskConfig.Config.Query.CoverageTemplate,
		"current_memory_template": taskConfig.Config.Query.CurrentMemoryTemplate,
		"node_usage_template":     taskConfig.Config.Query.NodeUsageTemplate,
		"node_available_template": taskConfig.Config.Query.NodeAvailableTemplate,
	} {
		if strings.TrimSpace(value) == "" {
			fatalf("config has no %s", name)
		}
	}

	dsn := strings.TrimSpace(os.Getenv("POSTGRES_DSN"))
	if dsn == "" {
		fatalf("POSTGRES_DSN is required")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		fatalf("open postgres: %v", err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		fatalf("ping postgres: %v", err)
	}

	client := &http.Client{Timeout: 180 * time.Second}
	log.Printf("replay window %s to %s; follow-up through %s", start.UTC().Format(time.RFC3339), end.UTC().Format(time.RFC3339), observationEnd.UTC().Format(time.RFC3339))
	clusters, err := loadClusters(ctx, db)
	if err != nil {
		fatalf("load clusters: %v", err)
	}
	if len(clusters) == 0 {
		fatalf("no clusters found")
	}
	histories, err := loadJobRecords(ctx, db, false)
	if err != nil {
		fatalf("load histories: %v", err)
	}
	currents, err := loadJobRecords(ctx, db, true)
	if err != nil {
		fatalf("load currents: %v", err)
	}
	jobRecords := mergeJobRecords(histories, currents)
	log.Printf("loaded %d historical/current job identities", len(jobRecords))

	clusterCodes := make([]string, 0, len(clusters))
	for _, cluster := range clusters {
		clusterCodes = append(clusterCodes, cluster.code)
	}
	sort.Strings(clusterCodes)

	rules := []struct {
		Name    string
		Window  int
		Horizon int
	}{
		{Name: "old_10m_40m", Window: 600, Horizon: 2400},
		{Name: "current_20m_20m", Window: 1200, Horizon: 1200},
	}

	// The node-level observation and kernel OOM counter are queried independently
	// of the risk expression so classification never uses a job memory limit or
	// ReqMem as a proxy for node memory. The configured node usage/available
	// queries are also used to validate each historical risk sample below.
	nodeUsage := make(seriesIndex)
	nodeAvailable := make(seriesIndex)
	nodeOOMKill := make(seriesIndex)
	// Retain the current rule's cgroup samples for offline counterfactual
	// analysis. This is not used by the production executor.
	cgroupHistory := make(seriesIndex)
	cgroupSeriesHistory := make(cgroupSeriesIndex)
	for _, cluster := range clusterCodes {
		usageQuery := renderRiskQuery(taskConfig.Config.Query.NodeUsageTemplate, cluster, 0, 0)
		usageSeries, err := queryRange(ctx, client, *promURL, usageQuery, start.Add(-30*time.Minute), observationEnd, time.Duration(*nodeStep)*time.Second)
		if err != nil {
			fatalf("node usage query %s: %v", cluster, err)
		}
		mergeSeriesIndex(nodeUsage, cluster, usageSeries)
		availableQuery := renderRiskQuery(taskConfig.Config.Query.NodeAvailableTemplate, cluster, 0, 0)
		availableSeries, err := queryRange(ctx, client, *promURL, availableQuery, start.Add(-30*time.Minute), end, time.Duration(*nodeStep)*time.Second)
		if err != nil {
			fatalf("node available query %s: %v", cluster, err)
		}
		mergeSeriesIndex(nodeAvailable, cluster, availableSeries)
		counterQuery := fmt.Sprintf(`max by (instance) (node_ext_node_vmstat_oom_kill{cluster=%q})`, cluster)
		counterSeries, err := queryRange(ctx, client, *promURL, counterQuery, start.Add(-30*time.Minute), observationEnd, time.Duration(*nodeStep)*time.Second)
		if err != nil {
			fatalf("node OOM counter query %s: %v", cluster, err)
		}
		mergeSeriesIndex(nodeOOMKill, cluster, counterSeries)
		log.Printf("%s: loaded %d node usage series, %d node available series and %d node OOM counter series", cluster, countClusterSeries(nodeUsage, cluster), countClusterSeries(nodeAvailable, cluster), countClusterSeries(nodeOOMKill, cluster))
	}

	allRisk := make(map[string][]riskPoint, len(rules))
	rawRiskSamples := make(map[string]int, len(rules))
	invalidRiskSamples := make(map[string]int, len(rules))
	invalidRiskReasons := make(map[string]map[string]int, len(rules))
	for _, rule := range rules {
		var points []riskPoint
		reasons := map[string]int{}
		for _, cluster := range clusterCodes {
			queryStep := time.Duration(*step) * time.Second
			riskQuery := renderRiskQuery(taskConfig.Config.Query.RiskTemplate, cluster, rule.Window, rule.Horizon)
			riskSeries, err := queryRange(ctx, client, *promURL, riskQuery, start, end, queryStep)
			if err != nil {
				fatalf("risk query %s/%s: %v", rule.Name, cluster, err)
			}
			runningQuery := renderRiskQuery(taskConfig.Config.Query.RunningStateTemplate, cluster, rule.Window, rule.Horizon)
			runningSeries, err := queryRange(ctx, client, *promURL, runningQuery, start, end, queryStep)
			if err != nil {
				fatalf("running state query %s/%s: %v", rule.Name, cluster, err)
			}
			coverageQuery := renderRiskQuery(taskConfig.Config.Query.CoverageTemplate, cluster, rule.Window, rule.Horizon)
			coverageSeries, err := queryRange(ctx, client, *promURL, coverageQuery, start, end, queryStep)
			if err != nil {
				fatalf("coverage query %s/%s: %v", rule.Name, cluster, err)
			}
			currentMemoryQuery := renderRiskQuery(taskConfig.Config.Query.CurrentMemoryTemplate, cluster, rule.Window, rule.Horizon)
			memoryQueryStart := start
			memoryQueryEnd := end
			if rule.Name == "current_20m_20m" {
				memoryQueryStart = start.Add(-30 * time.Minute)
				// Follow-up cgroup samples are needed by the offline node-OOM
				// analysis.  This does not change either production query or the
				// risk points used by the replay.
				memoryQueryEnd = observationEnd
			}
			memoryQueryStep := queryStep
			if rule.Name == "current_20m_20m" {
				memoryQueryStep = time.Duration(*nodeStep) * time.Second
			}
			currentMemorySeries, err := queryRange(ctx, client, *promURL, currentMemoryQuery, memoryQueryStart, memoryQueryEnd, memoryQueryStep)
			if err != nil {
				fatalf("current memory query %s/%s: %v", rule.Name, cluster, err)
			}

			clusterPoints := riskPointsFromSeries(cluster, riskSeries)
			rawRiskSamples[rule.Name] += len(clusterPoints)
			runningIndex := runningStateIndexFromSeries(cluster, runningSeries)
			coverageIndex := metricIndexFromSeries(cluster, coverageSeries, func(labels map[string]string) string {
				return replayMetricKey(labels["instance"], labels["job_id"], labels["user"])
			})
			currentMemoryIndex := metricIndexFromSeries(cluster, currentMemorySeries, func(labels map[string]string) string {
				return replayMetricKey(labels["instance"], labels["job_id"], labels["user"])
			})
			if rule.Name == "current_20m_20m" {
				for key, values := range currentMemoryIndex {
					cgroupHistory[key] = append(cgroupHistory[key], values...)
				}
				appendCgroupSeriesIndex(cgroupSeriesHistory, cluster, currentMemorySeries)
			}
			validPoints, invalid, clusterReasons := filterReplayRiskPoints(clusterPoints, rule.Window, runningIndex, coverageIndex, currentMemoryIndex, nodeUsage, nodeAvailable)
			log.Printf("%s %s: %d raw risk samples, %d valid RUNNING/input samples, %d rejected", rule.Name, cluster, len(clusterPoints), len(validPoints), invalid)
			points = append(points, validPoints...)
			invalidRiskSamples[rule.Name] += invalid
			for reason, count := range clusterReasons {
				reasons[reason] += count
			}
		}
		allRisk[rule.Name] = points
		invalidRiskReasons[rule.Name] = reasons
	}

	normalizeSeriesIndex(cgroupHistory)
	normalizeCgroupSeriesIndex(cgroupSeriesHistory)
	reports := make(map[string]ruleReport, len(rules))
	for _, rule := range rules {
		reports[rule.Name] = analyzeRule(rule.Name, rawRiskSamples[rule.Name], allRisk[rule.Name], invalidRiskSamples[rule.Name], invalidRiskReasons[rule.Name], nodeUsage, nodeOOMKill, cgroupHistory, jobRecords, start, end, observationEnd)
	}
	// Variants are evaluated against exactly the current 20m/20m valid risk
	// points. They are offline reports only and never write state or invoke a
	// notification sender.
	variants := buildRuleVariants(allRisk["current_20m_20m"], reports["current_20m_20m"], nodeUsage, cgroupHistory, nodeOOMKill, jobRecords, start, end, observationEnd)
	oomReverse := analyzeOOMReverse(histories, reports, nodeUsage, nodeOOMKill, start, end)
	differences := compareJobSets(reports["old_10m_40m"], reports["current_20m_20m"], jobRecords)
	b5Rule := ruleReport{}
	b5Node90Rule := ruleReport{}
	b5Node95Rule := ruleReport{}
	if b5, ok := variants["B_predicted_growth_5GiB"]; ok {
		b5Rule = b5.Rule
	}
	if variant, ok := variants["B5GiB_or_node_usage_ge_90pct"]; ok {
		b5Node90Rule = variant.Rule
	}
	if variant, ok := variants["B5GiB_or_node_usage_ge_95pct"]; ok {
		b5Node95Rule = variant.Rule
	}
	nodeOOM := analyzeNodeOOM(nodeUsage, nodeOOMKill, cgroupSeriesHistory, jobRecords, reports["current_20m_20m"], b5Rule, b5Node90Rule, b5Node95Rule, start, end, observationEnd)
	groundTruthRules := map[string]ruleReport{
		"old_10m_40m":                  reports["old_10m_40m"],
		"baseline_20m_20m":             reports["current_20m_20m"],
		"b5gib":                        b5Rule,
		"b5gib_or_node_usage_ge_95pct": b5Node95Rule,
	}
	oomGroundTruth := analyzeOOMGroundTruth(histories, nodeUsage, nodeOOMKill, cgroupHistory, cgroupSeriesHistory, nodeOOM.Incidents, groundTruthRules, start, end)
	b5MissAnalysis := analyzeB5Misses(oomGroundTruth, reports["current_20m_20m"], b5Rule, b5Node95Rule, nodeUsage, cgroupHistory, cgroupSeriesHistory, jobRecords, start, end)
	targetPoints, _ := selectVariantPoints(allRisk["current_20m_20m"], variantSpec{
		Name: "B5GiB_or_node_usage_ge_95pct", Kind: "predicted_growth_or_node_usage", Threshold: 0.95, GrowthThreshold: 5 * float64(1<<30),
	}, nodeUsage, cgroupHistory)
	b5Points, _ := selectVariantPoints(allRisk["current_20m_20m"], variantSpec{
		Name: "B_predicted_growth_5GiB", Kind: "predicted_growth", GrowthThreshold: 5 * float64(1<<30), Threshold: 5 * float64(1<<30),
	}, nodeUsage, cgroupHistory)
	riskStratification := analyzeRiskStratification(targetPoints, b5Node95Rule, nodeUsage, nodeAvailable, nodeOOMKill, cgroupHistory, cgroupSeriesHistory, jobRecords, start, end, observationEnd)
	notificationAnalysis := analyzeNotificationStrategies(targetPoints, nodeUsage, jobRecords, start, end)
	nodeAudienceAnalysis := analyzeNodeAudienceVariants(map[string][]riskPoint{
		"B_predicted_growth_5GiB":      b5Points,
		"B5GiB_or_node_usage_ge_95pct": targetPoints,
	}, nodeUsage, cgroupSeriesHistory, jobRecords, oomGroundTruth, map[string]int{
		"B_predicted_growth_5GiB":      b5Rule.NotificationBatches,
		"B5GiB_or_node_usage_ge_95pct": b5Node95Rule.NotificationBatches,
	}, start, end)
	nodeAudienceLifecycleAnalysis := analyzeNodeAudienceLifecycleVariants(map[string][]riskPoint{
		"B_predicted_growth_5GiB":      b5Points,
		"B5GiB_or_node_usage_ge_95pct": targetPoints,
	}, nodeUsage, cgroupSeriesHistory, jobRecords, oomGroundTruth, nodeAudienceAnalysis, start, end)
	nodeRiskNotificationAnalysis := analyzeNodeRiskNotificationStrategies(map[string][]riskPoint{
		"B_predicted_growth_5GiB":      b5Points,
		"B5GiB_or_node_usage_ge_95pct": targetPoints,
	}, nodeUsage, nodeAvailable, cgroupSeriesHistory, jobRecords, oomGroundTruth, start, end)
	criticalOnlyMissAnalysis := analyzeCriticalOnlyMisses(targetPoints, nodeUsage, nodeAvailable, nodeOOMKill, cgroupSeriesHistory, jobRecords, oomGroundTruth, start, end)

	report := replayReport{
		GeneratedAt: time.Now().UTC(), PrometheusURL: *promURL,
		ReplayStart: start.UTC(), ReplayEnd: end.UTC(), ObservationEnd: observationEnd.UTC(),
		EvaluationStep:     (time.Duration(*step) * time.Second).String(),
		NodeStep:           (time.Duration(*nodeStep) * time.Second).String(),
		DetectionSemantics: "risk query unchanged except observation_window/prediction_horizon; node usage from node_ext_node_memory_usage_ratio; high-risk classification >=0.95; Slurm OUT_OF_MEMORY from accounting is the primary job fact; node_ext_node_vmstat_oom_kill is node-level auxiliary evidence; reverse node max is observed from replay-window/job start through OOM and is unknown when the complete relevant node window is unavailable; node-level probable OOM analysis is read-only and heuristic",
		DatabaseCoverage:   fmt.Sprintf("job_histories loaded=%d; fixed replay OOM jobs=%d", len(histories), countOOMInWindow(histories, start, end)),
		Rules:              reports, RuleVariants: variants, OOMReverse: oomReverse, NodeOOM: nodeOOM, OOMGroundTruth: oomGroundTruth, B5MissAnalysis: b5MissAnalysis, RiskStratification: riskStratification, NotificationAnalysis: notificationAnalysis, NodeAudienceAnalysis: nodeAudienceAnalysis, NodeAudienceLifecycleAnalysis: nodeAudienceLifecycleAnalysis, NodeRiskNotificationAnalysis: nodeRiskNotificationAnalysis, CriticalOnlyMissAnalysis: criticalOnlyMissAnalysis, Differences: differences,
	}

	if *output != "" {
		encoded, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			fatalf("encode report: %v", err)
		}
		if err := os.WriteFile(*output, encoded, 0o644); err != nil {
			fatalf("write report: %v", err)
		}
		log.Printf("wrote %s", *output)
	}
	printSummary(report)
}

type clusterInfo struct {
	id   int
	code string
}

func loadClusters(ctx context.Context, db *sql.DB) ([]clusterInfo, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, code FROM clusters ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []clusterInfo
	for rows.Next() {
		var item clusterInfo
		if err := rows.Scan(&item.id, &item.code); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func loadJobRecords(ctx context.Context, db *sql.DB, current bool) ([]jobRecord, error) {
	query := `SELECT c.id, c.code, h.job_id, h."user", h.start_time, h.end_observed_at, h.final_state, h.reason, h.labels->>'nodes', h.labels->>'req_mem', h.values->>'job.memory_limit_set', h.values->>'job.allocated_memory_bytes', h.values->>'job.memory_bytes' FROM job_histories h JOIN clusters c ON c.id=h.cluster_id`
	if current {
		query = `SELECT c.id, c.code, j.job_id, j."user", j.submit_time, j.last_observed_at, j.state, j.reason, j.labels->>'nodes', j.labels->>'req_mem', j.values->>'job.memory_limit_set', j.values->>'job.allocated_memory_bytes', j.values->>'job.memory_bytes' FROM job_currents j JOIN clusters c ON c.id=j.cluster_id WHERE j.active`
	}
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []jobRecord
	for rows.Next() {
		var item jobRecord
		var start, end sql.NullTime
		var nodes, reqMem, memoryLimitSet, allocatedMemory, jobMemory sql.NullString
		if err := rows.Scan(&item.ClusterID, &item.Cluster, &item.JobID, &item.User, &start, &end, &item.FinalState, &item.Reason, &nodes, &reqMem, &memoryLimitSet, &allocatedMemory, &jobMemory); err != nil {
			return nil, err
		}
		if start.Valid {
			item.Start = start.Time.UTC()
		}
		if end.Valid {
			item.End = end.Time.UTC()
		}
		if nodes.Valid {
			item.NodesSpec = nodes.String
		}
		if reqMem.Valid {
			item.ReqMem = strings.TrimSpace(reqMem.String)
		}
		if parsed, ok := parseOptionalBool(memoryLimitSet); ok {
			item.MemoryLimitSet = &parsed
		}
		if parsed, ok := parseOptionalFloat64(allocatedMemory); ok {
			item.AllocatedMemoryBytes = &parsed
		}
		if parsed, ok := parseOptionalFloat64(jobMemory); ok {
			item.JobMemoryBytes = &parsed
		}
		item.FromCurrent = current
		result = append(result, item)
	}
	return result, rows.Err()
}

func parseOptionalBool(value sql.NullString) (bool, bool) {
	if !value.Valid {
		return false, false
	}
	parsed, err := strconv.ParseBool(strings.TrimSpace(value.String))
	return parsed, err == nil
}

func parseOptionalFloat64(value sql.NullString) (float64, bool) {
	if !value.Valid {
		return 0, false
	}
	parsed, err := strconv.ParseFloat(strings.TrimSpace(value.String), 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return 0, false
	}
	return parsed, true
}

func mergeJobRecords(histories, currents []jobRecord) map[string]jobRecord {
	result := make(map[string]jobRecord, len(histories)+len(currents))
	for _, item := range currents {
		result[jobIdentity(item.Cluster, item.JobID)] = item
	}
	for _, item := range histories {
		result[jobIdentity(item.Cluster, item.JobID)] = item
	}
	return result
}

func jobIdentity(cluster, jobID string) string {
	return strings.TrimSpace(cluster) + "\x00" + strings.TrimSpace(jobID)
}

func renderRiskQuery(template, cluster string, window, horizon int) string {
	query := strings.ReplaceAll(template, "$cluster", escapePromQLString(cluster))
	query = strings.ReplaceAll(query, "${trend_window}", fmt.Sprintf("%ds", window))
	query = strings.ReplaceAll(query, "$forecast_seconds", strconv.Itoa(horizon))
	query = strings.ReplaceAll(query, "${memory_usage_threshold_ratio}", strconv.FormatFloat(thresholdRatio, 'f', -1, 64))
	return query
}

func escapePromQLString(value string) string {
	return strings.ReplaceAll(value, `"`, `\"`)
}

func queryRange(ctx context.Context, client *http.Client, baseURL, query string, start, end time.Time, step time.Duration) ([]prometheusSeries, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	merged := make(map[string]prometheusSeries)
	for cursor := start.UTC(); cursor.Before(end.UTC()); {
		chunkEnd := cursor.Add(24 * time.Hour)
		if chunkEnd.After(end.UTC()) {
			chunkEnd = end.UTC()
		}
		values := url.Values{}
		values.Set("query", query)
		values.Set("start", strconv.FormatFloat(float64(cursor.UnixNano())/1e9, 'f', 3, 64))
		values.Set("end", strconv.FormatFloat(float64(chunkEnd.UnixNano())/1e9, 'f', 3, 64))
		values.Set("step", strconv.FormatFloat(step.Seconds(), 'f', 0, 64))
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/v1/query_range?"+values.Encode(), nil)
		if err != nil {
			return nil, err
		}
		response, err := client.Do(request)
		if err != nil {
			return nil, err
		}
		body, readErr := io.ReadAll(response.Body)
		response.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return nil, fmt.Errorf("HTTP %s: %s", response.Status, strings.TrimSpace(string(body)))
		}
		var decoded prometheusResponse
		if err := json.Unmarshal(body, &decoded); err != nil {
			return nil, fmt.Errorf("decode Prometheus response: %w", err)
		}
		if decoded.Status != "success" {
			return nil, fmt.Errorf("Prometheus %s: %s", decoded.ErrorType, decoded.Error)
		}
		for _, series := range decoded.Data.Result {
			key := labelsKey(series.Metric)
			current, ok := merged[key]
			if !ok {
				current = prometheusSeries{Metric: series.Metric}
			}
			current.Values = append(current.Values, series.Values...)
			merged[key] = current
		}
		if !chunkEnd.Before(end.UTC()) {
			break
		}
		cursor = chunkEnd
	}
	result := make([]prometheusSeries, 0, len(merged))
	for _, item := range merged {
		sort.Slice(item.Values, func(i, j int) bool {
			return rawTimestamp(item.Values[i]) < rawTimestamp(item.Values[j])
		})
		unique := item.Values[:0]
		var last string
		for _, value := range item.Values {
			stamp := string(value[0])
			if stamp == last {
				continue
			}
			last = stamp
			unique = append(unique, value)
		}
		item.Values = unique
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool { return labelsKey(result[i].Metric) < labelsKey(result[j].Metric) })
	return result, nil
}

func labelsKey(labels map[string]string) string {
	keys := make([]string, 0, len(labels))
	for key := range labels {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var builder strings.Builder
	for _, key := range keys {
		builder.WriteString(key)
		builder.WriteByte('=')
		builder.WriteString(labels[key])
		builder.WriteByte('\x00')
	}
	return builder.String()
}

func rawTimestamp(value []json.RawMessage) float64 {
	if len(value) == 0 {
		return 0
	}
	var timestamp float64
	_ = json.Unmarshal(value[0], &timestamp)
	return timestamp
}

func parsePromSample(value []json.RawMessage) (sample, bool) {
	if len(value) < 2 {
		return sample{}, false
	}
	var timestamp float64
	if err := json.Unmarshal(value[0], &timestamp); err != nil || math.IsNaN(timestamp) || math.IsInf(timestamp, 0) {
		return sample{}, false
	}
	var text string
	if err := json.Unmarshal(value[1], &text); err != nil {
		return sample{}, false
	}
	number, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
		return sample{}, false
	}
	return sample{At: time.Unix(0, int64(timestamp*1e9)).UTC(), Value: number}, true
}

func riskPointsFromSeries(cluster string, series []prometheusSeries) []riskPoint {
	var result []riskPoint
	for _, item := range series {
		internal := strings.TrimSpace(item.Metric["job_id"])
		user := strings.TrimSpace(item.Metric["user"])
		instance := strings.TrimSpace(item.Metric["instance"])
		node := strings.TrimSpace(item.Metric["node"])
		displayed := displayedJobID(item.Metric)
		if internal == "" || user == "" || instance == "" || node == "" || displayed == "" {
			continue
		}
		for _, raw := range item.Values {
			parsed, ok := parsePromSample(raw)
			if !ok {
				continue
			}
			result = append(result, riskPoint{
				At: parsed.At, Cluster: cluster, Instance: instance, Node: node,
				JobID: displayed, User: user, InternalJobID: internal,
				ArrayDisplayID: strings.TrimSpace(item.Metric["array_display_id"]),
				PredictedBytes: parsed.Value,
			})
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].At != result[j].At {
			return result[i].At.Before(result[j].At)
		}
		if result[i].Cluster != result[j].Cluster {
			return result[i].Cluster < result[j].Cluster
		}
		if result[i].JobID != result[j].JobID {
			return result[i].JobID < result[j].JobID
		}
		return result[i].Instance < result[j].Instance
	})
	return result
}

func displayedJobID(labels map[string]string) string {
	if value := strings.TrimSpace(labels["array_display_id"]); value != "" {
		return value
	}
	arrayJob := strings.TrimSpace(labels["array_job_id"])
	arrayTask := strings.TrimSpace(labels["array_task_id"])
	if arrayJob != "" && arrayTask != "" {
		return arrayJob + "_" + arrayTask
	}
	return strings.TrimSpace(labels["job_id"])
}

func mergeSeriesIndex(index seriesIndex, cluster string, series []prometheusSeries) {
	for _, item := range series {
		instance := strings.TrimSpace(item.Metric["instance"])
		if instance == "" {
			continue
		}
		key := seriesKey(cluster, instance)
		for _, raw := range item.Values {
			parsed, ok := parsePromSample(raw)
			if ok {
				index[key] = append(index[key], parsed)
			}
		}
	}
	for key, values := range index {
		sort.Slice(values, func(i, j int) bool { return values[i].At.Before(values[j].At) })
		unique := values[:0]
		for _, value := range values {
			if len(unique) > 0 && unique[len(unique)-1].At.Equal(value.At) {
				unique[len(unique)-1] = value
				continue
			}
			unique = append(unique, value)
		}
		index[key] = unique
	}
}

func metricIndexFromSeries(cluster string, series []prometheusSeries, keyFunc func(map[string]string) string) seriesIndex {
	index := make(seriesIndex)
	for _, item := range series {
		rawKey := strings.TrimSpace(keyFunc(item.Metric))
		if rawKey == "" {
			continue
		}
		key := replayMetricKey(cluster, rawKey)
		for _, raw := range item.Values {
			parsed, ok := parsePromSample(raw)
			if ok {
				index[key] = append(index[key], parsed)
			}
		}
	}
	normalizeSeriesIndex(index)
	return index
}

func appendCgroupSeriesIndex(index cgroupSeriesIndex, cluster string, series []prometheusSeries) {
	for _, item := range series {
		internal := strings.TrimSpace(item.Metric["job_id"])
		instance := strings.TrimSpace(item.Metric["instance"])
		user := strings.TrimSpace(item.Metric["user"])
		if internal == "" || instance == "" || user == "" {
			continue
		}
		values := make([]sample, 0, len(item.Values))
		for _, raw := range item.Values {
			if parsed, ok := parsePromSample(raw); ok {
				values = append(values, parsed)
			}
		}
		if len(values) == 0 {
			continue
		}
		sort.Slice(values, func(i, j int) bool { return values[i].At.Before(values[j].At) })
		unique := values[:0]
		for _, value := range values {
			if len(unique) > 0 && unique[len(unique)-1].At.Equal(value.At) {
				unique[len(unique)-1] = value
				continue
			}
			unique = append(unique, value)
		}
		key := replayMetricKey(cluster, instance, user)
		index[key] = append(index[key], cgroupSeries{
			Cluster: cluster, Instance: instance, InternalJobID: internal,
			ArrayDisplayID: strings.TrimSpace(item.Metric["array_display_id"]), User: user,
			Values: unique,
		})
	}
}

func normalizeCgroupSeriesIndex(index cgroupSeriesIndex) {
	for key, values := range index {
		sort.Slice(values, func(i, j int) bool {
			if values[i].InternalJobID != values[j].InternalJobID {
				return values[i].InternalJobID < values[j].InternalJobID
			}
			return values[i].ArrayDisplayID < values[j].ArrayDisplayID
		})
		index[key] = values
	}
}

func runningStateIndexFromSeries(cluster string, series []prometheusSeries) runningStateIndex {
	index := make(runningStateIndex)
	for _, item := range series {
		jobID := displayedJobID(item.Metric)
		user := strings.TrimSpace(item.Metric["user"])
		jobName := strings.TrimSpace(item.Metric["job_name"])
		partition := strings.TrimSpace(item.Metric["partition"])
		if jobID == "" || user == "" || jobName == "" || partition == "" {
			continue
		}
		key := replayMetricKey(cluster, jobID, user)
		for _, raw := range item.Values {
			parsed, ok := parsePromSample(raw)
			if ok {
				index[key] = append(index[key], runningStateSample{Sample: parsed, JobID: jobID, User: user, JobName: jobName, Partition: partition})
			}
		}
	}
	for key, values := range index {
		sort.Slice(values, func(i, j int) bool { return values[i].Sample.At.Before(values[j].Sample.At) })
		index[key] = values
	}
	return index
}

func normalizeSeriesIndex(index seriesIndex) {
	for key, values := range index {
		sort.Slice(values, func(i, j int) bool { return values[i].At.Before(values[j].At) })
		unique := values[:0]
		for _, value := range values {
			if len(unique) > 0 && unique[len(unique)-1].At.Equal(value.At) {
				unique[len(unique)-1] = value
				continue
			}
			unique = append(unique, value)
		}
		index[key] = unique
	}
}

func replayMetricKey(parts ...string) string {
	trimmed := make([]string, len(parts))
	for index, part := range parts {
		trimmed[index] = strings.TrimSpace(part)
	}
	return strings.Join(trimmed, "\x00")
}

func runningStateAt(index runningStateIndex, cluster string, point riskPoint, maxAge time.Duration) bool {
	values := index[replayMetricKey(cluster, point.JobID, point.User)]
	if len(values) == 0 {
		return false
	}
	bestDistance := time.Duration(1<<63 - 1)
	bestAt := time.Time{}
	metadata := map[string]struct{}{}
	found := false
	for _, value := range values {
		distance := value.Sample.At.Sub(point.At)
		if distance < 0 {
			distance = -distance
		}
		if distance > maxAge || value.Sample.Value != 1 {
			continue
		}
		if !found || distance < bestDistance {
			found = true
			bestDistance = distance
			bestAt = value.Sample.At
			metadata = map[string]struct{}{value.JobName + "\x00" + value.Partition: {}}
			continue
		}
		if value.Sample.At.Equal(bestAt) {
			metadata[value.JobName+"\x00"+value.Partition] = struct{}{}
		}
	}
	return found && len(metadata) == 1
}

func filterReplayRiskPoints(points []riskPoint, windowSeconds int, running runningStateIndex, coverage, currentMemory, nodeUsage, nodeAvailable seriesIndex) ([]riskPoint, int, map[string]int) {
	const maxSampleAge = 180 * time.Second
	const historyTolerance = 60 * time.Second
	valid := make([]riskPoint, 0, len(points))
	reasons := map[string]int{}
	for _, point := range points {
		reason := ""
		if !runningStateAt(running, point.Cluster, point, maxSampleAge) {
			reason = "running_state_missing_stale_or_ambiguous"
		} else if coverageValue, ok := valueNear(coverage[replayMetricKey(point.Cluster, point.Instance, point.InternalJobID, point.User)], point.At, maxSampleAge); !ok || !replayHistorySufficient(coverageValue, point.At, windowSeconds, historyTolerance) {
			reason = "coverage_missing_stale_or_incomplete"
		} else if currentValue, ok := valueNear(currentMemory[replayMetricKey(point.Cluster, point.Instance, point.InternalJobID, point.User)], point.At, maxSampleAge); !ok || currentValue < 0 || math.IsNaN(currentValue) || math.IsInf(currentValue, 0) {
			reason = "current_memory_missing_stale_or_invalid"
		} else if usageValue, ok := valueNear(nodeUsage[seriesKey(point.Cluster, point.Instance)], point.At, maxSampleAge); !ok || usageValue < 0 || usageValue > 1 || math.IsNaN(usageValue) || math.IsInf(usageValue, 0) {
			reason = "node_usage_missing_stale_or_invalid"
		} else if availableValue, ok := valueNear(nodeAvailable[seriesKey(point.Cluster, point.Instance)], point.At, maxSampleAge); !ok || availableValue < 0 || math.IsNaN(availableValue) || math.IsInf(availableValue, 0) {
			reason = "node_available_missing_stale_or_invalid"
		}
		if reason != "" {
			reasons[reason]++
			continue
		}
		valid = append(valid, point)
	}
	invalid := 0
	for _, count := range reasons {
		invalid += count
	}
	return valid, invalid, reasons
}

func replayHistorySufficient(coverageValue float64, at time.Time, windowSeconds int, tolerance time.Duration) bool {
	if coverageValue <= 0 || math.IsNaN(coverageValue) || math.IsInf(coverageValue, 0) {
		return false
	}
	seconds := math.Trunc(coverageValue)
	if seconds <= 0 || seconds > float64(math.MaxInt64) {
		return false
	}
	earliest := time.Unix(int64(seconds), int64((coverageValue-seconds)*1e9)).UTC()
	if earliest.After(at.Add(30 * time.Second)) {
		return false
	}
	return !earliest.Before(at.Add(-time.Duration(windowSeconds)*time.Second + tolerance))
}

func seriesKey(cluster, instance string) string {
	return strings.TrimSpace(cluster) + "\x00" + strings.TrimSpace(instance)
}

func countClusterSeries(index seriesIndex, cluster string) int {
	prefix := strings.TrimSpace(cluster) + "\x00"
	count := 0
	for key := range index {
		if strings.HasPrefix(key, prefix) {
			count++
		}
	}
	return count
}

func analyzeRule(name string, rawRiskCount int, rawPoints []riskPoint, invalidRisk int, invalidReasons map[string]int, usage, oomCounter, cgroupHistory seriesIndex, records map[string]jobRecord, start, end, observationEnd time.Time) ruleReport {
	deduped := dedupeRiskPoints(rawPoints)
	events := buildRiskEvents(deduped)
	report := ruleReport{
		ObservationWindow: "10m",
		PredictionHorizon: "40m",
		RawRiskSamples:    rawRiskCount, InvalidRiskSamples: invalidRisk, InvalidRiskReasons: invalidReasons,
		DedupedRiskSamples: len(deduped), NodeJobRiskEvents: len(events),
		CategoryEventCounts: map[string]int{}, CategoryJobCounts: map[string]int{},
	}
	if name == "current_20m_20m" {
		report.ObservationWindow = "20m"
		report.PredictionHorizon = "20m"
	}

	jobEvents := make(map[string][]eventReport)
	validJobEvents := make(map[string]struct{})
	for _, event := range events {
		reportItem := buildEventReport(event, usage, oomCounter, cgroupHistory, records, start, end, observationEnd)
		report.Events = append(report.Events, reportItem)
		key := jobIdentity(event.Key.Cluster, event.Key.JobID)
		jobEvents[key] = append(jobEvents[key], reportItem)
		if reportItem.AlertWithinRecordedRun != nil && *reportItem.AlertWithinRecordedRun {
			report.ValidRunningRiskEvents++
			validJobEvents[key] = struct{}{}
		}
		report.CategoryEventCounts[reportItem.Classification]++
	}
	report.ValidRunningRiskJobs = len(validJobEvents)

	report.JobSummaries, report.CategoryJobCounts = buildJobSummaries(jobEvents, records)
	for range report.JobSummaries {
		report.UniqueRiskJobs++
	}
	report.Notifications, report.NotificationBatchList = simulateNotifications(deduped, records, usage)
	report.TheoreticalNotifications = len(report.Notifications)
	report.NotificationBatches = len(report.NotificationBatchList)

	// Capture and lead time are job-level, not one count per risk node.
	jobFirstOOMAlert := firstOOMAlerts(report.Events)
	leads := make([]float64, 0, len(jobFirstOOMAlert))
	for _, lead := range jobFirstOOMAlert {
		leads = append(leads, lead)
	}
	report.KnownOOMJobs = countOOMRecordsInWindow(records, start, end)
	report.CapturedOOMJobs = len(leads)
	report.MissedOOMJobs = report.KnownOOMJobs - report.CapturedOOMJobs
	if report.KnownOOMJobs > 0 {
		report.OOMCaptureRate = float64(report.CapturedOOMJobs) / float64(report.KnownOOMJobs)
	}
	if len(leads) > 0 {
		sort.Float64s(leads)
		median := percentile(leads, 0.50)
		p90 := percentile(leads, 0.90)
		report.MedianLeadSeconds = &median
		report.P90LeadSeconds = &p90
		report.LongLeadCases = buildLongLeadCases(report.Events, leads, usage, oomCounter)
	}
	return report
}

func dedupeRiskPoints(points []riskPoint) []riskPoint {
	result := make([]riskPoint, 0, len(points))
	seen := make(map[string]int, len(points))
	for _, point := range points {
		key := fmt.Sprintf("%s\x00%s\x00%s\x00%s\x00%s\x00%d", point.Cluster, point.Instance, point.Node, point.JobID, point.User, point.At.Unix())
		if index, ok := seen[key]; ok {
			if point.PredictedBytes > result[index].PredictedBytes {
				result[index] = point
			}
			continue
		}
		seen[key] = len(result)
		result = append(result, point)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].At.Before(result[j].At) })
	return result
}

func buildRiskEvents(points []riskPoint) []riskEvent {
	groups := make(map[nodeJobKey][]riskPoint)
	for _, point := range points {
		key := nodeJobKey{Cluster: point.Cluster, Instance: point.Instance, Node: point.Node, JobID: point.JobID, User: point.User}
		groups[key] = append(groups[key], point)
	}
	result := make([]riskEvent, 0, len(groups))
	for key, items := range groups {
		sort.Slice(items, func(i, j int) bool { return items[i].At.Before(items[j].At) })
		internalSet := map[string]struct{}{}
		for _, item := range items {
			internalSet[item.InternalJobID] = struct{}{}
		}
		internalIDs := make([]string, 0, len(internalSet))
		for internal := range internalSet {
			internalIDs = append(internalIDs, internal)
		}
		sort.Strings(internalIDs)
		result = append(result, riskEvent{Key: key, First: items[0], Last: items[len(items)-1].At, PointCount: len(items), InternalJobIDs: internalIDs})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].First.At != result[j].First.At {
			return result[i].First.At.Before(result[j].First.At)
		}
		if result[i].Key.Cluster != result[j].Key.Cluster {
			return result[i].Key.Cluster < result[j].Key.Cluster
		}
		return result[i].Key.JobID < result[j].Key.JobID
	})
	return result
}

func buildEventReport(event riskEvent, usage, oomCounter, cgroupHistory seriesIndex, records map[string]jobRecord, start, end, observationEnd time.Time) eventReport {
	item := eventReport{
		AlertTime: event.First.At, Cluster: event.Key.Cluster, Instance: event.Key.Instance, Node: event.Key.Node,
		JobID: event.Key.JobID, InternalJobID: event.First.InternalJobID, User: event.Key.User, PredictedGrowthBytesAtAlert: event.First.PredictedBytes,
		RiskPointCount: event.PointCount, RiskLastTime: event.Last,
	}
	usageSamples := usage[seriesKey(event.Key.Cluster, event.Key.Instance)]
	if value, ok := valueNear(usageSamples, event.First.At, 90*time.Second); ok {
		item.AlertNodeMemoryUsageRatio = &value
	}
	cgroupSamples := cgroupHistory[replayMetricKey(event.Key.Cluster, event.Key.Instance, event.First.InternalJobID, event.Key.User)]
	if value, ok := valueNear(cgroupSamples, event.First.At, 90*time.Second); ok {
		item.AlertJobCgroupMemoryCurrentBytes = &value
	}
	if growth, slope, complete := recentCgroupStats(cgroupSamples, event.First.At, 20*time.Minute); complete {
		item.Recent20mJobMemoryGrowthBytes = &growth
		item.Recent20mJobGrowthSlopeBytesPerSecond = &slope
		item.Recent20mHistoryComplete = true
	}
	windows := []time.Duration{10 * time.Minute, 20 * time.Minute, 40 * time.Minute, 60 * time.Minute}
	maxes := make([]*float64, len(windows))
	for index, window := range windows {
		value, complete := windowMax(usageSamples, event.First.At, event.First.At.Add(window))
		if complete {
			maxes[index] = &value
			item.PostWindowDataComplete = true
		}
	}
	item.After10mMaxNodeMemoryUsageRatio = maxes[0]
	item.After20mMaxNodeMemoryUsageRatio = maxes[1]
	item.After40mMaxNodeMemoryUsageRatio = maxes[2]
	item.After60mMaxNodeMemoryUsageRatio = maxes[3]
	if !item.PostWindowDataComplete {
		item.PostWindowDataComplete = false
	}

	record, fallback := findJobRecord(records, event.Key.Cluster, event.Key.JobID, event.First.InternalJobID)
	item.IdentityFallback = fallback
	if record.Cluster != "" {
		item.FinalStateKnown = !record.FromCurrent
		item.TerminalStateKnown = !record.FromCurrent && !record.End.IsZero()
		item.JobFinalState = strings.ToUpper(strings.TrimSpace(record.FinalState))
		item.JobReason = strings.TrimSpace(record.Reason)
		if !record.Start.IsZero() {
			item.JobStart = timePtr(record.Start)
		}
		within := true
		if !record.Start.IsZero() && event.First.At.Before(record.Start) {
			within = false
		}
		if !record.FromCurrent && !record.End.IsZero() && !event.First.At.Before(record.End) {
			within = false
		}
		item.AlertWithinRecordedRun = &within
		if !record.FromCurrent && !record.End.IsZero() {
			item.JobEnd = timePtr(record.End)
		}
		if item.JobFinalState == "OUT_OF_MEMORY" && !record.End.IsZero() {
			item.OOMTime = timePtr(record.End)
			item.OOMCapturedBeforeEnd = event.First.At.Before(record.End)
			if item.OOMCapturedBeforeEnd {
				lead := record.End.Sub(event.First.At).Seconds()
				item.OOMLeadSeconds = &lead
			}
		}
		if !record.FromCurrent && !record.End.IsZero() && event.First.At.Before(record.End) {
			if value, complete := windowMax(usageSamples, event.First.At, record.End); complete {
				item.BeforeJobEndMaxNodeUsageRatio = &value
			}
		}
	}
	item.Classification = classifyEvent(item)
	if item.OOMTime != nil {
		before, beforeOK := valueNear(oomCounter[seriesKey(event.Key.Cluster, event.Key.Instance)], item.OOMTime.Add(-10*time.Minute), 90*time.Second)
		after, afterOK := valueNear(oomCounter[seriesKey(event.Key.Cluster, event.Key.Instance)], item.OOMTime.Add(10*time.Minute), 90*time.Second)
		if beforeOK && afterOK {
			delta := after - before
			increased := delta > 0.0001
			item.VmstatOOMKillBefore = &before
			item.VmstatOOMKillAfter = &after
			item.VmstatOOMKillDelta = &delta
			item.VmstatOOMKillIncreased = &increased
		}
	}
	_ = start
	_ = end
	_ = observationEnd
	return item
}

func recentCgroupStats(values []sample, at time.Time, window time.Duration) (float64, float64, bool) {
	start := at.Add(-window)
	selected := make([]sample, 0)
	for _, value := range values {
		if !value.At.Before(start) && !value.At.After(at) {
			selected = append(selected, value)
		}
	}
	if !completeSampleWindow(selected, start, at, 90*time.Second, 6*time.Minute) {
		return 0, 0, false
	}
	growth := selected[len(selected)-1].Value - selected[0].Value
	slope, ok := linearSlope(selected)
	if !ok {
		return 0, 0, false
	}
	return growth, slope, true
}

func completeSampleWindow(values []sample, start, end time.Time, endpointTolerance, maxGap time.Duration) bool {
	if len(values) < 2 || !start.Before(end) {
		return false
	}
	if values[0].At.Sub(start) > endpointTolerance || end.Sub(values[len(values)-1].At) > endpointTolerance {
		return false
	}
	for index := 1; index < len(values); index++ {
		if values[index].At.Sub(values[index-1].At) > maxGap {
			return false
		}
	}
	return true
}

func linearSlope(values []sample) (float64, bool) {
	if len(values) < 2 {
		return 0, false
	}
	var sumX, sumY float64
	for _, value := range values {
		x := float64(value.At.UnixNano()) / 1e9
		sumX += x
		sumY += value.Value
	}
	meanX := sumX / float64(len(values))
	meanY := sumY / float64(len(values))
	var numerator, denominator float64
	for _, value := range values {
		x := float64(value.At.UnixNano())/1e9 - meanX
		y := value.Value - meanY
		numerator += x * y
		denominator += x * x
	}
	if denominator == 0 {
		return 0, false
	}
	slope := numerator / denominator
	if math.IsNaN(slope) || math.IsInf(slope, 0) {
		return 0, false
	}
	return slope, true
}

func buildRuleVariants(basePoints []riskPoint, baseline ruleReport, usage, cgroupHistory, oomCounter seriesIndex, records map[string]jobRecord, start, end, observationEnd time.Time) map[string]variantReport {
	const gib = float64(1 << 30)
	specs := []variantSpec{
		{Name: "A_complete_20m_history", Description: "Only retain points with a complete alert-prior 20-minute cgroup history; incomplete points are warmup/insufficient_history.", Kind: "complete_history"},
		{Name: "B_predicted_growth_1GiB", Description: "Keep the baseline node >60% rule and require predicted Job growth at alert >=1 GiB.", Kind: "predicted_growth", Threshold: 1 * gib},
		{Name: "B_predicted_growth_5GiB", Description: "Keep the baseline node >60% rule and require predicted Job growth at alert >=5 GiB.", Kind: "predicted_growth", Threshold: 5 * gib},
		{Name: "B_predicted_growth_10GiB", Description: "Keep the baseline node >60% rule and require predicted Job growth at alert >=10 GiB.", Kind: "predicted_growth", Threshold: 10 * gib},
		{Name: "B5GiB_or_node_usage_ge_90pct", Description: "Keep the baseline risk expression and require predicted Job growth >=5 GiB unless the current node usage is >=90%; the existing Job/node risk association remains required.", Kind: "predicted_growth_or_node_usage", Threshold: 0.90, GrowthThreshold: 5 * gib},
		{Name: "B5GiB_or_node_usage_ge_95pct", Description: "Keep the baseline risk expression and require predicted Job growth >=5 GiB unless the current node usage is >=95%; the existing Job/node risk association remains required.", Kind: "predicted_growth_or_node_usage", Threshold: 0.95, GrowthThreshold: 5 * gib},
		{Name: "C_two_consecutive_5m_hits", Description: "Only retain a risk point when the same displayed JobID also had a risk point in the immediately preceding 5-minute cycle.", Kind: "consecutive"},
		{Name: "D_node_usage_gt_70pct", Description: "Raise the node memory precondition from >60% to >70%; all other baseline conditions remain unchanged.", Kind: "node_usage", Threshold: 0.70},
		{Name: "D_node_usage_gt_75pct", Description: "Raise the node memory precondition from >60% to >75%; all other baseline conditions remain unchanged.", Kind: "node_usage", Threshold: 0.75},
		{Name: "D_node_usage_gt_80pct", Description: "Raise the node memory precondition from >60% to >80%; all other baseline conditions remain unchanged.", Kind: "node_usage", Threshold: 0.80},
		{Name: "E_dual_path_5GiB", Description: "High path: node >=80% with a complete positive Job trend; medium path: 60%<node<80% with complete positive trend and >=5 GiB actual 20-minute growth.", Kind: "dual_path", Threshold: 5 * gib},
		{Name: "E_dual_path_10GiB", Description: "High path: node >=80% with a complete positive Job trend; medium path: 60%<node<80% with complete positive trend and >=10 GiB actual 20-minute growth.", Kind: "dual_path", Threshold: 10 * gib},
	}
	result := make(map[string]variantReport, len(specs))
	for _, spec := range specs {
		selected, reasons := selectVariantPoints(basePoints, spec, usage, cgroupHistory)
		selectedJobs := pointJobSet(selected)
		excludedJobs := pointJobSet(basePoints)
		for key := range selectedJobs {
			delete(excludedJobs, key)
		}
		report := analyzeRule("current_20m_20m", len(basePoints), selected, len(basePoints)-len(selected), reasons, usage, oomCounter, cgroupHistory, records, start, end, observationEnd)
		item := variantReport{
			Name: spec.Name, Description: spec.Description, Rule: report,
			ExcludedRiskSamples: len(basePoints) - len(selected), ExcludedRiskJobs: len(excludedJobs),
			ExclusionReasons: reasons, InsufficientHistorySamples: reasons["insufficient_history"],
			InsufficientHistoryJobs:       countExcludedJobsByReason(basePoints, spec, usage, cgroupHistory, "insufficient_history"),
			BaselineRiskJobsReduction:     baseline.UniqueRiskJobs - report.UniqueRiskJobs,
			BaselineNotificationReduction: baseline.TheoreticalNotifications - report.TheoreticalNotifications,
			BaselineBatchReduction:        baseline.NotificationBatches - report.NotificationBatches,
			AdditionalOOMMissed:           report.MissedOOMJobs - baseline.MissedOOMJobs,
		}
		denominator := report.UniqueRiskJobs
		if denominator > 0 {
			item.APlusBShare = float64(report.CategoryJobCounts["A. Confirmed OOM"]+report.CategoryJobCounts["B. High-risk warning"]) / float64(denominator)
		}
		item.BaselineCapturedOOMDropped = droppedBaselineOOMCases(basePoints, baseline, report, spec, usage, cgroupHistory, records)
		item.TypicalPotentialFalsePositives = typicalFalsePositiveEvents(report.Events, report.JobSummaries, 10)
		result[spec.Name] = item
	}
	return result
}

func selectVariantPoints(points []riskPoint, spec variantSpec, usage, cgroupHistory seriesIndex) ([]riskPoint, map[string]int) {
	priorRisk := make(map[string]map[int64]struct{})
	if spec.Kind == "consecutive" {
		for _, point := range points {
			key := jobIdentity(point.Cluster, point.JobID)
			if priorRisk[key] == nil {
				priorRisk[key] = make(map[int64]struct{})
			}
			priorRisk[key][point.At.Unix()] = struct{}{}
		}
	}
	selected := make([]riskPoint, 0, len(points))
	reasons := make(map[string]int)
	for _, point := range points {
		allowed, reason := variantPointAllowed(point, spec, priorRisk, usage, cgroupHistory)
		if allowed {
			selected = append(selected, point)
		} else {
			reasons[reason]++
		}
	}
	return selected, reasons
}

func variantPointAllowed(point riskPoint, spec variantSpec, priorRisk map[string]map[int64]struct{}, usage, cgroupHistory seriesIndex) (bool, string) {
	if spec.Kind == "complete_history" {
		_, _, complete := recentCgroupStats(cgroupHistory[replayMetricKey(point.Cluster, point.Instance, point.InternalJobID, point.User)], point.At, 20*time.Minute)
		if !complete {
			return false, "insufficient_history"
		}
		return true, ""
	}
	if spec.Kind == "predicted_growth" {
		if point.PredictedBytes < spec.Threshold {
			return false, "predicted_growth_below_threshold"
		}
		return true, ""
	}
	if spec.Kind == "predicted_growth_or_node_usage" {
		value, ok := valueNear(usage[seriesKey(point.Cluster, point.Instance)], point.At, 90*time.Second)
		if !ok || math.IsNaN(value) || math.IsInf(value, 0) {
			return false, "node_usage_missing"
		}
		if point.PredictedBytes >= spec.GrowthThreshold || value >= spec.Threshold {
			return true, ""
		}
		return false, "predicted_growth_below_threshold_and_node_usage_below_threshold"
	}
	if spec.Kind == "consecutive" {
		key := jobIdentity(point.Cluster, point.JobID)
		if _, ok := priorRisk[key][point.At.Add(-5*time.Minute).Unix()]; !ok {
			return false, "no_previous_5m_risk_hit"
		}
		return true, ""
	}
	if spec.Kind == "node_usage" {
		value, ok := valueNear(usage[seriesKey(point.Cluster, point.Instance)], point.At, 90*time.Second)
		if !ok || math.IsNaN(value) || math.IsInf(value, 0) {
			return false, "node_usage_missing"
		}
		if value <= spec.Threshold {
			return false, "node_usage_below_threshold"
		}
		return true, ""
	}
	if spec.Kind == "dual_path" {
		value, ok := valueNear(usage[seriesKey(point.Cluster, point.Instance)], point.At, 90*time.Second)
		if !ok || math.IsNaN(value) || math.IsInf(value, 0) {
			return false, "node_usage_missing"
		}
		growth, slope, complete := recentCgroupStats(cgroupHistory[replayMetricKey(point.Cluster, point.Instance, point.InternalJobID, point.User)], point.At, 20*time.Minute)
		if !complete {
			return false, "insufficient_history"
		}
		if slope <= 0 {
			return false, "non_positive_actual_growth_slope"
		}
		if value >= 0.80 && point.PredictedBytes > 0 {
			return true, ""
		}
		if value > 0.60 && value < 0.80 && growth >= spec.Threshold {
			return true, ""
		}
		return false, "dual_path_condition_not_met"
	}
	return false, "unknown_variant"
}

func pointJobSet(points []riskPoint) map[string]struct{} {
	result := make(map[string]struct{})
	for _, point := range points {
		result[jobIdentity(point.Cluster, point.JobID)] = struct{}{}
	}
	return result
}

func countExcludedJobsByReason(points []riskPoint, spec variantSpec, usage, cgroupHistory seriesIndex, reason string) int {
	result := make(map[string]struct{})
	priorRisk := make(map[string]map[int64]struct{})
	if spec.Kind == "consecutive" {
		for _, point := range points {
			key := jobIdentity(point.Cluster, point.JobID)
			if priorRisk[key] == nil {
				priorRisk[key] = make(map[int64]struct{})
			}
			priorRisk[key][point.At.Unix()] = struct{}{}
		}
	}
	for _, point := range points {
		allowed, actualReason := variantPointAllowed(point, spec, priorRisk, usage, cgroupHistory)
		if !allowed && actualReason == reason {
			result[jobIdentity(point.Cluster, point.JobID)] = struct{}{}
		}
	}
	return len(result)
}

func droppedBaselineOOMCases(basePoints []riskPoint, baseline, variant ruleReport, spec variantSpec, usage, cgroupHistory seriesIndex, records map[string]jobRecord) []droppedOOMCase {
	baselineAlerts := earliestAlertsBeforeOOM(baseline.Events)
	variantAlerts := earliestAlertsBeforeOOM(variant.Events)
	var result []droppedOOMCase
	keys := make([]string, 0)
	for key := range baselineAlerts {
		if _, ok := variantAlerts[key]; !ok {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		alertAt := baselineAlerts[key]
		baselineEvent := findEventAt(baseline.Events, key, alertAt)
		point, pointOK := findRiskPointAt(basePoints, key, alertAt, baselineEvent)
		caseItem := droppedOOMCase{Cluster: baselineEvent.Cluster, JobID: baselineEvent.JobID, User: baselineEvent.User, Node: baselineEvent.Node, BaselineAlertTime: alertAt, PredictedGrowthBytes: baselineEvent.PredictedGrowthBytesAtAlert}
		if baselineEvent.Cluster == "" {
			caseItem.Cluster, caseItem.JobID = splitJobIdentity(key)
		}
		if baselineEvent.AlertNodeMemoryUsageRatio != nil {
			caseItem.AlertNodeMemoryUsageRatio = cloneFloat64(baselineEvent.AlertNodeMemoryUsageRatio)
		}
		caseItem.AlertJobCgroupMemoryCurrentBytes = cloneFloat64(baselineEvent.AlertJobCgroupMemoryCurrentBytes)
		caseItem.Recent20mJobMemoryGrowthBytes = cloneFloat64(baselineEvent.Recent20mJobMemoryGrowthBytes)
		caseItem.Recent20mJobGrowthSlopeBytesPerSecond = cloneFloat64(baselineEvent.Recent20mJobGrowthSlopeBytesPerSecond)
		caseItem.Recent20mHistoryComplete = baselineEvent.Recent20mHistoryComplete
		if pointOK {
			caseItem.PredictedGrowthBytes = point.PredictedBytes
			_, reason := variantPointAllowed(point, spec, buildPriorRisk(basePoints), usage, cgroupHistory)
			caseItem.DropReason = reason
		} else {
			caseItem.DropReason = "no_matching_baseline_risk_point"
		}
		if caseItem.DropReason == "" {
			caseItem.DropReason = "no_variant_eligible_risk_point_before_oom"
		}
		result = append(result, caseItem)
	}
	return result
}

func buildPriorRisk(points []riskPoint) map[string]map[int64]struct{} {
	result := make(map[string]map[int64]struct{})
	for _, point := range points {
		key := jobIdentity(point.Cluster, point.JobID)
		if result[key] == nil {
			result[key] = make(map[int64]struct{})
		}
		result[key][point.At.Unix()] = struct{}{}
	}
	return result
}

func findEventAt(events []eventReport, key string, at time.Time) eventReport {
	for _, item := range events {
		if jobIdentity(item.Cluster, item.JobID) == key && item.AlertTime.Equal(at) {
			return item
		}
	}
	for _, item := range events {
		if jobIdentity(item.Cluster, item.JobID) == key {
			return item
		}
	}
	return eventReport{}
}

func findRiskPointAt(points []riskPoint, key string, at time.Time, event eventReport) (riskPoint, bool) {
	var fallback riskPoint
	fallbackDistance := time.Duration(1<<63 - 1)
	found := false
	for _, point := range points {
		if jobIdentity(point.Cluster, point.JobID) != key || !point.At.Equal(at) {
			continue
		}
		if event.Instance != "" && point.Instance == event.Instance && event.Node != "" && point.Node == event.Node {
			return point, true
		}
		distance := absDuration(point.At.Sub(at))
		if !found || distance < fallbackDistance {
			fallback, fallbackDistance, found = point, distance, true
		}
	}
	return fallback, found
}

func splitJobIdentity(value string) (string, string) {
	parts := strings.SplitN(value, "\x00", 2)
	if len(parts) == 2 {
		return parts[0], parts[1]
	}
	return value, ""
}

func cloneFloat64(value *float64) *float64 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func typicalFalsePositiveEvents(events []eventReport, summaries []jobSummary, limit int) []eventReport {
	dJobs := make(map[string]struct{})
	for _, summary := range summaries {
		if summary.Classification == "D. Potential false positive" {
			dJobs[jobIdentity(summary.Cluster, summary.JobID)] = struct{}{}
		}
	}
	firstByJob := make(map[string]eventReport)
	for _, item := range events {
		key := jobIdentity(item.Cluster, item.JobID)
		if _, ok := dJobs[key]; !ok {
			continue
		}
		previous, ok := firstByJob[key]
		if !ok || item.AlertTime.Before(previous.AlertTime) {
			firstByJob[key] = item
		}
	}
	result := make([]eventReport, 0, len(firstByJob))
	for _, item := range firstByJob {
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool {
		left, leftOK := result[i].After60mMaxNodeMemoryUsageRatio, result[i].After60mMaxNodeMemoryUsageRatio != nil
		right, rightOK := result[j].After60mMaxNodeMemoryUsageRatio, result[j].After60mMaxNodeMemoryUsageRatio != nil
		if leftOK && rightOK && *left != *right {
			return *left < *right
		}
		if leftOK != rightOK {
			return leftOK
		}
		return result[i].PredictedGrowthBytesAtAlert > result[j].PredictedGrowthBytesAtAlert
	})
	if len(result) > limit {
		result = result[:limit]
	}
	return result
}

func classifyEvent(item eventReport) string {
	if item.AlertWithinRecordedRun != nil && !*item.AlertWithinRecordedRun {
		return "E. Unknown"
	}
	if item.JobFinalState == "OUT_OF_MEMORY" {
		if item.OOMCapturedBeforeEnd {
			return "A. Confirmed OOM"
		}
		return "E. Unknown"
	}
	if item.JobFinalState == "" || !item.FinalStateKnown || !item.TerminalStateKnown {
		return "E. Unknown"
	}
	if item.After60mMaxNodeMemoryUsageRatio == nil {
		return "E. Unknown"
	}
	if *item.After60mMaxNodeMemoryUsageRatio >= 0.95 {
		return "B. High-risk warning"
	}
	if *item.After60mMaxNodeMemoryUsageRatio >= 0.90 {
		return "C. Elevated warning"
	}
	return "D. Potential false positive"
}

func findJobRecord(records map[string]jobRecord, cluster, displayed, internal string) (jobRecord, bool) {
	if item, ok := records[jobIdentity(cluster, displayed)]; ok {
		return item, false
	}
	if internal != "" {
		if item, ok := records[jobIdentity(cluster, internal)]; ok {
			return item, true
		}
	}
	return jobRecord{}, false
}

func valueNear(values []sample, at time.Time, tolerance time.Duration) (float64, bool) {
	if len(values) == 0 {
		return 0, false
	}
	index := sort.Search(len(values), func(index int) bool { return !values[index].At.Before(at) })
	best := -1
	if index < len(values) {
		best = index
	}
	if index > 0 && (best < 0 || absDuration(values[index-1].At.Sub(at)) < absDuration(values[best].At.Sub(at))) {
		best = index - 1
	}
	if best < 0 {
		return 0, false
	}
	difference := values[best].At.Sub(at)
	if difference < 0 {
		difference = -difference
	}
	if difference > tolerance {
		return 0, false
	}
	return values[best].Value, true
}

func windowMax(values []sample, start, end time.Time) (float64, bool) {
	if len(values) == 0 || !start.Before(end) {
		return 0, false
	}
	var selected []sample
	for _, value := range values {
		if !value.At.Before(start) && !value.At.After(end) {
			selected = append(selected, value)
		}
	}
	if len(selected) < 2 {
		return 0, false
	}
	if selected[0].At.Sub(start) > 90*time.Second || end.Sub(selected[len(selected)-1].At) > 90*time.Second {
		return 0, false
	}
	for index := 1; index < len(selected); index++ {
		if selected[index].At.Sub(selected[index-1].At) > 3*time.Minute {
			return 0, false
		}
	}
	maximum := selected[0].Value
	for _, value := range selected[1:] {
		if value.Value > maximum {
			maximum = value.Value
		}
	}
	return maximum, true
}

func windowMinWithQuality(values []sample, start, end time.Time, endpointTolerance, maxGap time.Duration) (float64, bool) {
	if len(values) == 0 || !start.Before(end) {
		return 0, false
	}
	var selected []sample
	for _, value := range values {
		if !value.At.Before(start) && !value.At.After(end) {
			selected = append(selected, value)
		}
	}
	if len(selected) < 2 {
		return 0, false
	}
	if selected[0].At.Sub(start) > endpointTolerance || end.Sub(selected[len(selected)-1].At) > endpointTolerance {
		return 0, false
	}
	for index := 1; index < len(selected); index++ {
		if selected[index].At.Sub(selected[index-1].At) > maxGap {
			return 0, false
		}
	}
	minimum := selected[0].Value
	for _, value := range selected[1:] {
		if value.Value < minimum {
			minimum = value.Value
		}
	}
	return minimum, true
}

func buildJobSummaries(events map[string][]eventReport, records map[string]jobRecord) ([]jobSummary, map[string]int) {
	result := make([]jobSummary, 0, len(events))
	counts := map[string]int{}
	for key, items := range events {
		if len(items) == 0 {
			continue
		}
		sort.Slice(items, func(i, j int) bool { return items[i].AlertTime.Before(items[j].AlertTime) })
		first := items[0]
		summary := jobSummary{Cluster: first.Cluster, JobID: first.JobID, User: first.User, FirstAlert: first.AlertTime, FinalState: first.JobFinalState, AlertCount: len(items)}
		if first.OOMTime != nil {
			summary.OOMTime = first.OOMTime
		}
		if item, ok := records[jobIdentity(first.Cluster, first.JobID)]; ok {
			summary.FinalState = strings.ToUpper(strings.TrimSpace(item.FinalState))
			summary.Nodes = expandNodeList(item.NodesSpec)
		}
		for _, item := range items {
			if item.OOMTime != nil && summary.OOMTime == nil {
				summary.OOMTime = item.OOMTime
			}
			if item.After60mMaxNodeMemoryUsageRatio != nil && (summary.MaxPost60 == nil || *item.After60mMaxNodeMemoryUsageRatio > *summary.MaxPost60) {
				value := *item.After60mMaxNodeMemoryUsageRatio
				summary.MaxPost60 = &value
			}
			if item.Classification == "A. Confirmed OOM" {
				summary.Classification = item.Classification
			} else if summary.Classification != "A. Confirmed OOM" && item.Classification == "B. High-risk warning" {
				summary.Classification = item.Classification
			} else if summary.Classification == "" || (summary.Classification == "D. Potential false positive" && item.Classification == "C. Elevated warning") {
				summary.Classification = item.Classification
			}
		}
		if summary.Classification == "" {
			summary.Classification = "E. Unknown"
		}
		counts[summary.Classification]++
		result = append(result, summary)
		_ = key
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Cluster != result[j].Cluster {
			return result[i].Cluster < result[j].Cluster
		}
		return result[i].JobID < result[j].JobID
	})
	return result, counts
}

func simulateNotifications(points []riskPoint, records map[string]jobRecord, usage seriesIndex) ([]notificationDecision, []notificationBatch) {
	lastNotification := map[string]time.Time{}
	var decisions []notificationDecision
	for _, point := range points {
		if !riskPointWithinRecordedRun(point, records) {
			continue
		}
		key := jobIdentity(point.Cluster, point.JobID)
		last := lastNotification[key]
		if !last.IsZero() && point.At.Sub(last) < cooldown {
			continue
		}
		lastNotification[key] = point.At
		decision := notificationDecision{
			At: point.At, Cluster: point.Cluster, Instance: point.Instance, Node: point.Node,
			User: point.User, JobID: point.JobID, PredictedGrowthBytes: point.PredictedBytes,
		}
		if value, ok := valueNear(usage[seriesKey(point.Cluster, point.Instance)], point.At, 90*time.Second); ok && !math.IsNaN(value) && !math.IsInf(value, 0) {
			decision.NodeMemoryUsageRatio = nodeOOMFloatPtr(value)
		}
		decisions = append(decisions, decision)
	}
	batchMap := map[string]*notificationBatch{}
	for _, decision := range decisions {
		key := fmt.Sprintf("%s\x00%s\x00%s", decision.Cluster, decision.User, decision.At.Format(time.RFC3339))
		batch := batchMap[key]
		if batch == nil {
			batch = &notificationBatch{At: decision.At, Cluster: decision.Cluster, User: decision.User}
			batchMap[key] = batch
		}
		batch.JobCount++
		batch.JobIDs = append(batch.JobIDs, decision.JobID)
	}
	batches := make([]notificationBatch, 0, len(batchMap))
	for _, batch := range batchMap {
		sort.Strings(batch.JobIDs)
		batches = append(batches, *batch)
	}
	sort.Slice(batches, func(i, j int) bool { return batches[i].At.Before(batches[j].At) })
	return decisions, batches
}

func riskPointWithinRecordedRun(point riskPoint, records map[string]jobRecord) bool {
	record, _ := findJobRecord(records, point.Cluster, point.JobID, point.InternalJobID)
	if record.Cluster == "" {
		return false
	}
	if !record.Start.IsZero() && point.At.Before(record.Start) {
		return false
	}
	if !record.FromCurrent && !record.End.IsZero() && !point.At.Before(record.End) {
		return false
	}
	return true
}

func firstOOMAlerts(events []eventReport) map[string]float64 {
	result := map[string]float64{}
	for _, item := range events {
		if item.JobFinalState != "OUT_OF_MEMORY" || item.OOMTime == nil || !item.AlertTime.Before(*item.OOMTime) {
			continue
		}
		lead := item.OOMTime.Sub(item.AlertTime).Seconds()
		key := jobIdentity(item.Cluster, item.JobID)
		if previous, ok := result[key]; !ok || lead > previous {
			// The earliest alert has the largest lead; events are not necessarily
			// node-sorted, so retain the maximum positive lead per JobID.
			result[key] = lead
		}
	}
	return result
}

func buildLongLeadCases(events []eventReport, _ []float64, usage, oomCounter seriesIndex) []leadCase {
	byJob := map[string][]eventReport{}
	for _, item := range events {
		if item.JobFinalState != "OUT_OF_MEMORY" || item.OOMTime == nil || !item.AlertTime.Before(*item.OOMTime) {
			continue
		}
		byJob[jobIdentity(item.Cluster, item.JobID)] = append(byJob[jobIdentity(item.Cluster, item.JobID)], item)
	}
	var result []leadCase
	for _, items := range byJob {
		sort.Slice(items, func(i, j int) bool { return items[i].AlertTime.Before(items[j].AlertTime) })
		item := items[0]
		lead := item.OOMTime.Sub(item.AlertTime).Seconds()
		if lead < 6*60*60 {
			continue
		}
		rateSamples := usage[seriesKey(item.Cluster, item.Instance)]
		preMax, preComplete := windowMax(rateSamples, item.AlertTime, *item.OOMTime)
		atOOM, _ := valueNear(rateSamples, *item.OOMTime, 90*time.Second)
		var preMaxPtr, atOOMPtr *float64
		if preComplete {
			preMaxPtr = &preMax
		}
		if atOOM != 0 {
			atOOMPtr = &atOOM
		}
		counterValues := oomCounter[seriesKey(item.Cluster, item.Instance)]
		var counterDelta *float64
		before, beforeOK := valueNear(counterValues, item.OOMTime.Add(-10*time.Minute), 90*time.Second)
		after, afterOK := valueNear(counterValues, item.OOMTime.Add(10*time.Minute), 90*time.Second)
		if beforeOK && afterOK {
			delta := after - before
			counterDelta = &delta
		}
		interpretation := "long lead; requires cgroup trend samples to distinguish slow growth from repeated prediction"
		if preComplete && preMax >= 0.95 && item.AlertNodeMemoryUsageRatio != nil && math.Abs(preMax-*item.AlertNodeMemoryUsageRatio) < 0.02 {
			interpretation = "node stayed near a high plateau; likely persistent high-memory background, not proof of Job OOM causality"
		} else if preComplete && item.AlertNodeMemoryUsageRatio != nil && preMax-*item.AlertNodeMemoryUsageRatio >= 0.02 {
			interpretation = "node usage rose during lead; consistent with gradual pressure increase, but not sufficient to prove the Job was the cause"
		}
		result = append(result, leadCase{Cluster: item.Cluster, JobID: item.JobID, User: item.User, Node: item.Node, AlertTime: item.AlertTime, OOMTime: *item.OOMTime, LeadSeconds: lead, AlertNodeUsageRatio: item.AlertNodeMemoryUsageRatio, NodeUsageAtOOM: atOOMPtr, NodeMaxBeforeOOM: preMaxPtr, Post60Max: item.After60mMaxNodeMemoryUsageRatio, RiskPointCount: item.RiskPointCount, RiskSpanSeconds: item.RiskLastTime.Sub(item.AlertTime).Seconds(), VmstatOOMKillDelta: counterDelta, Interpretation: interpretation})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].LeadSeconds > result[j].LeadSeconds })
	if len(result) > 20 {
		result = result[:20]
	}
	return result
}

func analyzeOOMReverse(histories []jobRecord, reports map[string]ruleReport, usage, oomCounter seriesIndex, start, end time.Time) oomReverseReport {
	var jobs []jobRecord
	for _, item := range histories {
		if strings.EqualFold(strings.TrimSpace(item.FinalState), "OUT_OF_MEMORY") && !item.End.Before(start) && item.End.Before(end) {
			jobs = append(jobs, item)
		}
	}
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].End.Before(jobs[j].End) })
	result := oomReverseReport{TotalOOMJobs: len(jobs)}
	oldAlerts := earliestAlertsBeforeOOM(reports["old_10m_40m"].Events)
	currentAlerts := earliestAlertsBeforeOOM(reports["current_20m_20m"].Events)
	for _, job := range jobs {
		key := jobIdentity(job.Cluster, job.JobID)
		oldAlert, oldOK := oldAlerts[key]
		currentAlert, currentOK := currentAlerts[key]
		item := oomJobReport{Cluster: job.Cluster, JobID: job.JobID, User: job.User, OOMTime: job.End, Nodes: expandNodeList(job.NodesSpec), OldCaptured: oldOK, CurrentCaptured: currentOK}
		if oldOK {
			item.OldAlertTime = timePtr(oldAlert)
			lead := job.End.Sub(oldAlert).Seconds()
			item.OldLeadSeconds = &lead
			result.OldCaptured++
		}
		if currentOK {
			item.CurrentAlertTime = timePtr(currentAlert)
			lead := job.End.Sub(currentAlert).Seconds()
			item.CurrentLeadSeconds = &lead
			result.CurrentCaptured++
		}
		if oldOK && currentOK {
			result.OldAndCurrentCaptured++
		} else if oldOK {
			result.OnlyOldCaptured++
		} else if currentOK {
			result.OnlyCurrentCaptured++
		}

		var nodeMax float64
		nodeKnown := false
		allNodeWindowsComplete := len(item.Nodes) > 0
		var vmDelta float64
		vmKnown := false
		vmIncreased := false
		for _, node := range item.Nodes {
			instance := node + ":9108"
			values := usage[seriesKey(job.Cluster, instance)]
			windowStart := job.Start
			windowComplete := !windowStart.IsZero() && !windowStart.Before(start)
			if windowStart.IsZero() || windowStart.Before(start) {
				windowStart = start
			}
			if max, complete := windowMax(values, windowStart, job.End); complete {
				if !nodeKnown || max > nodeMax {
					nodeMax = max
				}
				nodeKnown = true
				if !windowComplete {
					allNodeWindowsComplete = false
				}
			} else {
				allNodeWindowsComplete = false
			}
			counterValues := oomCounter[seriesKey(job.Cluster, instance)]
			before, beforeOK := valueNear(counterValues, job.End.Add(-10*time.Minute), 90*time.Second)
			after, afterOK := valueNear(counterValues, job.End.Add(10*time.Minute), 90*time.Second)
			if beforeOK && afterOK {
				delta := after - before
				if !vmKnown || delta > vmDelta {
					vmDelta = delta
				}
				vmKnown = true
				if delta > 0.0001 {
					vmIncreased = true
				}
			}
		}
		if nodeKnown {
			item.NodeMaxBeforeOOM = &nodeMax
			item.NodeObservationComplete = allNodeWindowsComplete
			if nodeMax >= 0.95 {
				reached := true
				item.NodeReached95 = &reached
				result.NodeReached95BeforeOOM++
			} else if allNodeWindowsComplete {
				reached := false
				item.NodeReached95 = &reached
				result.NodeNotReached95BeforeOOM++
			} else {
				result.NodeReached95Unknown++
			}
		} else {
			result.NodeReached95Unknown++
		}
		if vmKnown {
			item.VmstatDelta = &vmDelta
			item.VmstatIncreased = &vmIncreased
			if vmIncreased {
				result.VmstatIncreased++
			} else {
				result.VmstatNoIncrease++
			}
		} else {
			result.VmstatUnknown++
		}
		result.Jobs = append(result.Jobs, item)
	}
	result.OldMissed = result.TotalOOMJobs - result.OldCaptured
	result.CurrentMissed = result.TotalOOMJobs - result.CurrentCaptured
	if result.TotalOOMJobs > 0 {
		result.OldCaptureRate = float64(result.OldCaptured) / float64(result.TotalOOMJobs)
		result.CurrentCaptureRate = float64(result.CurrentCaptured) / float64(result.TotalOOMJobs)
	}
	return result
}

// analyzeNodeOOM is deliberately an offline evidence analysis.  It does not
// replace the Slurm OUT_OF_MEMORY fact, does not alter risk decisions, and is
// not used by any runtime or notification path.
func analyzeNodeOOM(usage, oomCounter seriesIndex, cgroups cgroupSeriesIndex, records map[string]jobRecord, baseline, b5, b5Node90, b5Node95 ruleReport, start, end, observationEnd time.Time) nodeOOMReport {
	result := nodeOOMReport{
		AnalysisWindow: start.UTC().Format(time.RFC3339) + " to " + end.UTC().Format(time.RFC3339),
		ReadOnly:       true,
		Heuristics: map[string]string{
			"counter_incident":   "positive delta in node_ext_node_vmstat_oom_kill; increments within 30m on the same node are coalesced into one node incident",
			"pressure_window":    "maximum node_ext_node_memory_usage_ratio in the complete 10m window ending at the counter increment",
			"candidate_pressure": "pre-incident node peak >=0.90; >=0.95 is reported as a separate pressure band",
			"node_drop":          "minimum node usage in the following 30m; a 5 percentage-point and a 10 percentage-point drop are both reported",
			"probable_node_oom":  "strong node evidence (complete pre/post windows and >=10 percentage-point node drop) plus either a Job cgroup drop >=10% or a Job ending within 5m before/30m after the incident",
			"job_fact":           "Slurm final OUT_OF_MEMORY remains the primary Job fact; FAILED/CANCELLED/NODE_FAIL/other are evidence categories only",
			"array_identity":     "displayed JobID is used for report identity while internal cgroup job_id and array_display_id are retained as evidence",
		},
		ProbableJobsByState:       map[string]int{},
		ProbableJobsByAttribution: map[string]int{},
	}

	rawIncidents := detectNodeOOMIncidents(oomCounter, start, end)
	result.CounterIncidentCount = len(rawIncidents)
	for _, raw := range rawIncidents {
		usageValues := usage[seriesKey(raw.Cluster, raw.Instance)]
		preStart := raw.At.Add(-10 * time.Minute)
		prePeak, preComplete := windowMax(usageValues, preStart, raw.At)
		if !preComplete {
			result.CounterIncidentsWithoutCompleteWindow++
			continue
		}
		if prePeak < 0.90 {
			continue
		}
		result.Pressure90IncidentCount++
		if prePeak >= 0.95 {
			result.Pressure95IncidentCount++
		}

		postExpectedEnd := raw.At.Add(30 * time.Minute)
		postEnd := postExpectedEnd
		if postEnd.After(observationEnd) {
			postEnd = observationEnd
		}
		postMin, postComplete := windowMinWithQuality(usageValues, raw.At, postEnd, 90*time.Second, 3*time.Minute)
		if !postComplete || !postExpectedEnd.Before(observationEnd) && !postExpectedEnd.Equal(observationEnd) {
			result.CounterIncidentsWithoutCompleteWindow++
		}

		incident := raw
		incident.PrePressurePeakRatio = nodeOOMFloatPtr(prePeak)
		incident.PrePressureBand = nodePressureBand(prePeak)
		incident.PreWindowComplete = true
		incident.PostWindowComplete = postComplete && !postExpectedEnd.After(observationEnd)
		if postComplete {
			incident.Post30mMinRatio = nodeOOMFloatPtr(postMin)
			drop := prePeak - postMin
			incident.NodeDropRatio = nodeOOMFloatPtr(drop)
			incident.NodeDropAtLeast5pp = drop >= 0.05
			incident.NodeDropAtLeast10pp = drop >= 0.10
			if incident.NodeDropAtLeast5pp {
				result.NodeDropAtLeast5ppCount++
			}
			if incident.NodeDropAtLeast10pp {
				result.NodeDropAtLeast10ppCount++
			}
		}
		incident.StrongNodeEvidence = incident.PostWindowComplete && incident.NodeDropAtLeast10pp
		if incident.StrongNodeEvidence {
			incident.Classification = "strong_node_oom_signal"
			result.StrongNodeIncidentCount++
		} else if incident.PostWindowComplete {
			incident.Classification = "node_pressure_and_counter_increase_without_strong_drop"
		} else {
			incident.Classification = "node_pressure_and_counter_increase_post_window_incomplete"
		}
		incident.AssociatedJobs = associateNodeOOMJobs(incident, cgroups, records, observationEnd)
		result.Incidents = append(result.Incidents, incident)
	}

	result.ProbableJobs = buildProbableNodeOOMJobs(result.Incidents, baseline, b5, b5Node90, b5Node95)
	result.ProbableNodeOOMJobCount = len(result.ProbableJobs)
	for _, item := range result.ProbableJobs {
		result.ProbableJobsByState[item.StateCategory]++
		result.ProbableJobsByAttribution[item.AttributionClass]++
		if !item.SlurmOUTOFMEMORY {
			result.ProbableNonSlurmOOMJobCount++
		}
		if item.CgroupDropEvidence {
			result.ProbableJobsWithCgroupDrop++
		}
		if item.AbnormalEndEvidence {
			result.ProbableJobsWithAbnormalEnd++
		}
		if item.CgroupDropEvidence && item.AbnormalEndEvidence {
			result.ProbableJobsWithCgroupAndAbnormalEnd++
		}
		if item.CoLocatedOnly {
			result.ProbableJobsCoLocatedOnly++
		}
		if item.NormalCompleted {
			result.ProbableJobsNormalCompleted++
		}
		if item.StrongAttribution {
			result.StrongAttributionProbableJobs++
		} else {
			result.WeakAttributionProbableJobs++
		}
		if item.BaselineCaptured {
			result.BaselineCapturedProbableNodeOOMJobs++
			if !item.SlurmOUTOFMEMORY {
				result.BaselineCapturedProbableNonSlurmJobs++
			}
		}
		if item.B5GiBCaptured {
			result.B5GiBCapturedProbableNodeOOMJobs++
			if !item.SlurmOUTOFMEMORY {
				result.B5GiBCapturedProbableNonSlurmJobs++
			}
		}
	}
	result.RuleComparison = buildOOMRuleComparison(baseline, b5, b5Node90, b5Node95, result.ProbableJobs, records, start, end)
	return result
}

func detectNodeOOMIncidents(counter seriesIndex, start, end time.Time) []nodeOOMIncident {
	var increments []nodeOOMIncident
	for key, values := range counter {
		if len(values) < 2 {
			continue
		}
		parts := strings.SplitN(key, "\x00", 2)
		if len(parts) != 2 {
			continue
		}
		cluster, instance := parts[0], parts[1]
		for index := 1; index < len(values); index++ {
			previous, current := values[index-1], values[index]
			if current.Value < previous.Value {
				// A reset is not an OOM increment.  The next positive delta
				// will only be considered against the reset value.
				continue
			}
			delta := current.Value - previous.Value
			if delta <= 0 || current.At.Before(start) || !current.At.Before(end) {
				continue
			}
			increments = append(increments, nodeOOMIncident{
				Cluster: cluster, Instance: instance, Node: nodeNameFromInstance(instance), At: current.At,
				CounterBefore: previous.Value, CounterAfter: current.Value, CounterDelta: delta,
				CounterIncrementTimes: []time.Time{current.At},
			})
		}
	}
	sort.Slice(increments, func(i, j int) bool {
		if increments[i].Cluster != increments[j].Cluster {
			return increments[i].Cluster < increments[j].Cluster
		}
		if increments[i].Instance != increments[j].Instance {
			return increments[i].Instance < increments[j].Instance
		}
		return increments[i].At.Before(increments[j].At)
	})
	var result []nodeOOMIncident
	for _, increment := range increments {
		if len(result) == 0 || result[len(result)-1].Cluster != increment.Cluster || result[len(result)-1].Instance != increment.Instance || increment.At.Sub(result[len(result)-1].At) > 30*time.Minute {
			result = append(result, increment)
			continue
		}
		incident := &result[len(result)-1]
		incident.CounterAfter = increment.CounterAfter
		incident.CounterDelta += increment.CounterDelta
		incident.CounterIncrementTimes = append(incident.CounterIncrementTimes, increment.CounterIncrementTimes...)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].At != result[j].At {
			return result[i].At.Before(result[j].At)
		}
		if result[i].Cluster != result[j].Cluster {
			return result[i].Cluster < result[j].Cluster
		}
		return result[i].Instance < result[j].Instance
	})
	return result
}

func associateNodeOOMJobs(incident nodeOOMIncident, cgroups cgroupSeriesIndex, records map[string]jobRecord, observationEnd time.Time) []nodeOOMJobEvidence {
	prefix := replayMetricKey(incident.Cluster, incident.Instance, "")
	evidence := make(map[string]nodeOOMJobEvidence)
	for key, seriesList := range cgroups {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		for _, series := range seriesList {
			displayed := strings.TrimSpace(series.ArrayDisplayID)
			if displayed == "" {
				displayed = strings.TrimSpace(series.InternalJobID)
			}
			record, _ := findJobRecord(records, incident.Cluster, displayed, series.InternalJobID)
			recordKnown := record.Cluster != ""
			if recordKnown && !jobRecordCoversNodeIncident(record, incident.At) {
				continue
			}
			item := makeNodeOOMJobEvidence(incident, series, record, recordKnown, observationEnd)
			identity := replayMetricKey(incident.Cluster, incident.Instance, item.JobID)
			if previous, ok := evidence[identity]; ok {
				evidence[identity] = mergeNodeOOMJobEvidence(previous, item)
			} else {
				evidence[identity] = item
			}
		}
	}

	// A Job can end immediately after the kernel event and disappear from the
	// cgroup series.  Retain that independently observable accounting evidence.
	for _, record := range records {
		if record.Cluster != incident.Cluster || !recordHasNode(record, incident.Node) || !jobRecordCoversNodeIncident(record, incident.At) {
			continue
		}
		identity := replayMetricKey(incident.Cluster, incident.Instance, record.JobID)
		if _, ok := evidence[identity]; ok {
			continue
		}
		item := makeNodeOOMJobEvidence(incident, cgroupSeries{Cluster: incident.Cluster, Instance: incident.Instance, InternalJobID: record.JobID, User: record.User}, record, true, observationEnd)
		evidence[identity] = item
	}

	result := make([]nodeOOMJobEvidence, 0, len(evidence))
	for _, item := range evidence {
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].User != result[j].User {
			return result[i].User < result[j].User
		}
		return result[i].JobID < result[j].JobID
	})
	return result
}

func mergeNodeOOMJobEvidence(left, right nodeOOMJobEvidence) nodeOOMJobEvidence {
	if left.InternalJobID == "" || (right.InternalJobID != "" && left.CgroupMemoryBeforeBytes == nil && right.CgroupMemoryBeforeBytes != nil) {
		left.InternalJobID = right.InternalJobID
	}
	if left.ArrayDisplayID == "" {
		left.ArrayDisplayID = right.ArrayDisplayID
	}
	if left.User == "" {
		left.User = right.User
	}
	if !left.JobRecordKnown && right.JobRecordKnown {
		left.JobRecordKnown = true
		left.JobStart = right.JobStart
		left.JobEnd = right.JobEnd
		left.FinalState = right.FinalState
		left.StateCategory = right.StateCategory
	}
	if left.CgroupMemoryBeforeBytes == nil {
		left.CgroupMemoryBeforeBytes = right.CgroupMemoryBeforeBytes
	}
	if left.CgroupMemoryPostMinBytes == nil {
		left.CgroupMemoryPostMinBytes = right.CgroupMemoryPostMinBytes
	}
	if left.CgroupMemoryDropBytes == nil {
		left.CgroupMemoryDropBytes = right.CgroupMemoryDropBytes
	}
	if left.CgroupMemoryDropRatio == nil {
		left.CgroupMemoryDropRatio = right.CgroupMemoryDropRatio
	}
	left.CgroupWindowComplete = left.CgroupWindowComplete || right.CgroupWindowComplete
	left.JobEndedNearIncident = left.JobEndedNearIncident || right.JobEndedNearIncident
	left.CgroupDropEvidence = left.CgroupDropEvidence || right.CgroupDropEvidence
	left.AbnormalEndEvidence = left.AbnormalEndEvidence || right.AbnormalEndEvidence
	left.NormalCompleted = left.NormalCompleted || right.NormalCompleted
	left.CoLocatedOnly = left.CoLocatedOnly || right.CoLocatedOnly
	left.StrongAttribution = left.StrongAttribution || right.StrongAttribution
	left.ProbableNodeOOM = left.ProbableNodeOOM || right.ProbableNodeOOM
	refreshNodeOOMAttribution(&left)
	if right.ProbableNodeOOM || left.Evidence == "" {
		left.Evidence = right.Evidence
	}
	return left
}

func makeNodeOOMJobEvidence(incident nodeOOMIncident, series cgroupSeries, record jobRecord, recordKnown bool, observationEnd time.Time) nodeOOMJobEvidence {
	displayed := strings.TrimSpace(series.ArrayDisplayID)
	if displayed == "" {
		displayed = strings.TrimSpace(series.InternalJobID)
	}
	if recordKnown && strings.TrimSpace(record.JobID) != "" {
		displayed = strings.TrimSpace(record.JobID)
	}
	item := nodeOOMJobEvidence{
		Cluster: incident.Cluster, Instance: incident.Instance, Node: incident.Node,
		JobID: displayed, InternalJobID: strings.TrimSpace(series.InternalJobID),
		ArrayDisplayID: strings.TrimSpace(series.ArrayDisplayID), User: strings.TrimSpace(series.User),
		JobRecordKnown: recordKnown,
	}
	if recordKnown {
		item.User = strings.TrimSpace(record.User)
		item.FinalState = strings.ToUpper(strings.TrimSpace(record.FinalState))
		item.StateCategory = nodeOOMStateCategory(item.FinalState)
		if !record.Start.IsZero() {
			item.JobStart = timePtr(record.Start)
		}
		if !record.End.IsZero() {
			item.JobEnd = timePtr(record.End)
		}
		item.JobEndedNearIncident = !record.End.IsZero() && !record.End.Before(incident.At.Add(-5*time.Minute)) && !record.End.After(incident.At.Add(30*time.Minute))
	} else {
		item.StateCategory = "UNKNOWN"
	}

	if len(series.Values) > 0 {
		if before, ok := valueNear(series.Values, incident.At, 4*time.Minute); ok {
			item.CgroupMemoryBeforeBytes = nodeOOMFloatPtr(before)
		}
		postExpectedEnd := incident.At.Add(30 * time.Minute)
		postEnd := postExpectedEnd
		if postEnd.After(observationEnd) {
			postEnd = observationEnd
		}
		if postMin, ok := windowMinWithQuality(series.Values, incident.At, postEnd, 4*time.Minute, 6*time.Minute); ok && !postExpectedEnd.After(observationEnd) {
			item.CgroupMemoryPostMinBytes = nodeOOMFloatPtr(postMin)
			item.CgroupWindowComplete = true
			if item.CgroupMemoryBeforeBytes != nil {
				drop := *item.CgroupMemoryBeforeBytes - postMin
				item.CgroupMemoryDropBytes = nodeOOMFloatPtr(drop)
				if *item.CgroupMemoryBeforeBytes > 0 {
					ratio := drop / *item.CgroupMemoryBeforeBytes
					item.CgroupMemoryDropRatio = nodeOOMFloatPtr(ratio)
				}
			}
		}
	}
	refreshNodeOOMAttribution(&item)
	item.ProbableNodeOOM = incident.StrongNodeEvidence && (item.JobEndedNearIncident || item.CgroupMemoryDropRatio != nil && *item.CgroupMemoryDropRatio >= 0.10)
	switch {
	case item.JobEndedNearIncident && item.CgroupMemoryDropRatio != nil && *item.CgroupMemoryDropRatio >= 0.10:
		item.Evidence = "node counter increase + >=10pp node drop + Job ended near incident + Job cgroup drop >=10%"
	case item.JobEndedNearIncident:
		item.Evidence = "node counter increase + >=10pp node drop + Job ended near incident"
	case item.CgroupMemoryDropRatio != nil && *item.CgroupMemoryDropRatio >= 0.10:
		item.Evidence = "node counter increase + >=10pp node drop + Job cgroup drop >=10%"
	case !recordKnown:
		item.Evidence = "node evidence present but Job accounting identity is unavailable"
	default:
		item.Evidence = "Job associated with node incident, but Job-level drop/end evidence is insufficient"
	}
	return item
}

func refreshNodeOOMAttribution(item *nodeOOMJobEvidence) {
	if item == nil {
		return
	}
	item.CgroupDropEvidence = item.CgroupMemoryDropRatio != nil && !math.IsNaN(*item.CgroupMemoryDropRatio) && !math.IsInf(*item.CgroupMemoryDropRatio, 0) && *item.CgroupMemoryDropRatio >= 0.10
	item.AbnormalEndEvidence = item.JobEndedNearIncident && isNodeOOMAbnormalState(item.StateCategory)
	item.NormalCompleted = item.StateCategory == "COMPLETED"
	item.StrongAttribution = item.CgroupDropEvidence || item.AbnormalEndEvidence
	item.CoLocatedOnly = !item.CgroupDropEvidence && !item.AbnormalEndEvidence && !item.NormalCompleted
	item.AttributionClass = probableNodeOOMAttributionClass(item.CgroupDropEvidence, item.AbnormalEndEvidence, item.NormalCompleted)
}

func probableNodeOOMAttributionClass(cgroupDrop, abnormalEnd, normalCompleted bool) string {
	switch {
	case cgroupDrop && abnormalEnd:
		return "cgroup_drop_and_abnormal_end"
	case cgroupDrop:
		return "cgroup_drop"
	case abnormalEnd:
		return "abnormal_end"
	case normalCompleted:
		return "normal_completed"
	default:
		return "co_located_only"
	}
}

func jobRecordCoversNodeIncident(record jobRecord, at time.Time) bool {
	if !record.Start.IsZero() && at.Before(record.Start) {
		return false
	}
	if !record.End.IsZero() && record.End.Before(at.Add(-5*time.Minute)) {
		return false
	}
	return true
}

func recordHasNode(record jobRecord, node string) bool {
	for _, item := range expandNodeList(record.NodesSpec) {
		if strings.Trim(strings.TrimSpace(item), `"`) == strings.Trim(strings.TrimSpace(node), `"`) {
			return true
		}
	}
	return false
}

func nodeNameFromInstance(instance string) string {
	instance = strings.TrimSpace(instance)
	if host, _, ok := strings.Cut(instance, ":"); ok {
		return host
	}
	return instance
}

func nodePressureBand(value float64) string {
	if value >= 0.95 {
		return ">=95%"
	}
	return "90-95%"
}

func nodeOOMStateCategory(state string) string {
	state = strings.ToUpper(strings.TrimSpace(state))
	switch {
	case state == "":
		return "UNKNOWN"
	case strings.HasPrefix(state, "OUT_OF_MEMORY"):
		return "OUT_OF_MEMORY"
	case strings.HasPrefix(state, "FAILED"):
		return "FAILED"
	case strings.HasPrefix(state, "CANCELLED"):
		return "CANCELLED"
	case strings.HasPrefix(state, "NODE_FAIL"):
		return "NODE_FAIL"
	default:
		return state
	}
}

func isNodeOOMAbnormalState(state string) bool {
	switch nodeOOMStateCategory(state) {
	case "OUT_OF_MEMORY", "FAILED", "NODE_FAIL":
		return true
	default:
		return false
	}
}

func buildProbableNodeOOMJobs(incidents []nodeOOMIncident, baseline, b5, b5Node90, b5Node95 ruleReport) []probableNodeOOMJob {
	jobs := make(map[string]*probableNodeOOMJob)
	for _, incident := range incidents {
		for _, evidence := range incident.AssociatedJobs {
			if !evidence.ProbableNodeOOM || strings.TrimSpace(evidence.JobID) == "" {
				continue
			}
			key := jobIdentity(evidence.Cluster, evidence.JobID)
			item := jobs[key]
			if item == nil {
				item = &probableNodeOOMJob{Cluster: evidence.Cluster, JobID: evidence.JobID, User: evidence.User, FinalState: evidence.FinalState, StateCategory: evidence.StateCategory, FirstIncidentTime: incident.At, LastIncidentTime: incident.At, SlurmOUTOFMEMORY: evidence.StateCategory == "OUT_OF_MEMORY"}
				jobs[key] = item
			}
			item.IncidentCount++
			if incident.At.Before(item.FirstIncidentTime) {
				item.FirstIncidentTime = incident.At
			}
			if incident.At.After(item.LastIncidentTime) {
				item.LastIncidentTime = incident.At
			}
			if item.FinalState == "" {
				item.FinalState = evidence.FinalState
			}
			if item.StateCategory == "UNKNOWN" || item.StateCategory == "" {
				item.StateCategory = evidence.StateCategory
			}
			item.CgroupDropEvidence = item.CgroupDropEvidence || evidence.CgroupDropEvidence
			item.AbnormalEndEvidence = item.AbnormalEndEvidence || evidence.AbnormalEndEvidence
			item.NormalCompleted = item.NormalCompleted || evidence.NormalCompleted
			item.StrongAttribution = item.StrongAttribution || evidence.StrongAttribution
			if evidence.CgroupMemoryDropBytes != nil && *evidence.CgroupMemoryDropBytes > item.CgroupDropMaxBytes {
				item.CgroupDropMaxBytes = *evidence.CgroupMemoryDropBytes
			}
			if evidence.CgroupMemoryDropRatio != nil && *evidence.CgroupMemoryDropRatio > item.CgroupDropMaxRatio {
				item.CgroupDropMaxRatio = *evidence.CgroupMemoryDropRatio
			}
			if incident.NodeDropRatio != nil && *incident.NodeDropRatio > item.NodeDropMaxRatio {
				item.NodeDropMaxRatio = *incident.NodeDropRatio
			}
			if incident.PrePressurePeakRatio != nil && *incident.PrePressurePeakRatio > item.NodePeakMaxRatio {
				item.NodePeakMaxRatio = *incident.PrePressurePeakRatio
			}
			if !containsString(item.Nodes, evidence.Node) {
				item.Nodes = append(item.Nodes, evidence.Node)
			}
			item.Evidence = append(item.Evidence, evidence)
		}
	}
	result := make([]probableNodeOOMJob, 0, len(jobs))
	for _, item := range jobs {
		sort.Strings(item.Nodes)
		sort.Slice(item.Evidence, func(i, j int) bool { return item.Evidence[i].JobID < item.Evidence[j].JobID })
		if at, ok := firstRiskAlertBefore(baseline.Events, jobIdentity(item.Cluster, item.JobID), item.FirstIncidentTime); ok {
			item.BaselineCaptured = true
			item.BaselineAlertTime = timePtr(at)
		}
		if at, ok := firstRiskAlertBefore(b5.Events, jobIdentity(item.Cluster, item.JobID), item.FirstIncidentTime); ok {
			item.B5GiBCaptured = true
			item.B5GiBAlertTime = timePtr(at)
		}
		if at, ok := firstRiskAlertBefore(b5Node90.Events, jobIdentity(item.Cluster, item.JobID), item.FirstIncidentTime); ok {
			item.B5Node90Captured = true
			item.B5Node90AlertTime = timePtr(at)
		}
		if at, ok := firstRiskAlertBefore(b5Node95.Events, jobIdentity(item.Cluster, item.JobID), item.FirstIncidentTime); ok {
			item.B5Node95Captured = true
			item.B5Node95AlertTime = timePtr(at)
		}
		item.StrongAttribution = item.CgroupDropEvidence || item.AbnormalEndEvidence
		item.NormalCompleted = item.StateCategory == "COMPLETED" || item.NormalCompleted
		item.CoLocatedOnly = !item.CgroupDropEvidence && !item.AbnormalEndEvidence && !item.NormalCompleted
		item.AttributionClass = probableNodeOOMAttributionClass(item.CgroupDropEvidence, item.AbnormalEndEvidence, item.NormalCompleted)
		result = append(result, *item)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].FirstIncidentTime != result[j].FirstIncidentTime {
			return result[i].FirstIncidentTime.Before(result[j].FirstIncidentTime)
		}
		if result[i].Cluster != result[j].Cluster {
			return result[i].Cluster < result[j].Cluster
		}
		return result[i].JobID < result[j].JobID
	})
	return result
}

func firstRiskAlertBefore(events []eventReport, key string, at time.Time) (time.Time, bool) {
	var result time.Time
	for _, item := range events {
		if jobIdentity(item.Cluster, item.JobID) != key || item.AlertTime.After(at) {
			continue
		}
		if result.IsZero() || item.AlertTime.Before(result) {
			result = item.AlertTime
		}
	}
	return result, !result.IsZero()
}

func buildOOMRuleComparison(baseline, b5, b5Node90, b5Node95 ruleReport, probable []probableNodeOOMJob, records map[string]jobRecord, start, end time.Time) oomRuleComparison {
	baselineEfficiency := buildOOMRuleEfficiency("baseline_20m_20m", baseline, probable, "baseline", records, start, end)
	b5Efficiency := buildOOMRuleEfficiency("b5gib", b5, probable, "b5gib", records, start, end)
	b5Node90Efficiency := buildOOMRuleEfficiency("b5gib_or_node_usage_ge_90pct", b5Node90, probable, "b5gib_or_node_usage_ge_90pct", records, start, end)
	b5Node95Efficiency := buildOOMRuleEfficiency("b5gib_or_node_usage_ge_95pct", b5Node95, probable, "b5gib_or_node_usage_ge_95pct", records, start, end)
	result := oomRuleComparison{
		ReplayWindow:                     start.UTC().Format(time.RFC3339) + " to " + end.UTC().Format(time.RFC3339),
		Baseline:                         baselineEfficiency,
		B5GiB:                            b5Efficiency,
		B5GiBOrNode90:                    b5Node90Efficiency,
		B5GiBOrNode95:                    b5Node95Efficiency,
		TheoreticalNotificationReduction: baseline.TheoreticalNotifications - b5.TheoreticalNotifications,
		NotificationBatchReduction:       baseline.NotificationBatches - b5.NotificationBatches,
		AdditionalSlurmOOMMissed:         b5.MissedOOMJobs - baseline.MissedOOMJobs,
		B5ToNode90AdditionalBatches:      b5Node90.NotificationBatches - b5.NotificationBatches,
		B5ToNode95AdditionalBatches:      b5Node95.NotificationBatches - b5.NotificationBatches,
		B5ToNode90RecoveredSlurmOOM:      b5Node90.CapturedOOMJobs - b5.CapturedOOMJobs,
		B5ToNode95RecoveredSlurmOOM:      b5Node95.CapturedOOMJobs - b5.CapturedOOMJobs,
	}
	if baseline.NotificationBatches > 0 {
		result.NotificationBatchReductionPercent = float64(result.NotificationBatchReduction) / float64(baseline.NotificationBatches)
	}
	return result
}

func buildOOMRuleEfficiency(name string, rule ruleReport, probable []probableNodeOOMJob, captureMode string, records map[string]jobRecord, start, end time.Time) oomRuleEfficiency {
	result := oomRuleEfficiency{
		Rule:                       name,
		RiskJobIDs:                 rule.UniqueRiskJobs,
		TheoreticalNotifications:   rule.TheoreticalNotifications,
		NotificationBatches:        rule.NotificationBatches,
		ConfirmedSlurmOOMTotal:     rule.KnownOOMJobs,
		ConfirmedSlurmOOMCaptured:  rule.CapturedOOMJobs,
		HighRiskWarningJobs:        rule.CategoryJobCounts["B. High-risk warning"],
		PotentialFalsePositiveJobs: rule.CategoryJobCounts["D. Potential false positive"],
		APlusBEffectiveRiskJobs:    rule.CategoryJobCounts["A. Confirmed OOM"] + rule.CategoryJobCounts["B. High-risk warning"],
		MedianLeadSeconds:          cloneFloat64(rule.MedianLeadSeconds),
		P90LeadSeconds:             cloneFloat64(rule.P90LeadSeconds),
	}

	probableCaptured := make(map[string]struct{})
	strongProbableKeys := make(map[string]struct{})
	strongProbableCaptured := make(map[string]struct{})
	weakProbableKeys := make(map[string]struct{})
	weakProbableCaptured := make(map[string]struct{})
	probableKeys := make(map[string]struct{})
	for _, item := range probable {
		key := jobIdentity(item.Cluster, item.JobID)
		probableKeys[key] = struct{}{}
		captured := probableJobCaptured(item, captureMode)
		if captured {
			probableCaptured[key] = struct{}{}
		}
		if item.StrongAttribution {
			strongProbableKeys[key] = struct{}{}
			if captured {
				strongProbableCaptured[key] = struct{}{}
			}
		} else {
			weakProbableKeys[key] = struct{}{}
			if captured {
				weakProbableCaptured[key] = struct{}{}
			}
		}
	}
	result.ProbableNodeOOMJobs = len(probableKeys)
	result.ProbableNodeOOMCaptured = len(probableCaptured)
	result.StrongAttributionProbableJobs = len(strongProbableKeys)
	result.StrongAttributionProbableCaptured = len(strongProbableCaptured)
	result.WeakAttributionProbableJobs = len(weakProbableKeys)
	result.WeakAttributionProbableCaptured = len(weakProbableCaptured)

	knownOOM := make(map[string]struct{})
	for key, record := range records {
		if strings.EqualFold(strings.TrimSpace(record.FinalState), "OUT_OF_MEMORY") && !record.End.Before(start) && record.End.Before(end) {
			knownOOM[key] = struct{}{}
		}
	}
	capturedOOM := earliestAlertsBeforeOOM(rule.Events)
	effective := make(map[string]struct{}, len(knownOOM)+len(probableKeys))
	capturedEffective := make(map[string]struct{})
	for key := range knownOOM {
		effective[key] = struct{}{}
		if _, ok := capturedOOM[key]; ok {
			capturedEffective[key] = struct{}{}
		}
	}
	for key := range probableKeys {
		effective[key] = struct{}{}
		if _, ok := probableCaptured[key]; ok {
			capturedEffective[key] = struct{}{}
		}
	}
	result.CombinedEffectiveJobs = len(effective)
	result.CombinedEffectiveJobsCaptured = len(capturedEffective)
	result.NotificationBatchesPerCapturedSlurmOOM = safeRatio(rule.NotificationBatches, rule.CapturedOOMJobs)
	result.NotificationBatchesPerCapturedAPlusB = safeRatio(rule.NotificationBatches, result.APlusBEffectiveRiskJobs)
	result.NotificationBatchesPerCapturedProbable = safeRatio(rule.NotificationBatches, result.ProbableNodeOOMCaptured)
	result.NotificationBatchesPerCapturedEffective = safeRatio(rule.NotificationBatches, result.CombinedEffectiveJobsCaptured)
	return result
}

func probableJobCaptured(item probableNodeOOMJob, captureMode string) bool {
	switch captureMode {
	case "baseline":
		return item.BaselineCaptured
	case "b5gib":
		return item.B5GiBCaptured
	case "b5gib_or_node_usage_ge_90pct":
		return item.B5Node90Captured
	case "b5gib_or_node_usage_ge_95pct":
		return item.B5Node95Captured
	default:
		return false
	}
}

func safeRatio(numerator, denominator int) float64 {
	if denominator <= 0 {
		return 0
	}
	return float64(numerator) / float64(denominator)
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func nodeOOMFloatPtr(value float64) *float64 {
	return &value
}

func earliestAlertsBeforeOOM(events []eventReport) map[string]time.Time {
	result := map[string]time.Time{}
	for _, item := range events {
		if item.JobFinalState != "OUT_OF_MEMORY" || item.OOMTime == nil || !item.AlertTime.Before(*item.OOMTime) {
			continue
		}
		key := jobIdentity(item.Cluster, item.JobID)
		if previous, ok := result[key]; !ok || item.AlertTime.Before(previous) {
			result[key] = item.AlertTime
		}
	}
	return result
}

func compareJobSets(old, current ruleReport, records map[string]jobRecord) []diffCase {
	oldMap := make(map[string]jobSummary, len(old.JobSummaries))
	currentMap := make(map[string]jobSummary, len(current.JobSummaries))
	for _, item := range old.JobSummaries {
		oldMap[jobIdentity(item.Cluster, item.JobID)] = item
	}
	for _, item := range current.JobSummaries {
		currentMap[jobIdentity(item.Cluster, item.JobID)] = item
	}
	keys := make([]string, 0)
	for key := range oldMap {
		if _, ok := currentMap[key]; !ok {
			keys = append(keys, key)
		}
	}
	for key := range currentMap {
		if _, ok := oldMap[key]; !ok {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	result := make([]diffCase, 0, len(keys))
	for _, key := range keys {
		oldItem, oldOK := oldMap[key]
		currentItem, currentOK := currentMap[key]
		item := oldItem
		if !oldOK {
			item = currentItem
		}
		diff := diffCase{Cluster: item.Cluster, JobID: item.JobID, User: item.User, OldOnly: oldOK, CurrentOnly: currentOK, OldClass: oldItem.Classification, CurrentClass: currentItem.Classification}
		if oldOK {
			diff.OldAlertTime = &oldItem.FirstAlert
		}
		if currentOK {
			diff.CurrentAlertTime = &currentItem.FirstAlert
		}
		if record, ok := records[key]; ok {
			diff.FinalState = strings.ToUpper(strings.TrimSpace(record.FinalState))
			diff.Nodes = expandNodeList(record.NodesSpec)
			if diff.FinalState == "OUT_OF_MEMORY" && !record.End.IsZero() {
				diff.OOMTime = timePtr(record.End)
			}
		}
		if diff.FinalState == "OUT_OF_MEMORY" {
			diff.Interpretation = "one parameterization captured this JobID risk and the other did not; Slurm final state is OOM"
		} else {
			diff.Interpretation = "parameterization-only risk difference; final outcome must be interpreted with node observations"
		}
		result = append(result, diff)
	}
	return result
}

func countOOMInWindow(records []jobRecord, start, end time.Time) int {
	count := 0
	for _, item := range records {
		if strings.EqualFold(strings.TrimSpace(item.FinalState), "OUT_OF_MEMORY") && !item.End.Before(start) && item.End.Before(end) {
			count++
		}
	}
	return count
}

func countOOMRecordsInWindow(records map[string]jobRecord, start, end time.Time) int {
	count := 0
	for _, item := range records {
		if strings.EqualFold(strings.TrimSpace(item.FinalState), "OUT_OF_MEMORY") && !item.End.Before(start) && item.End.Before(end) {
			count++
		}
	}
	return count
}

func percentile(values []float64, ratio float64) float64 {
	if len(values) == 0 {
		return 0
	}
	if ratio <= 0 {
		return values[0]
	}
	if ratio >= 1 {
		return values[len(values)-1]
	}
	position := ratio * float64(len(values)-1)
	left := int(math.Floor(position))
	right := int(math.Ceil(position))
	if left == right {
		return values[left]
	}
	weight := position - float64(left)
	return values[left]*(1-weight) + values[right]*weight
}

func expandNodeList(spec string) []string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil
	}
	var tokens []string
	var builder strings.Builder
	depth := 0
	for _, char := range spec {
		switch char {
		case '[':
			depth++
		case ']':
			depth--
		}
		if char == ',' && depth == 0 {
			tokens = append(tokens, strings.TrimSpace(builder.String()))
			builder.Reset()
			continue
		}
		builder.WriteRune(char)
	}
	if value := strings.TrimSpace(builder.String()); value != "" {
		tokens = append(tokens, value)
	}
	seen := map[string]struct{}{}
	var result []string
	for _, token := range tokens {
		open := strings.IndexByte(token, '[')
		close := strings.LastIndexByte(token, ']')
		if open < 0 || close <= open {
			if _, ok := seen[token]; !ok {
				seen[token] = struct{}{}
				result = append(result, token)
			}
			continue
		}
		prefix, suffix := token[:open], token[close+1:]
		for _, part := range strings.Split(token[open+1:close], ",") {
			part = strings.TrimSpace(part)
			if strings.Contains(part, "-") {
				rangeParts := strings.SplitN(part, "-", 2)
				if len(rangeParts) == 2 {
					first, firstErr := strconv.Atoi(rangeParts[0])
					last, lastErr := strconv.Atoi(rangeParts[1])
					if firstErr == nil && lastErr == nil && first <= last {
						width := len(rangeParts[0])
						if len(rangeParts[1]) > width {
							width = len(rangeParts[1])
						}
						for value := first; value <= last; value++ {
							name := fmt.Sprintf("%s%0*d%s", prefix, width, value, suffix)
							if _, ok := seen[name]; !ok {
								seen[name] = struct{}{}
								result = append(result, name)
							}
						}
						continue
					}
				}
			}
			name := prefix + part + suffix
			if _, ok := seen[name]; !ok {
				seen[name] = struct{}{}
				result = append(result, name)
			}
		}
	}
	sort.Strings(result)
	return result
}

func timePtr(value time.Time) *time.Time {
	copy := value.UTC()
	return &copy
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func printSummary(report replayReport) {
	fmt.Printf("Replay: %s -> %s; node follow-up -> %s\n", report.ReplayStart.Format(time.RFC3339), report.ReplayEnd.Format(time.RFC3339), report.ObservationEnd.Format(time.RFC3339))
	fmt.Printf("Semantics: node_ext_node_memory_usage_ratio; high-risk >= 0.95; Slurm OUT_OF_MEMORY is primary fact; vmstat_oom_kill is node-level auxiliary evidence.\n")
	for _, name := range []string{"old_10m_40m", "current_20m_20m"} {
		item := report.Rules[name]
		fmt.Printf("\n[%s] window=%s prediction=%s\n", name, item.ObservationWindow, item.PredictionHorizon)
		fmt.Printf("risk_samples raw=%d deduped=%d node_job_events=%d unique_jobs=%d valid_running_events=%d valid_running_jobs=%d theoretical_notifications=%d notification_batches=%d\n", item.RawRiskSamples, item.DedupedRiskSamples, item.NodeJobRiskEvents, item.UniqueRiskJobs, item.ValidRunningRiskEvents, item.ValidRunningRiskJobs, item.TheoreticalNotifications, item.NotificationBatches)
		fmt.Printf("event_categories=%s\n", formatCounts(item.CategoryEventCounts))
		fmt.Printf("job_categories=%s\n", formatCounts(item.CategoryJobCounts))
		fmt.Printf("OOM captured=%d missed=%d total=%d capture_rate=%.2f%% median_lead=%s p90_lead=%s\n", item.CapturedOOMJobs, item.MissedOOMJobs, item.KnownOOMJobs, item.OOMCaptureRate*100, formatSeconds(item.MedianLeadSeconds), formatSeconds(item.P90LeadSeconds))
		if len(item.LongLeadCases) > 0 {
			fmt.Printf("long_lead_cases(>=6h)=%d\n", len(item.LongLeadCases))
			for _, caseItem := range item.LongLeadCases[:min(5, len(item.LongLeadCases))] {
				fmt.Printf("  %s %s node=%s lead=%s alert=%s oom=%s interpretation=%s\n", caseItem.Cluster, caseItem.JobID, caseItem.Node, formatDuration(caseItem.LeadSeconds), caseItem.AlertTime.Format(time.RFC3339), caseItem.OOMTime.Format(time.RFC3339), caseItem.Interpretation)
			}
		}
	}
	fmt.Printf("\n[OOM reverse] total=%d old captured=%d missed=%d rate=%.2f%%; current captured=%d missed=%d rate=%.2f%%\n", report.OOMReverse.TotalOOMJobs, report.OOMReverse.OldCaptured, report.OOMReverse.OldMissed, report.OOMReverse.OldCaptureRate*100, report.OOMReverse.CurrentCaptured, report.OOMReverse.CurrentMissed, report.OOMReverse.CurrentCaptureRate*100)
	fmt.Printf("node>=95 before OOM reached=%d not_reached=%d unknown=%d; vmstat increased=%d no_increase=%d unknown=%d\n", report.OOMReverse.NodeReached95BeforeOOM, report.OOMReverse.NodeNotReached95BeforeOOM, report.OOMReverse.NodeReached95Unknown, report.OOMReverse.VmstatIncreased, report.OOMReverse.VmstatNoIncrease, report.OOMReverse.VmstatUnknown)
	node := report.NodeOOM
	fmt.Printf("[node OOM evidence] counter_incidents=%d pressure>=90=%d pressure>=95=%d strong_node_incidents=%d probable_jobs=%d non_slurm_oom=%d by_state=%s\n", node.CounterIncidentCount, node.Pressure90IncidentCount, node.Pressure95IncidentCount, node.StrongNodeIncidentCount, node.ProbableNodeOOMJobCount, node.ProbableNonSlurmOOMJobCount, formatCounts(node.ProbableJobsByState))
	fmt.Printf("[efficiency] baseline batches=%d captured_slurm_oom=%d batches/captured_oom=%.2f; B5GiB batches=%d captured_slurm_oom=%d batches/captured_oom=%.2f; batch_reduction=%d (%.2f%%); additional_oom_missed=%d\n", node.RuleComparison.Baseline.NotificationBatches, node.RuleComparison.Baseline.ConfirmedSlurmOOMCaptured, node.RuleComparison.Baseline.NotificationBatchesPerCapturedSlurmOOM, node.RuleComparison.B5GiB.NotificationBatches, node.RuleComparison.B5GiB.ConfirmedSlurmOOMCaptured, node.RuleComparison.B5GiB.NotificationBatchesPerCapturedSlurmOOM, node.RuleComparison.NotificationBatchReduction, node.RuleComparison.NotificationBatchReductionPercent*100, node.RuleComparison.AdditionalSlurmOOMMissed)
	fmt.Printf("[node OOM attribution] cgroup_drop=%d abnormal_end=%d both=%d normal_completed=%d co_located_only=%d strong=%d weak=%d primary=%s\n", node.ProbableJobsWithCgroupDrop, node.ProbableJobsWithAbnormalEnd, node.ProbableJobsWithCgroupAndAbnormalEnd, node.ProbableJobsNormalCompleted, node.ProbableJobsCoLocatedOnly, node.StrongAttributionProbableJobs, node.WeakAttributionProbableJobs, formatCounts(node.ProbableJobsByAttribution))
	for _, item := range []oomRuleEfficiency{node.RuleComparison.B5GiBOrNode90, node.RuleComparison.B5GiBOrNode95} {
		fmt.Printf("[bypass %s] risk_jobs=%d notifications=%d batches=%d captured_slurm_oom=%d/%d probable=%d strong_probable=%d weak_probable=%d p50=%s p90=%s\n", item.Rule, item.RiskJobIDs, item.TheoreticalNotifications, item.NotificationBatches, item.ConfirmedSlurmOOMCaptured, item.ConfirmedSlurmOOMTotal, item.ProbableNodeOOMCaptured, item.StrongAttributionProbableCaptured, item.WeakAttributionProbableCaptured, formatSeconds(item.MedianLeadSeconds), formatSeconds(item.P90LeadSeconds))
	}
	groundTruth := report.OOMGroundTruth
	fmt.Printf("[OOM ground truth] population=%d node_memory_exhaustion=%d job_or_cgroup=%d ambiguous=%d; OOM-5m below60=%d; node pre-peak>=90=%d >=95=%d; vmstat near OOM=%d; near strong incidents=%d\n", groundTruth.Population, groundTruth.ClassCounts["probable_node_memory_exhaustion"], groundTruth.ClassCounts["probable_job_or_cgroup_oom"], groundTruth.ClassCounts["ambiguous"], groundTruth.EvidenceSummary.OOMMinus5Below60, groundTruth.EvidenceSummary.NodePrePeakGE90, groundTruth.EvidenceSummary.NodePrePeakGE95, groundTruth.EvidenceSummary.VmstatIncreasedNearOOM, groundTruth.EvidenceSummary.NearStrongNodeIncident)
	for _, item := range groundTruth.RuleComparisons {
		fmt.Printf("[ground truth %s] batches=%d node_jobs_captured=%d/%d recall=%.2f%% linked_node_batches=%d/%d (%.2f%%)\n", item.Rule, item.NotificationBatches, item.NodeGroundTruthJobsCaptured, item.NodeGroundTruthJobs, item.NodeGroundTruthRecall*100, item.NodeGroundTruthNotificationBatches, item.NotificationBatches, item.NodeGroundTruthNotificationShare*100)
	}
	fmt.Printf("parameterization-only JobID differences=%d (old_only=%d current_only=%d)\n", len(report.Differences), countDiff(report.Differences, true, false), countDiff(report.Differences, false, true))
	for _, item := range report.Differences[:min(12, len(report.Differences))] {
		fmt.Printf("  %s %s old_only=%t current_only=%t state=%s old=%s current=%s\n", item.Cluster, item.JobID, item.OldOnly, item.CurrentOnly, item.FinalState, item.OldClass, item.CurrentClass)
	}
}

func formatCounts(values map[string]int) string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", key, values[key]))
	}
	return strings.Join(parts, ",")
}

func formatSeconds(value *float64) string {
	if value == nil {
		return "unknown"
	}
	return formatDuration(*value)
}

func formatDuration(seconds float64) string {
	if seconds < 60 {
		return fmt.Sprintf("%.0fs", seconds)
	}
	if seconds < 3600 {
		return fmt.Sprintf("%.1fm", seconds/60)
	}
	return fmt.Sprintf("%.1fh", seconds/3600)
}

func countDiff(items []diffCase, oldOnly, currentOnly bool) int {
	count := 0
	for _, item := range items {
		if item.OldOnly == oldOnly && item.CurrentOnly == currentOnly {
			count++
		}
	}
	return count
}

func min(left, right int) int {
	if left < right {
		return left
	}
	return right
}

func fatalf(format string, args ...any) {
	log.Printf(format, args...)
	os.Exit(1)
}

func absDuration(value time.Duration) time.Duration {
	if value < 0 {
		return -value
	}
	return value
}
