// Command oom-false-positive-analysis performs a read-only, offline analysis
// of Potential false positive events in an existing OOM replay report.
//
// It is intentionally not part of the runtime or scheduler.  It only reads
// the replay JSON and Prometheus history, and writes an analysis artifact.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	defaultReplayReport = "/root/ops/oom-history-replay-20260916.json"
	defaultPrometheus   = "http://127.0.0.1:19090"
	metricQueryStep     = 300 * time.Second
	nodeQueryStep       = 60 * time.Second
	window20m           = 20 * time.Minute
	postWindow          = 60 * time.Minute
	pressureContext     = 6 * time.Hour
)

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

type metricIndex map[string][]sample

type replayReport struct {
	ReplayStart    time.Time             `json:"replay_start"`
	ReplayEnd      time.Time             `json:"replay_end"`
	ObservationEnd time.Time             `json:"observation_end"`
	Rules          map[string]ruleReport `json:"rules"`
}

type ruleReport struct {
	Events       []eventReport `json:"events"`
	JobSummaries []jobSummary  `json:"job_summaries"`
}

type eventReport struct {
	AlertTime                       time.Time  `json:"alert_time"`
	Cluster                         string     `json:"cluster"`
	Instance                        string     `json:"instance"`
	Node                            string     `json:"node"`
	JobID                           string     `json:"job_id"`
	InternalJobID                   string     `json:"internal_job_id"`
	User                            string     `json:"user"`
	AlertNodeMemoryUsageRatio       *float64   `json:"alert_node_memory_usage_ratio"`
	After10mMaxNodeMemoryUsageRatio *float64   `json:"after_10m_max_node_memory_usage_ratio"`
	After20mMaxNodeMemoryUsageRatio *float64   `json:"after_20m_max_node_memory_usage_ratio"`
	After40mMaxNodeMemoryUsageRatio *float64   `json:"after_40m_max_node_memory_usage_ratio"`
	After60mMaxNodeMemoryUsageRatio *float64   `json:"after_60m_max_node_memory_usage_ratio"`
	JobStart                        *time.Time `json:"job_start"`
	JobEnd                          *time.Time `json:"job_end"`
	JobFinalState                   string     `json:"job_final_state"`
	FinalStateKnown                 bool       `json:"final_state_known"`
	TerminalStateKnown              bool       `json:"terminal_state_known"`
	AlertWithinRecordedRun          *bool      `json:"alert_within_recorded_run"`
	PredictedGrowthBytesAtAlert     float64    `json:"predicted_growth_bytes_at_alert"`
	RiskPointCount                  int        `json:"risk_point_count"`
	RiskLastTime                    time.Time  `json:"risk_last_time"`
	Classification                  string     `json:"classification"`
}

type jobSummary struct {
	Cluster        string    `json:"Cluster"`
	JobID          string    `json:"JobID"`
	User           string    `json:"User"`
	FirstAlert     time.Time `json:"FirstAlert"`
	Nodes          []string  `json:"Nodes"`
	Classification string    `json:"Classification"`
	FinalState     string    `json:"FinalState"`
	AlertCount     int       `json:"AlertCount"`
}

type windowStats struct {
	Start             *float64   `json:"start_value,omitempty"`
	End               *float64   `json:"end_value,omitempty"`
	Growth            *float64   `json:"growth_bytes,omitempty"`
	Slope             *float64   `json:"slope_bytes_per_second,omitempty"`
	Min               *float64   `json:"min_value,omitempty"`
	Max               *float64   `json:"max_value,omitempty"`
	PeakAt            *time.Time `json:"peak_at,omitempty"`
	SampleCount       int        `json:"sample_count"`
	Complete          bool       `json:"complete"`
	PositiveStepRatio *float64   `json:"positive_step_ratio,omitempty"`
	NegativeStepRatio *float64   `json:"negative_step_ratio,omitempty"`
	ObservedSeconds   float64    `json:"observed_seconds"`
	MaxGapSeconds     float64    `json:"max_gap_seconds"`
}

type eventAnalysis struct {
	Cluster       string    `json:"cluster"`
	Instance      string    `json:"instance"`
	Node          string    `json:"node"`
	JobID         string    `json:"job_id"`
	InternalJobID string    `json:"internal_job_id"`
	User          string    `json:"user"`
	AlertTime     time.Time `json:"alert_time"`

	AlertNodeMemoryUsageRatio       *float64    `json:"alert_node_memory_usage_ratio,omitempty"`
	AlertNodeMemoryBucket           string      `json:"alert_node_memory_bucket"`
	AlertJobCgroupMemoryCurrent     *float64    `json:"alert_job_cgroup_memory_current_bytes,omitempty"`
	Recent20mJobMemory              windowStats `json:"recent_20m_job_memory"`
	PredictedGrowthBytesAtAlert     float64     `json:"predicted_growth_bytes_at_alert"`
	After10mMaxNodeMemoryUsageRatio *float64    `json:"after_10m_max_node_memory_usage_ratio,omitempty"`
	After20mMaxNodeMemoryUsageRatio *float64    `json:"after_20m_max_node_memory_usage_ratio,omitempty"`
	After40mMaxNodeMemoryUsageRatio *float64    `json:"after_40m_max_node_memory_usage_ratio,omitempty"`
	After60mMaxNodeMemoryUsageRatio *float64    `json:"after_60m_max_node_memory_usage_ratio,omitempty"`
	Post60mNodePeak                 *float64    `json:"post_60m_node_peak_ratio,omitempty"`
	Post60mNodePeakBucket           string      `json:"post_60m_node_peak_bucket"`

	PostAlertJobMemoryMax       *float64 `json:"post_alert_job_cgroup_max_bytes,omitempty"`
	PostAlertJobMemoryEnd       *float64 `json:"post_alert_job_cgroup_end_bytes,omitempty"`
	PostAlertJobMemoryComplete  bool     `json:"post_alert_job_cgroup_complete"`
	GrowthPattern               string   `json:"growth_pattern"`
	GrowthPatternEvidenceWindow string   `json:"growth_pattern_evidence_window"`

	JobFinalState            string     `json:"job_final_state"`
	JobStart                 *time.Time `json:"job_start,omitempty"`
	JobEnd                   *time.Time `json:"job_end,omitempty"`
	RemainingSeconds         *float64   `json:"job_remaining_seconds,omitempty"`
	RemainingLifeBucket      string     `json:"job_remaining_life_bucket"`
	NodeLongHighPressure     bool       `json:"node_long_high_pressure"`
	NodePressureContext      string     `json:"node_pressure_context"`
	NodePressureSamples      int        `json:"node_pressure_sample_count"`
	NodePressureCoverage     float64    `json:"node_pressure_coverage"`
	NodePressure80Ratio      float64    `json:"node_pressure_ratio_ge_80"`
	NodePressureHighRatio    float64    `json:"node_pressure_ratio_ge_90"`
	NodePressure95Ratio      float64    `json:"node_pressure_ratio_ge_95"`
	NodePressureMax          *float64   `json:"node_pressure_max_ratio,omitempty"`
	NodePressureMean         *float64   `json:"node_pressure_mean_ratio,omitempty"`
	NodeLongElevatedPressure bool       `json:"node_long_elevated_pressure"`

	NodeAggregateRecent20m       windowStats `json:"node_aggregate_cgroup_recent_20m"`
	JobGrowthShare               *float64    `json:"job_growth_share_of_node_aggregate,omitempty"`
	JobNotMainGrowthSource       bool        `json:"job_not_main_growth_source"`
	ShortGrowthThenStoppedOrFell bool        `json:"short_growth_then_stopped_or_fell"`
	VmstatOOMKillBefore          *float64    `json:"vmstat_oom_kill_before,omitempty"`
	VmstatOOMKillAfter           *float64    `json:"vmstat_oom_kill_after,omitempty"`
	VmstatOOMKillDelta           *float64    `json:"vmstat_oom_kill_delta,omitempty"`
	VmstatOOMKillIncreased       *bool       `json:"vmstat_oom_kill_increased,omitempty"`
	DataQuality                  string      `json:"data_quality"`
	DataQualityReasons           []string    `json:"data_quality_reasons,omitempty"`
	RiskPointCount               int         `json:"risk_point_count"`
	RiskLastTime                 time.Time   `json:"risk_last_time"`
}

type jobAnalysis struct {
	Cluster         string          `json:"cluster"`
	JobID           string          `json:"job_id"`
	InternalJobID   string          `json:"internal_job_id"`
	User            string          `json:"user"`
	AlertTime       time.Time       `json:"alert_time"`
	EventCount      int             `json:"event_count"`
	RiskSamples     int             `json:"risk_samples"`
	Nodes           []string        `json:"nodes"`
	FinalState      string          `json:"final_state"`
	FirstEvent      eventAnalysis   `json:"first_event"`
	NodeEvents      []eventAnalysis `json:"node_events"`
	GrowthPattern   string          `json:"canonical_growth_pattern"`
	AlertBucket     string          `json:"canonical_alert_node_bucket"`
	PostBucket      string          `json:"canonical_post_60m_node_peak_bucket"`
	LifeBucket      string          `json:"canonical_remaining_life_bucket"`
	LongHigh        bool            `json:"canonical_node_long_high_pressure"`
	LongElevated    bool            `json:"canonical_node_long_elevated_pressure"`
	NotMain         bool            `json:"canonical_job_not_main_growth_source"`
	ElevatedNotMain bool            `json:"canonical_elevated_pressure_not_main_growth_source"`
	ShortStopped    bool            `json:"canonical_short_growth_then_stopped_or_fell"`
}

type countShare struct {
	Count   int     `json:"count"`
	Percent float64 `json:"percent"`
}

type analysisSummary struct {
	PotentialFalsePositiveJobs   int                   `json:"potential_false_positive_jobs"`
	PotentialFalsePositiveEvents int                   `json:"potential_false_positive_events"`
	AlertNodeBuckets             map[string]countShare `json:"alert_node_memory_buckets"`
	PostNodePeakBuckets          map[string]countShare `json:"post_60m_node_peak_buckets"`
	GrowthPatterns               map[string]countShare `json:"growth_patterns"`
	RemainingLifeBuckets         map[string]countShare `json:"remaining_life_buckets"`
	LongHighPressureJobs         countShare            `json:"long_high_pressure_jobs"`
	LongElevatedPressureJobs     countShare            `json:"long_elevated_pressure_jobs"`
	LongHighNotMainJobs          countShare            `json:"long_high_pressure_not_main_jobs"`
	LongElevatedNotMainJobs      countShare            `json:"long_elevated_pressure_not_main_jobs"`
	NotMainGrowthSourceJobs      countShare            `json:"job_not_main_growth_source_jobs"`
	ShortGrowthStoppedOrFellJobs countShare            `json:"short_growth_then_stopped_or_fell_jobs"`
	NeverOver80Within60mJobs     countShare            `json:"never_over_80_within_60m_jobs"`
	Alert60To70Jobs              countShare            `json:"alert_60_to_70_jobs"`
	EndedWithin10mJobs           countShare            `json:"ended_within_10m_jobs"`
	EndedWithin30mJobs           countShare            `json:"ended_within_30m_jobs"`
	VmstatIncreaseJobs           countShare            `json:"vmstat_increase_jobs"`
	VmstatIncreaseEvents         int                   `json:"vmstat_increase_events"`
	DataUnknownEvents            int                   `json:"data_unknown_events"`
	RiskSampleTotal              int                   `json:"risk_sample_total"`
	Top10RiskSampleShare         float64               `json:"top10_risk_sample_share"`
}

type analysisReport struct {
	GeneratedAt       time.Time         `json:"generated_at"`
	InputReplayReport string            `json:"input_replay_report"`
	Rule              string            `json:"rule"`
	ReplayStart       time.Time         `json:"replay_start"`
	ReplayEnd         time.Time         `json:"replay_end"`
	ObservationEnd    time.Time         `json:"observation_end"`
	ReadOnly          bool              `json:"read_only"`
	Methodology       map[string]string `json:"methodology"`
	Heuristics        map[string]string `json:"analysis_heuristics"`
	Summary           analysisSummary   `json:"summary"`
	Jobs              []jobAnalysis     `json:"jobs"`
	Events            []eventAnalysis   `json:"events"`
	TopRepeatedJobs   []jobAnalysis     `json:"top_repeated_risk_jobs"`
}

func main() {
	input := flag.String("input", defaultReplayReport, "existing OOM replay report")
	prometheus := flag.String("prometheus", envOr("PROMETHEUS_URL", defaultPrometheus), "Prometheus base URL")
	output := flag.String("output", "/root/ops/oom-false-positive-analysis-20260916.json", "analysis output JSON")
	flag.Parse()

	data, err := os.ReadFile(*input)
	if err != nil {
		fatalf("read replay report: %v", err)
	}
	var replay replayReport
	if err := json.Unmarshal(data, &replay); err != nil {
		fatalf("decode replay report: %v", err)
	}
	rule, ok := replay.Rules["current_20m_20m"]
	if !ok {
		fatalf("current_20m_20m is missing from replay report")
	}
	dJobKeys := map[string]struct{}{}
	for _, summary := range rule.JobSummaries {
		if summary.Classification == "D. Potential false positive" {
			dJobKeys[jobKey(summary.Cluster, summary.JobID)] = struct{}{}
		}
	}

	events := make([]eventReport, 0)
	for _, event := range rule.Events {
		// The replay retains node-level classifications, while the requested
		// denominator is the final JobID-level D set.  A multi-node Job can have
		// one D node event while another node makes the JobID B/C/A overall; do
		// not let those node events leak into the 185-job denominator.
		if event.Classification == "D. Potential false positive" {
			if _, ok := dJobKeys[jobKey(event.Cluster, event.JobID)]; !ok {
				continue
			}
			if strings.TrimSpace(event.InternalJobID) == "" {
				event.InternalJobID = event.JobID
			}
			events = append(events, event)
		}
	}
	if len(events) == 0 {
		fatalf("no Potential false positive events in replay report")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
	defer cancel()
	client := &http.Client{Timeout: 180 * time.Second}
	clusterInstances, clusterJobs := collectSelectors(events)
	log.Printf("analyzing %d node events across %d JobIDs", len(events), len(uniqueJobKeys(events)))

	cgroup, err := loadCgroup(ctx, client, *prometheus, clusterJobs, clusterInstances, replay.ReplayStart, replay.ObservationEnd)
	if err != nil {
		fatalf("load job cgroup history: %v", err)
	}
	aggregate, err := loadAggregateCgroup(ctx, client, *prometheus, clusterInstances, replay.ReplayStart, replay.ObservationEnd)
	if err != nil {
		fatalf("load node aggregate cgroup history: %v", err)
	}
	nodeUsage, err := loadNodeMetric(ctx, client, *prometheus, "node_ext_node_memory_usage_ratio", clusterInstances, replay.ReplayStart, replay.ObservationEnd)
	if err != nil {
		fatalf("load node usage history: %v", err)
	}
	vmstat, err := loadNodeMetric(ctx, client, *prometheus, "node_ext_node_vmstat_oom_kill", clusterInstances, replay.ReplayStart, replay.ObservationEnd)
	if err != nil {
		fatalf("load node vmstat history: %v", err)
	}

	analyses := make([]eventAnalysis, 0, len(events))
	for _, event := range events {
		analyses = append(analyses, analyzeEvent(event, cgroup, aggregate, nodeUsage, vmstat, replay.ObservationEnd))
	}
	sort.Slice(analyses, func(i, j int) bool {
		if analyses[i].AlertTime != analyses[j].AlertTime {
			return analyses[i].AlertTime.Before(analyses[j].AlertTime)
		}
		if analyses[i].Cluster != analyses[j].Cluster {
			return analyses[i].Cluster < analyses[j].Cluster
		}
		return analyses[i].JobID < analyses[j].JobID
	})

	jobs := aggregateJobs(analyses)
	summary := buildSummary(jobs, analyses)
	topRepeated := append([]jobAnalysis(nil), jobs...)
	sort.Slice(topRepeated, func(i, j int) bool {
		if topRepeated[i].RiskSamples != topRepeated[j].RiskSamples {
			return topRepeated[i].RiskSamples > topRepeated[j].RiskSamples
		}
		return topRepeated[i].AlertTime.Before(topRepeated[j].AlertTime)
	})
	if len(topRepeated) > 10 {
		topRepeated = topRepeated[:10]
	}

	report := analysisReport{
		GeneratedAt:       time.Now().UTC(),
		InputReplayReport: *input,
		Rule:              "current_20m_20m",
		ReplayStart:       replay.ReplayStart,
		ReplayEnd:         replay.ReplayEnd,
		ObservationEnd:    replay.ObservationEnd,
		ReadOnly:          true,
		Methodology: map[string]string{
			"denominator":     "JobID-level Potential false positive set; 185 jobs, with all 219 node-job events retained separately",
			"job_identity":    "JobID-level grouping uses cluster + displayed job_id; Prometheus cgroup lookup uses cluster + instance + internal job_id + user, with both IDs retained for array jobs",
			"recent_growth":   "cgroup memory.current over the 20 minutes ending at alert; growth is last minus first, slope is ordinary least-squares bytes/second",
			"node_peak":       "maximum node_ext_node_memory_usage_ratio in the complete +10m/+20m/+40m/+60m windows; bucketed using the +60m peak",
			"post_job_memory": "maximum cgroup memory.current from alert through recorded job end, or observation end when no terminal end is available",
			"vmstat":          "node-level counter difference from alert to job end/observation end; it is auxiliary and is not attributed to a Job",
			"oom_fact":        "Slurm final OUT_OF_MEMORY from the replay report; no kernel OOM event is assigned to a specific Job",
		},
		Heuristics: map[string]string{
			"growth_pattern_window":  "20m before alert + 60m after alert; analytical labels only, not production rules",
			"stable":                 "relative range <= 10% of scale and small end-to-start change",
			"sustained_growth":       "positive slope, end-to-start growth >= 10% of scale, and positive-step ratio >= 55%",
			"spike_then_stable":      "a material peak followed by a stable tail near the peak",
			"growth_then_fast_drop":  "a material peak followed by a drop toward the pre-alert level",
			"fluctuating":            "material range with both positive and negative movement",
			"long_high_pressure":     "node >= 90% for at least half of an observed alert +/- 6h context and at least 2h of samples",
			"long_elevated_pressure": "node >= 80% for at least half of an observed alert +/- 6h context and at least 2h of samples; supplemental, not a production condition",
			"job_not_main_source":    "node aggregate cgroup 20m growth is positive and Job growth share is < 50%, or Job falls while aggregate grows; attribution heuristic only",
		},
		Summary:         summary,
		Jobs:            jobs,
		Events:          analyses,
		TopRepeatedJobs: topRepeated,
	}

	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fatalf("encode analysis: %v", err)
	}
	if err := os.WriteFile(*output, append(encoded, '\n'), 0644); err != nil {
		fatalf("write analysis: %v", err)
	}
	log.Printf("wrote %s", *output)
	printSummary(summary, topRepeated)
}

func collectSelectors(events []eventReport) (map[string][]string, map[string][]string) {
	instances := map[string]map[string]struct{}{}
	jobs := map[string]map[string]struct{}{}
	for _, event := range events {
		if instances[event.Cluster] == nil {
			instances[event.Cluster] = map[string]struct{}{}
		}
		instances[event.Cluster][event.Instance] = struct{}{}
		if jobs[event.Cluster] == nil {
			jobs[event.Cluster] = map[string]struct{}{}
		}
		jobs[event.Cluster][event.InternalJobID] = struct{}{}
	}
	return sortedSetMap(instances), sortedSetMap(jobs)
}

func sortedSetMap(input map[string]map[string]struct{}) map[string][]string {
	result := make(map[string][]string, len(input))
	for key, values := range input {
		for value := range values {
			result[key] = append(result[key], value)
		}
		sort.Strings(result[key])
	}
	return result
}

func uniqueJobKeys(events []eventReport) map[string]struct{} {
	result := map[string]struct{}{}
	for _, event := range events {
		result[jobKey(event.Cluster, event.JobID)] = struct{}{}
	}
	return result
}

func loadCgroup(ctx context.Context, client *http.Client, base string, jobs, instances map[string][]string, start, end time.Time) (metricIndex, error) {
	result := metricIndex{}
	for cluster, jobIDs := range jobs {
		query := fmt.Sprintf(`max by (instance, job_id, array_display_id, user) (node_ext_slurm_job_cgroup_memory_current_bytes{cluster=%q,job_id=~%s,instance=~%s})`, cluster, promRegex(jobIDs), promRegex(instances[cluster]))
		series, err := queryRangeChunked(ctx, client, base, query, start, end, metricQueryStep)
		if err != nil {
			return nil, fmt.Errorf("cluster %s: %w", cluster, err)
		}
		for _, item := range series {
			internal := item.Metric["job_id"]
			instance := item.Metric["instance"]
			user := item.Metric["user"]
			mergeMetric(result, cgroupKey(cluster, instance, internal, user), item.Values)
		}
		log.Printf("%s: loaded cgroup history for %d series", cluster, len(series))
	}
	return result, nil
}

func loadAggregateCgroup(ctx context.Context, client *http.Client, base string, instances map[string][]string, start, end time.Time) (metricIndex, error) {
	result := metricIndex{}
	for cluster, values := range instances {
		query := fmt.Sprintf(`sum by (instance) (max by (instance, job_id) (node_ext_slurm_job_cgroup_memory_current_bytes{cluster=%q,instance=~%s}))`, cluster, promRegex(values))
		series, err := queryRangeChunked(ctx, client, base, query, start, end, metricQueryStep)
		if err != nil {
			return nil, fmt.Errorf("cluster %s: %w", cluster, err)
		}
		for _, item := range series {
			mergeMetric(result, nodeKey(cluster, item.Metric["instance"]), item.Values)
		}
		log.Printf("%s: loaded node aggregate cgroup history for %d series", cluster, len(series))
	}
	return result, nil
}

func loadNodeMetric(ctx context.Context, client *http.Client, base, metric string, instances map[string][]string, start, end time.Time) (metricIndex, error) {
	result := metricIndex{}
	for cluster, values := range instances {
		query := fmt.Sprintf(`max by (instance) (%s{cluster=%q,instance=~%s})`, metric, cluster, promRegex(values))
		series, err := queryRangeChunked(ctx, client, base, query, start, end, nodeQueryStep)
		if err != nil {
			return nil, fmt.Errorf("%s cluster %s: %w", metric, cluster, err)
		}
		for _, item := range series {
			mergeMetric(result, nodeKey(cluster, item.Metric["instance"]), item.Values)
		}
		log.Printf("%s %s: loaded %d node series", cluster, metric, len(series))
	}
	return result, nil
}

func queryRangeChunked(ctx context.Context, client *http.Client, base, query string, start, end time.Time, step time.Duration) ([]prometheusSeries, error) {
	type accumulator struct {
		metric map[string]string
		values map[int64]json.RawMessage
	}
	seriesMap := map[string]*accumulator{}
	for cursor := start; !cursor.After(end); {
		chunkEnd := cursor.Add(24 * time.Hour)
		if chunkEnd.After(end) {
			chunkEnd = end
		}
		response, err := queryRange(ctx, client, base, query, cursor, chunkEnd, step)
		if err != nil {
			return nil, err
		}
		for _, item := range response {
			key := labelKey(item.Metric)
			entry := seriesMap[key]
			if entry == nil {
				entry = &accumulator{metric: item.Metric, values: map[int64]json.RawMessage{}}
				seriesMap[key] = entry
			}
			for _, pair := range item.Values {
				if len(pair) != 2 {
					continue
				}
				stamp, err := parseTimestamp(pair[0])
				if err != nil {
					continue
				}
				entry.values[stamp] = append(json.RawMessage(nil), pair[1]...)
			}
		}
		if !cursor.Before(chunkEnd) {
			break
		}
		cursor = chunkEnd.Add(step)
	}
	result := make([]prometheusSeries, 0, len(seriesMap))
	for _, entry := range seriesMap {
		stamps := make([]int64, 0, len(entry.values))
		for stamp := range entry.values {
			stamps = append(stamps, stamp)
		}
		sort.Slice(stamps, func(i, j int) bool { return stamps[i] < stamps[j] })
		values := make([][]json.RawMessage, 0, len(stamps))
		for _, stamp := range stamps {
			values = append(values, []json.RawMessage{json.RawMessage(strconv.FormatInt(stamp, 10)), entry.values[stamp]})
		}
		result = append(result, prometheusSeries{Metric: entry.metric, Values: values})
	}
	return result, nil
}

func queryRange(ctx context.Context, client *http.Client, base, query string, start, end time.Time, step time.Duration) ([]prometheusSeries, error) {
	endpoint, err := url.Parse(strings.TrimRight(base, "/") + "/api/v1/query_range")
	if err != nil {
		return nil, err
	}
	params := endpoint.Query()
	params.Set("query", query)
	params.Set("start", strconv.FormatFloat(float64(start.Unix()), 'f', 3, 64))
	params.Set("end", strconv.FormatFloat(float64(end.Unix()), 'f', 3, 64))
	params.Set("step", strconv.FormatFloat(step.Seconds(), 'f', 0, 64))
	endpoint.RawQuery = params.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, err
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(body)))
	}
	var decoded prometheusResponse
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, err
	}
	if decoded.Status != "success" {
		return nil, fmt.Errorf("prometheus %s: %s", decoded.ErrorType, decoded.Error)
	}
	return decoded.Data.Result, nil
}

func parseTimestamp(raw json.RawMessage) (int64, error) {
	var number float64
	if err := json.Unmarshal(raw, &number); err == nil {
		return int64(math.Round(number)), nil
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return 0, err
	}
	value, err := strconv.ParseFloat(text, 64)
	return int64(math.Round(value)), err
}

func parseValue(raw json.RawMessage) (float64, error) {
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return strconv.ParseFloat(text, 64)
	}
	var number float64
	if err := json.Unmarshal(raw, &number); err != nil {
		return 0, err
	}
	return number, nil
}

func mergeMetric(index metricIndex, key string, values [][]json.RawMessage) {
	for _, pair := range values {
		if len(pair) != 2 {
			continue
		}
		stamp, err := parseTimestamp(pair[0])
		if err != nil {
			continue
		}
		value, err := parseValue(pair[1])
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}
		at := time.Unix(stamp, 0).UTC()
		items := index[key]
		found := false
		for item := range items {
			if items[item].At.Equal(at) {
				if value > items[item].Value {
					items[item].Value = value
				}
				found = true
				break
			}
		}
		if !found {
			items = append(items, sample{At: at, Value: value})
		}
		index[key] = items
	}
	sort.Slice(index[key], func(i, j int) bool { return index[key][i].At.Before(index[key][j].At) })
}

func analyzeEvent(event eventReport, cgroup, aggregate, nodeUsage, vmstat metricIndex, observationEnd time.Time) eventAnalysis {
	result := eventAnalysis{
		Cluster: event.Cluster, Instance: event.Instance, Node: event.Node, JobID: event.JobID,
		InternalJobID: event.InternalJobID, User: event.User, AlertTime: event.AlertTime,
		AlertNodeMemoryUsageRatio:       event.AlertNodeMemoryUsageRatio,
		PredictedGrowthBytesAtAlert:     event.PredictedGrowthBytesAtAlert,
		After10mMaxNodeMemoryUsageRatio: event.After10mMaxNodeMemoryUsageRatio,
		After20mMaxNodeMemoryUsageRatio: event.After20mMaxNodeMemoryUsageRatio,
		After40mMaxNodeMemoryUsageRatio: event.After40mMaxNodeMemoryUsageRatio,
		After60mMaxNodeMemoryUsageRatio: event.After60mMaxNodeMemoryUsageRatio,
		JobFinalState:                   event.JobFinalState, JobStart: event.JobStart, JobEnd: event.JobEnd,
		RiskPointCount: event.RiskPointCount, RiskLastTime: event.RiskLastTime,
		NodePressureContext:         "alert - 6h to min(alert + 6h, observation end); independent of Job end",
		GrowthPatternEvidenceWindow: "alert - 20m to min(alert + 60m, job end/observation end)",
		DataQuality:                 "complete",
	}

	if result.AlertNodeMemoryUsageRatio != nil {
		result.AlertNodeMemoryBucket = ratioBucket(*result.AlertNodeMemoryUsageRatio, true)
	} else {
		result.AlertNodeMemoryBucket = "unknown"
		result.addQuality("missing_alert_node_usage")
	}

	jobSeries := cgroup[cgroupKey(event.Cluster, event.Instance, event.InternalJobID, event.User)]
	if value, ok := valueNear(jobSeries, event.AlertTime, 7*time.Minute); ok {
		result.AlertJobCgroupMemoryCurrent = &value
	} else {
		result.addQuality("missing_alert_job_cgroup")
	}
	pre := calculateWindow(jobSeries, event.AlertTime.Add(-window20m), event.AlertTime, 7*time.Minute, 7*time.Minute)
	result.Recent20mJobMemory = pre
	if !pre.Complete {
		result.addQuality("incomplete_recent_20m_job_cgroup")
	}

	bound, terminal := followupEnd(event, observationEnd)
	postSamples := selectSamples(jobSeries, event.AlertTime, bound)
	if len(postSamples) > 0 {
		maximum, peakAt := maxSample(postSamples)
		last := postSamples[len(postSamples)-1].Value
		result.PostAlertJobMemoryMax = &maximum
		result.PostAlertJobMemoryEnd = &last
		result.PostAlertJobMemoryComplete = terminal && completeWindow(postSamples, event.AlertTime, bound, 7*time.Minute, 7*time.Minute)
		if !result.PostAlertJobMemoryComplete && terminal {
			result.addQuality("incomplete_job_followup_cgroup")
		}
		_ = peakAt
	} else {
		result.addQuality("missing_job_followup_cgroup")
	}
	combined := append([]sample(nil), selectSamples(jobSeries, event.AlertTime.Add(-window20m), event.AlertTime)...)
	combined = append(combined, selectSamples(jobSeries, event.AlertTime.Add(1*time.Second), minTime(event.AlertTime.Add(postWindow), bound))...)
	if !pre.Complete || pre.SampleCount < 4 {
		result.GrowthPattern = "unknown_incomplete_recent_20m"
	} else {
		result.GrowthPattern = classifyGrowth(combined)
	}
	result.ShortGrowthThenStoppedOrFell = result.GrowthPattern == "short_spike_then_stable" || result.GrowthPattern == "growth_then_fast_drop"

	if event.After10mMaxNodeMemoryUsageRatio != nil || event.After20mMaxNodeMemoryUsageRatio != nil || event.After40mMaxNodeMemoryUsageRatio != nil || event.After60mMaxNodeMemoryUsageRatio != nil {
		var peak float64
		for _, value := range []*float64{event.After10mMaxNodeMemoryUsageRatio, event.After20mMaxNodeMemoryUsageRatio, event.After40mMaxNodeMemoryUsageRatio, event.After60mMaxNodeMemoryUsageRatio} {
			if value != nil && (result.Post60mNodePeak == nil || *value > peak) {
				peak = *value
				result.Post60mNodePeak = &peak
			}
		}
	}
	if result.Post60mNodePeak != nil {
		result.Post60mNodePeakBucket = ratioBucket(*result.Post60mNodePeak, false)
	} else {
		result.Post60mNodePeakBucket = "unknown"
		result.addQuality("incomplete_post_60m_node_usage")
	}

	result.RemainingLifeBucket, result.RemainingSeconds = remainingLife(event)
	if event.JobFinalState == "" || event.JobEnd == nil {
		result.addQuality("unknown_job_lifecycle")
	}

	usageSamples := nodeUsage[nodeKey(event.Cluster, event.Instance)]
	pressureStart := event.AlertTime.Add(-pressureContext)
	// Node pressure is a node-level context, so do not truncate it at Job end;
	// a Job can finish while the node remains busy with other workloads.
	pressureEnd := minTime(event.AlertTime.Add(pressureContext), observationEnd)
	pressureSamples := selectSamples(usageSamples, pressureStart, pressureEnd)
	if len(pressureSamples) >= 2 {
		var sum float64
		var elevated, high, high95 int
		maxValue := pressureSamples[0].Value
		for _, item := range pressureSamples {
			sum += item.Value
			if item.Value >= 0.90 {
				high++
			}
			if item.Value >= 0.80 {
				elevated++
			}
			if item.Value >= 0.95 {
				high95++
			}
			if item.Value > maxValue {
				maxValue = item.Value
			}
		}
		mean := sum / float64(len(pressureSamples))
		coverage := coverageFraction(pressureSamples, pressureStart, pressureEnd, nodeQueryStep)
		result.NodePressureSamples = len(pressureSamples)
		result.NodePressureCoverage = coverage
		result.NodePressure80Ratio = float64(elevated) / float64(len(pressureSamples))
		result.NodePressureHighRatio = float64(high) / float64(len(pressureSamples))
		result.NodePressure95Ratio = float64(high95) / float64(len(pressureSamples))
		result.NodePressureMax = &maxValue
		result.NodePressureMean = &mean
		result.NodeLongHighPressure = coverage >= 0.50 && result.NodePressureHighRatio >= 0.50 && float64(len(pressureSamples))*nodeQueryStep.Seconds() >= 2*time.Hour.Seconds()
		result.NodeLongElevatedPressure = coverage >= 0.50 && result.NodePressure80Ratio >= 0.50 && float64(len(pressureSamples))*nodeQueryStep.Seconds() >= 2*time.Hour.Seconds()
		if coverage < 0.50 {
			result.addQuality("incomplete_node_pressure_context")
		}
	} else {
		result.addQuality("missing_node_pressure_context")
	}

	aggregateSamples := aggregate[nodeKey(event.Cluster, event.Instance)]
	aggregateStats := calculateWindow(aggregateSamples, event.AlertTime.Add(-window20m), event.AlertTime, 7*time.Minute, 7*time.Minute)
	result.NodeAggregateRecent20m = aggregateStats
	if pre.Complete && aggregateStats.Complete && aggregateStats.Growth != nil && pre.Growth != nil && *aggregateStats.Growth > 0 {
		share := *pre.Growth / *aggregateStats.Growth
		result.JobGrowthShare = &share
		result.JobNotMainGrowthSource = share < 0.50
		if *pre.Growth < 0 {
			result.JobNotMainGrowthSource = true
		}
	} else if !aggregateStats.Complete {
		result.addQuality("incomplete_node_aggregate_cgroup")
	} else {
		result.addQuality("insufficient_node_aggregate_growth_attribution")
	}

	counterSamples := vmstat[nodeKey(event.Cluster, event.Instance)]
	afterAt := bound
	if value, ok := valueNear(counterSamples, event.AlertTime, 90*time.Second); ok {
		result.VmstatOOMKillBefore = &value
	}
	if value, ok := valueNear(counterSamples, afterAt, 90*time.Second); ok {
		result.VmstatOOMKillAfter = &value
	}
	if result.VmstatOOMKillBefore != nil && result.VmstatOOMKillAfter != nil {
		delta := *result.VmstatOOMKillAfter - *result.VmstatOOMKillBefore
		increased := delta > 0.0001
		result.VmstatOOMKillDelta = &delta
		result.VmstatOOMKillIncreased = &increased
	} else {
		result.addQuality("missing_vmstat_boundary")
	}

	return result
}

func (result *eventAnalysis) addQuality(reason string) {
	if result.DataQuality == "complete" {
		result.DataQuality = "partial_or_unknown"
	}
	result.DataQualityReasons = append(result.DataQualityReasons, reason)
}

func aggregateJobs(events []eventAnalysis) []jobAnalysis {
	groups := map[string][]eventAnalysis{}
	for _, event := range events {
		// Notification/replay JobID semantics are the displayed JobID.  The
		// internal ID remains available for the cgroup lookup and evidence.
		key := jobKey(event.Cluster, event.JobID)
		groups[key] = append(groups[key], event)
	}
	result := make([]jobAnalysis, 0, len(groups))
	for _, group := range groups {
		sort.Slice(group, func(i, j int) bool {
			if group[i].AlertTime != group[j].AlertTime {
				return group[i].AlertTime.Before(group[j].AlertTime)
			}
			return group[i].Node < group[j].Node
		})
		first := group[0]
		nodes := make([]string, 0, len(group))
		seenNodes := map[string]struct{}{}
		riskSamples := 0
		for _, event := range group {
			if _, ok := seenNodes[event.Node]; !ok {
				seenNodes[event.Node] = struct{}{}
				nodes = append(nodes, event.Node)
			}
			riskSamples += event.RiskPointCount
		}
		sort.Strings(nodes)
		result = append(result, jobAnalysis{
			Cluster: first.Cluster, JobID: first.JobID, InternalJobID: first.InternalJobID, User: first.User,
			AlertTime: first.AlertTime, EventCount: len(group), RiskSamples: riskSamples, Nodes: nodes,
			FinalState: first.JobFinalState, FirstEvent: first, NodeEvents: group,
			GrowthPattern: first.GrowthPattern, AlertBucket: first.AlertNodeMemoryBucket,
			PostBucket: first.Post60mNodePeakBucket, LifeBucket: first.RemainingLifeBucket,
			LongHigh: first.NodeLongHighPressure, NotMain: first.JobNotMainGrowthSource,
			LongElevated:    first.NodeLongElevatedPressure,
			ElevatedNotMain: first.NodeLongElevatedPressure && first.JobNotMainGrowthSource,
			ShortStopped:    first.ShortGrowthThenStoppedOrFell,
		})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].AlertTime != result[j].AlertTime {
			return result[i].AlertTime.Before(result[j].AlertTime)
		}
		return result[i].JobID < result[j].JobID
	})
	return result
}

func buildSummary(jobs []jobAnalysis, events []eventAnalysis) analysisSummary {
	result := analysisSummary{
		PotentialFalsePositiveJobs: len(jobs), PotentialFalsePositiveEvents: len(events),
		AlertNodeBuckets: map[string]countShare{}, PostNodePeakBuckets: map[string]countShare{},
		GrowthPatterns: map[string]countShare{}, RemainingLifeBuckets: map[string]countShare{},
	}
	vmstatJobKeys := map[string]struct{}{}
	for _, job := range jobs {
		incShare(result.AlertNodeBuckets, job.AlertBucket, len(jobs))
		incShare(result.PostNodePeakBuckets, job.PostBucket, len(jobs))
		incShare(result.GrowthPatterns, job.GrowthPattern, len(jobs))
		incShare(result.RemainingLifeBuckets, job.LifeBucket, len(jobs))
		if job.LongHigh {
			result.LongHighPressureJobs.Count++
		}
		if job.LongElevated {
			result.LongElevatedPressureJobs.Count++
		}
		if job.LongHigh && job.NotMain {
			result.LongHighNotMainJobs.Count++
		}
		if job.ElevatedNotMain {
			result.LongElevatedNotMainJobs.Count++
		}
		if job.NotMain {
			result.NotMainGrowthSourceJobs.Count++
		}
		if job.ShortStopped {
			result.ShortGrowthStoppedOrFellJobs.Count++
		}
		if job.PostBucket == "60-70%" || job.PostBucket == "70-80%" {
			result.NeverOver80Within60mJobs.Count++
		}
		if job.AlertBucket == "60-70%" {
			result.Alert60To70Jobs.Count++
		}
		if job.LifeBucket == "<10m" {
			result.EndedWithin10mJobs.Count++
		}
		if job.LifeBucket == "<10m" || job.LifeBucket == "10-30m" {
			result.EndedWithin30mJobs.Count++
		}
	}
	for _, event := range events {
		if event.VmstatOOMKillIncreased != nil && *event.VmstatOOMKillIncreased {
			result.VmstatIncreaseEvents++
			vmstatJobKeys[jobKey(event.Cluster, event.JobID)] = struct{}{}
		}
		if event.DataQuality != "complete" {
			result.DataUnknownEvents++
		}
		result.RiskSampleTotal += event.RiskPointCount
	}
	result.VmstatIncreaseJobs.Count = len(vmstatJobKeys)
	setPercents(&result, len(jobs))
	ordered := append([]jobAnalysis(nil), jobs...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].RiskSamples > ordered[j].RiskSamples })
	for i := 0; i < len(ordered) && i < 10; i++ {
		result.Top10RiskSampleShare += float64(ordered[i].RiskSamples)
	}
	if result.RiskSampleTotal > 0 {
		result.Top10RiskSampleShare /= float64(result.RiskSampleTotal)
	}
	return result
}

func incShare(target map[string]countShare, key string, denominator int) {
	item := target[key]
	item.Count++
	if denominator > 0 {
		item.Percent = float64(item.Count) / float64(denominator) * 100
	}
	target[key] = item
}

func setPercents(summary *analysisSummary, denominator int) {
	for _, target := range []*countShare{&summary.LongHighPressureJobs, &summary.LongElevatedPressureJobs, &summary.LongHighNotMainJobs, &summary.LongElevatedNotMainJobs, &summary.NotMainGrowthSourceJobs, &summary.ShortGrowthStoppedOrFellJobs, &summary.NeverOver80Within60mJobs, &summary.Alert60To70Jobs, &summary.EndedWithin10mJobs, &summary.EndedWithin30mJobs, &summary.VmstatIncreaseJobs} {
		if denominator > 0 {
			target.Percent = float64(target.Count) / float64(denominator) * 100
		}
	}
}

func calculateWindow(values []sample, start, end time.Time, endpointTolerance, maxGap time.Duration) windowStats {
	selected := selectSamples(values, start, end)
	result := windowStats{SampleCount: len(selected)}
	if len(selected) == 0 {
		return result
	}
	result.ObservedSeconds = selected[len(selected)-1].At.Sub(selected[0].At).Seconds()
	for i := 1; i < len(selected); i++ {
		gap := selected[i].At.Sub(selected[i-1].At).Seconds()
		if gap > result.MaxGapSeconds {
			result.MaxGapSeconds = gap
		}
	}
	result.Complete = completeWindow(selected, start, end, endpointTolerance, maxGap)
	maximum, peakAt := maxSample(selected)
	minValue := selected[0].Value
	for _, item := range selected {
		if item.Value < minValue {
			minValue = item.Value
		}
	}
	startValue := selected[0].Value
	endValue := selected[len(selected)-1].Value
	growth := endValue - startValue
	slope := linearSlope(selected)
	result.Start = &startValue
	result.End = &endValue
	result.Growth = &growth
	result.Slope = &slope
	result.Min = &minValue
	result.Max = &maximum
	result.PeakAt = &peakAt
	positive, negative := stepRatios(selected)
	result.PositiveStepRatio = &positive
	result.NegativeStepRatio = &negative
	return result
}

func completeWindow(values []sample, start, end time.Time, endpointTolerance, maxGap time.Duration) bool {
	if len(values) < 2 || !start.Before(end) {
		return false
	}
	if values[0].At.Sub(start) > endpointTolerance || end.Sub(values[len(values)-1].At) > endpointTolerance {
		return false
	}
	for i := 1; i < len(values); i++ {
		if values[i].At.Sub(values[i-1].At) > maxGap {
			return false
		}
	}
	return true
}

func selectSamples(values []sample, start, end time.Time) []sample {
	if len(values) == 0 || !start.Before(end) {
		return nil
	}
	result := make([]sample, 0)
	for _, item := range values {
		if !item.At.Before(start) && !item.At.After(end) && !math.IsNaN(item.Value) && !math.IsInf(item.Value, 0) {
			result = append(result, item)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].At.Before(result[j].At) })
	return result
}

func maxSample(values []sample) (float64, time.Time) {
	maximum := values[0].Value
	at := values[0].At
	for _, item := range values[1:] {
		if item.Value > maximum {
			maximum = item.Value
			at = item.At
		}
	}
	return maximum, at
}

func linearSlope(values []sample) float64 {
	if len(values) < 2 {
		return 0
	}
	base := values[0].At
	var xMean, yMean float64
	for _, item := range values {
		xMean += item.At.Sub(base).Seconds()
		yMean += item.Value
	}
	xMean /= float64(len(values))
	yMean /= float64(len(values))
	var numerator, denominator float64
	for _, item := range values {
		x := item.At.Sub(base).Seconds() - xMean
		numerator += x * (item.Value - yMean)
		denominator += x * x
	}
	if denominator == 0 {
		return 0
	}
	return numerator / denominator
}

func stepRatios(values []sample) (float64, float64) {
	if len(values) < 2 {
		return 0, 0
	}
	positive, negative := 0, 0
	for i := 1; i < len(values); i++ {
		if values[i].Value > values[i-1].Value {
			positive++
		} else if values[i].Value < values[i-1].Value {
			negative++
		}
	}
	denominator := len(values) - 1
	return float64(positive) / float64(denominator), float64(negative) / float64(denominator)
}

func classifyGrowth(values []sample) string {
	if len(values) < 4 {
		return "unknown_insufficient_cgroup"
	}
	minValue := values[0].Value
	maxValue, maxAt := maxSample(values)
	for _, item := range values {
		if item.Value < minValue {
			minValue = item.Value
		}
	}
	scale := math.Max(math.Abs(maxValue), 1)
	rangeValue := maxValue - minValue
	rangeRatio := rangeValue / scale
	start := values[0].Value
	end := values[len(values)-1].Value
	endRatio := (end - start) / scale
	slope := linearSlope(values)
	positive, negative := stepRatios(values)
	if rangeRatio <= 0.10 && math.Abs(endRatio) <= 0.05 {
		return "basically_stable"
	}
	peakDrop := maxValue - end
	peakDropRatio := 0.0
	if rangeValue > 0 {
		peakDropRatio = peakDrop / rangeValue
	}
	peakPosition := maxAt.Sub(values[0].At).Seconds() / values[len(values)-1].At.Sub(values[0].At).Seconds()
	tailStart := len(values) * 2 / 3
	if tailStart < 1 {
		tailStart = 1
	}
	tail := values[tailStart:]
	tailMin, _ := maxSample(tail)
	tailMax, _ := maxSample(tail)
	for _, item := range tail {
		if item.Value < tailMin {
			tailMin = item.Value
		}
		if item.Value > tailMax {
			tailMax = item.Value
		}
	}
	tailRangeRatio := (tailMax - tailMin) / scale
	if rangeRatio >= 0.15 && peakDropRatio >= 0.30 && end <= start+0.20*rangeValue && peakPosition >= 0.20 {
		return "growth_then_fast_drop"
	}
	if rangeRatio >= 0.15 && peakDropRatio < 0.20 && tailRangeRatio <= 0.15 && peakPosition <= 0.75 {
		return "short_spike_then_stable"
	}
	if rangeRatio >= 0.15 && positive >= 0.20 && negative >= 0.20 {
		return "fluctuating"
	}
	if slope > 0 && endRatio >= 0.10 && positive >= 0.55 {
		return "sustained_growth"
	}
	if slope > 0 && end > start {
		return "sustained_growth_weak"
	}
	return "basically_stable_or_mixed"
}

func followupEnd(event eventReport, observationEnd time.Time) (time.Time, bool) {
	if event.JobEnd != nil && event.JobEnd.Before(observationEnd) && event.AlertTime.Before(*event.JobEnd) {
		return *event.JobEnd, true
	}
	return observationEnd, false
}

func remainingLife(event eventReport) (string, *float64) {
	if event.JobEnd == nil || !event.AlertTime.Before(*event.JobEnd) {
		return "unknown", nil
	}
	seconds := event.JobEnd.Sub(event.AlertTime).Seconds()
	value := seconds
	if seconds < 10*60 {
		return "<10m", &value
	}
	if seconds < 30*60 {
		return "10-30m", &value
	}
	if seconds < 60*60 {
		return "30-60m", &value
	}
	if seconds <= 6*60*60 {
		return "1-6h", &value
	}
	return ">6h", &value
}

func ratioBucket(value float64, alert bool) string {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return "unknown"
	}
	if value < 0.60 {
		return "<60%"
	}
	if value < 0.70 {
		return "60-70%"
	}
	if value < 0.80 {
		return "70-80%"
	}
	if value < 0.90 {
		return "80-90%"
	}
	if value < 0.95 {
		return "90-95%"
	}
	if alert {
		return ">=95%"
	}
	return ">=95%"
}

func coverageFraction(values []sample, start, end time.Time, step time.Duration) float64 {
	if len(values) < 2 || !start.Before(end) {
		return 0
	}
	observed := values[len(values)-1].At.Sub(values[0].At).Seconds()
	return math.Min(1, observed/(end.Sub(start).Seconds()))
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func jobKey(cluster, internal string) string {
	return cluster + "\x00" + internal
}

func cgroupKey(cluster, instance, internal, user string) string {
	return cluster + "\x00" + instance + "\x00" + internal + "\x00" + user
}

func nodeKey(cluster, instance string) string {
	return cluster + "\x00" + instance
}

func labelKey(labels map[string]string) string {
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

func promRegex(values []string) string {
	escaped := make([]string, 0, len(values))
	for _, value := range values {
		escaped = append(escaped, regexp.QuoteMeta(value))
	}
	return strconv.Quote("^(" + strings.Join(escaped, "|") + ")$")
}

func valueNear(values []sample, at time.Time, tolerance time.Duration) (float64, bool) {
	if len(values) == 0 {
		return 0, false
	}
	index := sort.Search(len(values), func(i int) bool { return !values[i].At.Before(at) })
	best := -1
	if index < len(values) {
		best = index
	}
	if index > 0 && (best < 0 || absDuration(values[index-1].At.Sub(at)) < absDuration(values[best].At.Sub(at))) {
		best = index - 1
	}
	if best < 0 || absDuration(values[best].At.Sub(at)) > tolerance {
		return 0, false
	}
	return values[best].Value, true
}

func absDuration(value time.Duration) time.Duration {
	if value < 0 {
		return -value
	}
	return value
}

func eventKey(event eventAnalysis) string {
	return jobKey(event.Cluster, event.InternalJobID)
}

func printSummary(summary analysisSummary, top []jobAnalysis) {
	fmt.Printf("20m/20m Potential false positives: %d JobIDs, %d node-job events\n", summary.PotentialFalsePositiveJobs, summary.PotentialFalsePositiveEvents)
	fmt.Printf("A alert 60-70%%: %d (%.1f%%); B never >80%% in 60m: %d (%.1f%%)\n", summary.Alert60To70Jobs.Count, summary.Alert60To70Jobs.Percent, summary.NeverOver80Within60mJobs.Count, summary.NeverOver80Within60mJobs.Percent)
	fmt.Printf("C short growth stopped/fell: %d (%.1f%%); D strict long-high+not-main: %d (%.1f%%); local not-main attribution: %d (%.1f%%); E end <10m: %d (%.1f%%), <30m: %d (%.1f%%)\n", summary.ShortGrowthStoppedOrFellJobs.Count, summary.ShortGrowthStoppedOrFellJobs.Percent, summary.LongHighNotMainJobs.Count, summary.LongHighNotMainJobs.Percent, summary.NotMainGrowthSourceJobs.Count, summary.NotMainGrowthSourceJobs.Percent, summary.EndedWithin10mJobs.Count, summary.EndedWithin10mJobs.Percent, summary.EndedWithin30mJobs.Count, summary.EndedWithin30mJobs.Percent)
	fmt.Printf("long-high(>=90%%) jobs: %d (%.1f%%); long-elevated(>=80%%) jobs: %d (%.1f%%); vmstat counter increased on unique jobs: %d (%.1f%%), events=%d; top10 risk-sample share: %.1f%%\n", summary.LongHighPressureJobs.Count, summary.LongHighPressureJobs.Percent, summary.LongElevatedPressureJobs.Count, summary.LongElevatedPressureJobs.Percent, summary.VmstatIncreaseJobs.Count, summary.VmstatIncreaseJobs.Percent, summary.VmstatIncreaseEvents, summary.Top10RiskSampleShare*100)
	fmt.Println("growth patterns:")
	keys := make([]string, 0, len(summary.GrowthPatterns))
	for key := range summary.GrowthPatterns {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		item := summary.GrowthPatterns[key]
		fmt.Printf("  %s: %d (%.1f%%)\n", key, item.Count, item.Percent)
	}
	if len(top) > 0 {
		fmt.Println("top repeated jobs:")
		for _, job := range top {
			fmt.Printf("  %s/%s risk_samples=%d events=%d alert=%s pattern=%s alert_node=%s post60=%s state=%s\n", job.Cluster, job.JobID, job.RiskSamples, job.EventCount, job.AlertTime.UTC().Format(time.RFC3339), job.GrowthPattern, job.AlertBucket, job.PostBucket, job.FinalState)
		}
	}
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func fatalf(format string, args ...interface{}) {
	log.Fatalf(format, args...)
}
