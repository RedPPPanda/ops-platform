package builtin

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

const (
	gpfsUserQuotaObject = "gpfs_user_quota"
	slurmJobObject      = "slurm_job"
)

var observationComparisonOperators = []string{"<", "<=", "==", "!=", ">=", ">"}

func (provider *StorageQuotaProvider) Capabilities() extensions.CapabilityCatalog {
	return extensions.CapabilityCatalog{
		ContractVersion: extensions.ContractVersion,
		ProviderKey:     StorageQuotaExtensionKey,
		Version:         "1.0.0",
		Objects: []extensions.ObjectDescriptor{
			gpfsUserQuotaObjectDescriptor(),
		},
		Metrics: []extensions.MetricDescriptor{
			gpfsNumberMetric("gpfs_usage_ratio", "GPFS 使用率（比例）", "ratio", "gauge"),
			gpfsNumberMetric("gpfs_usage_percent", "GPFS 使用率", "%", "gauge"),
			gpfsNumberMetric("gpfs_used_bytes", "GPFS 已用容量", "bytes", "gauge"),
			gpfsNumberMetric("gpfs_quota_bytes", "GPFS 配额容量", "bytes", "gauge"),
			gpfsNumberMetric("gpfs_limit_bytes", "GPFS 硬限额", "bytes", "gauge"),
		},
	}
}

func gpfsNumberMetric(key, displayName, unit, semanticType string) extensions.MetricDescriptor {
	return extensions.MetricDescriptor{
		Key:          key,
		DisplayName:  displayName,
		ObjectType:   gpfsUserQuotaObject,
		ValueType:    extensions.MetricValueNumber,
		Unit:         unit,
		SemanticType: semanticType,
		Operators:    append([]string(nil), observationComparisonOperators...),
		Aggregations: []string{"max", "min", "avg"},
		Dimensions:   []string{"cluster_code", "user", "filesystem", "fileset", "quota_scope", "object_type", "object_id"},
		Filterable:   true,
		Groupable:    true,
	}
}

func gpfsUserQuotaObjectDescriptor() extensions.ObjectDescriptor {
	return extensions.ObjectDescriptor{
		Key:         gpfsUserQuotaObject,
		DisplayName: "GPFS 用户配额",
		// fileset remains in the identity even when empty: an empty source
		// value represents filesystem-level quota and must not be rewritten to
		// the named "root" fileset.
		IdentityFields:  []string{"cluster_id", "filesystem", "fileset", "user"},
		DimensionFields: []string{"cluster_code", "quota_scope", "object_type", "object_name", "object_id"},
		DisplayFields:   []string{"cluster_code", "filesystem", "quota_scope", "fileset", "user"},
	}
}

func (provider *StorageQuotaProvider) Observe(ctx context.Context, request extensions.ObservationRequest) (extensions.ObservationResult, error) {
	if provider == nil {
		return extensions.ObservationResult{}, fmt.Errorf("storage quota provider is required")
	}
	if err := request.Validate(); err != nil {
		return extensions.ObservationResult{}, err
	}
	if request.Runtime.StorageQuota == nil {
		return extensions.ObservationResult{}, fmt.Errorf("storage quota data source capability is required")
	}
	policy := jsonObject(request.Config["policy"])
	maxAge := durationSeconds(policy["sample_max_age_seconds"], 15*time.Minute)
	if maxAge <= 0 {
		return extensions.ObservationResult{}, fmt.Errorf("storage quota sample_max_age_seconds must be positive")
	}
	queryResult, err := request.Runtime.StorageQuota.Query(ctx, extensions.StorageQuotaAlertQuery{
		ClusterCodes: stringList(jsonObject(request.Config["source"])["cluster_codes"]),
		Now:          request.Now,
		MaxAge:       maxAge,
	})
	if err != nil {
		return extensions.ObservationResult{}, err
	}
	result := extensions.ObservationResult{
		Quality: queryResult.Quality,
		Stats:   ensureJSONB(queryResult.Stats),
	}
	invalid := 0
	for _, record := range queryResult.Records {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if record.Sample.ClusterID == 0 || strings.TrimSpace(record.Sample.ObjectName) == "" || strings.TrimSpace(record.IdentityKey) == "" || record.ObservedAt.IsZero() || models.ValidateStorageQuotaScope(record.Sample.QuotaScope, record.Sample.Fileset) != nil || !finiteObservationNumber(record.Ratio) || record.Ratio < 0 {
			invalid++
			continue
		}
		identity, identityErr := storageQuotaObservationIdentity(record)
		if identityErr != nil {
			invalid++
			continue
		}
		dimensions := storageQuotaObservationDimensions(record.Sample)
		if err := appendObservation(&result, gpfsUserQuotaObject, identity, "gpfs_usage_ratio", record.Ratio, dimensions, record.ObservedAt, request.Now); err != nil {
			invalid++
			continue
		}
		if err := appendObservation(&result, gpfsUserQuotaObject, identity, "gpfs_usage_percent", record.Ratio*100, dimensions, record.ObservedAt, request.Now); err != nil {
			invalid++
		}
		appendStorageQuotaValue(&result, identity, dimensions, "gpfs_used_bytes", record.Sample.BlockUsageBytes, record.ObservedAt, request.Now, &invalid)
		appendStorageQuotaValue(&result, identity, dimensions, "gpfs_quota_bytes", record.Sample.BlockQuotaBytes, record.ObservedAt, request.Now, &invalid)
		appendStorageQuotaValue(&result, identity, dimensions, "gpfs_limit_bytes", record.Sample.BlockLimitBytes, record.ObservedAt, request.Now, &invalid)
	}
	result.Stats["observations"] = len(result.Observations)
	if invalid > 0 {
		result.Stats["invalid"] = invalid
		result.Quality = append(result.Quality, extensions.DataQuality{
			Status:  extensions.DataQualityPartial,
			Code:    "gpfs_observation_invalid",
			Message: fmt.Sprintf("%d GPFS quota record(s) could not become observations", invalid),
		})
	}
	return result, nil
}

func storageQuotaObservationIdentity(record extensions.StorageQuotaAlertRecord) (extensions.ObjectIdentity, error) {
	sample := record.Sample
	clusterCode := strings.TrimSpace(sample.Cluster.Code)
	if clusterCode == "" {
		clusterCode = strings.TrimSpace(sample.Cluster.Name)
	}
	return extensions.NewObjectIdentity(gpfsUserQuotaObjectDescriptor(), models.JSONB{
		"cluster_id": sample.ClusterID, "cluster_code": clusterCode,
		"filesystem": sample.Filesystem, "fileset": sample.Fileset,
		"quota_scope": sample.QuotaScope,
		"object_type": sample.ObjectType, "object_name": sample.ObjectName,
		"object_id": sample.ObjectID, "user": sample.ObjectName,
	})
}

func storageQuotaObservationDimensions(sample models.StorageQuotaSample) models.JSONB {
	clusterCode := strings.TrimSpace(sample.Cluster.Code)
	if clusterCode == "" {
		clusterCode = strings.TrimSpace(sample.Cluster.Name)
	}
	return models.JSONB{
		"cluster_id": sample.ClusterID, "cluster_code": clusterCode,
		"filesystem": sample.Filesystem, "fileset": sample.Fileset, "quota_scope": sample.QuotaScope,
		"object_type": sample.ObjectType, "object_name": sample.ObjectName,
		"object_id": sample.ObjectID, "user": sample.ObjectName,
	}
}

func appendStorageQuotaValue(result *extensions.ObservationResult, identity extensions.ObjectIdentity, dimensions models.JSONB, metricKey string, value *float64, sourceTimestamp, observedAt time.Time, invalid *int) {
	if value == nil {
		return
	}
	if err := appendObservation(result, gpfsUserQuotaObject, identity, metricKey, *value, dimensions, sourceTimestamp, observedAt); err != nil {
		(*invalid)++
	}
}

func (provider *SlurmOOMRiskProvider) Capabilities() extensions.CapabilityCatalog {
	return extensions.CapabilityCatalog{
		ContractVersion: extensions.ContractVersion,
		ProviderKey:     SlurmOOMRiskExtensionKey,
		Version:         "1.0.0",
		Objects: []extensions.ObjectDescriptor{
			slurmJobObjectDescriptor(),
			slurmNodeObjectDescriptor(),
		},
		Metrics: []extensions.MetricDescriptor{
			slurmNumberMetric("memory_current_bytes", "作业当前内存", "bytes", "gauge"),
			slurmNumberMetric("memory_predicted_growth_bytes", "预测内存增长", "bytes", "derived"),
			slurmNumberMetric("memory_predicted_bytes", "预测内存占用", "bytes", "derived"),
			slurmNumberMetric("node_memory_usage_percent", "节点内存使用率", "%", "gauge"),
			slurmNumberMetric("node_memory_available_bytes", "节点可用内存", "bytes", "gauge"),
			{
				Key: "oom_job_memory_growth_positive", DisplayName: "作业内存增长趋势为正", ObjectType: slurmJobObject,
				ValueType: extensions.MetricValueBoolean, SemanticType: "derived",
				Operators: []string{"==", "!="}, Dimensions: []string{"cluster_code", "user", "job_name", "partition"},
				Filterable: true, Groupable: true,
			},
			{
				Key: "oom_node_forecast_exceeds_available", DisplayName: "节点预测内存需求超过可用内存", ObjectType: slurmJobObject,
				ValueType: extensions.MetricValueBoolean, SemanticType: "derived",
				Operators: []string{"==", "!="}, Dimensions: []string{"cluster_code", "user", "job_name", "partition", "node"},
				Filterable: true, Groupable: true,
			},
			{
				// Kept during migration as the exact legacy complete-risk output;
				// SlurmOOMRiskRuleDefinition intentionally does not consume it.
				Key: "oom_risk_detected", DisplayName: "内存耗尽风险", ObjectType: slurmJobObject,
				ValueType: extensions.MetricValueBoolean, SemanticType: "derived",
				Operators: []string{"==", "!="}, Dimensions: []string{"cluster_code", "user", "job_name", "partition"},
				Filterable: true, Groupable: true,
			},
			{
				Key: "job_state", DisplayName: "作业状态", ObjectType: slurmJobObject,
				ValueType: extensions.MetricValueString, SemanticType: "state",
				Operators: []string{"==", "!="}, Dimensions: []string{"cluster_code", "user", "job_name", "partition"},
				Filterable: true, Groupable: true,
			},
			slurmNodeNumberMetric("node_risk_memory_usage_percent", "节点内存使用率（Node Risk）", "%", "gauge"),
			slurmNodeNumberMetric("node_risk_memory_delta_10m_percent", "节点 10 分钟内存增长（百分点）", "percentage_points", "derived"),
		},
	}
}

func slurmNumberMetric(key, displayName, unit, semanticType string) extensions.MetricDescriptor {
	return extensions.MetricDescriptor{
		Key:          key,
		DisplayName:  displayName,
		ObjectType:   slurmJobObject,
		ValueType:    extensions.MetricValueNumber,
		Unit:         unit,
		SemanticType: semanticType,
		Operators:    append([]string(nil), observationComparisonOperators...),
		Aggregations: []string{"max", "min", "avg"},
		Dimensions:   []string{"cluster_code", "user", "node", "job_name", "partition", "internal_job_id"},
		Filterable:   true,
		Groupable:    true,
	}
}

func slurmNodeNumberMetric(key, displayName, unit, semanticType string) extensions.MetricDescriptor {
	return extensions.MetricDescriptor{
		Key:          key,
		DisplayName:  displayName,
		ObjectType:   slurmNodeObject,
		ValueType:    extensions.MetricValueNumber,
		Unit:         unit,
		SemanticType: semanticType,
		Operators:    append([]string(nil), observationComparisonOperators...),
		Aggregations: []string{"max", "min", "avg"},
		Dimensions:   []string{"cluster_code", "node", "instance"},
		Filterable:   true,
		Groupable:    true,
	}
}

func slurmJobObjectDescriptor() extensions.ObjectDescriptor {
	return extensions.ObjectDescriptor{
		Key:             slurmJobObject,
		DisplayName:     "Slurm 作业",
		IdentityFields:  []string{"cluster_id", "job_id"},
		DimensionFields: []string{"cluster_code", "user", "node", "job_name", "partition", "internal_job_id"},
		DisplayFields:   []string{"cluster_code", "job_id", "user", "job_name", "partition", "node"},
	}
}

func (provider *SlurmOOMRiskProvider) Observe(ctx context.Context, request extensions.ObservationRequest) (extensions.ObservationResult, error) {
	if provider == nil {
		return extensions.ObservationResult{}, fmt.Errorf("slurm OOM risk provider is required")
	}
	if err := request.Validate(); err != nil {
		return extensions.ObservationResult{}, err
	}
	if request.Runtime.SlurmOOMRisk == nil {
		return extensions.ObservationResult{}, fmt.Errorf("slurm OOM risk data source capability is required")
	}
	queryResult, err := request.Runtime.SlurmOOMRisk.Query(ctx, extensions.SlurmOOMRiskQuery{Config: request.Config, Now: request.Now})
	if err != nil {
		return extensions.ObservationResult{}, err
	}
	result := extensions.ObservationResult{
		Quality: queryResult.Quality,
		Stats:   ensureJSONB(queryResult.Stats),
	}
	invalid := 0
	for _, record := range queryResult.Records {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if record.ClusterID == 0 || strings.TrimSpace(record.JobID) == "" || strings.TrimSpace(record.User) == "" || strings.TrimSpace(record.JobName) == "" || strings.TrimSpace(record.Partition) == "" || record.ObservedAt.IsZero() {
			invalid++
			continue
		}
		identity, identityErr := slurmJobObservationIdentity(record)
		if identityErr != nil {
			invalid++
			continue
		}
		dimensions := slurmJobObservationDimensions(record, "")
		// Preserve the old complete-risk result for shadow comparison. The
		// public OOM RuleDefinition uses the factual/necessary derived metrics
		// below instead of this migration baseline.
		if err := appendObservation(&result, slurmJobObject, identity, "oom_risk_detected", true, dimensions, record.ObservedAt, request.Now); err != nil {
			invalid++
			continue
		}
		if err := appendObservation(&result, slurmJobObject, identity, "oom_job_memory_growth_positive", true, dimensions, record.ObservedAt, request.Now); err != nil {
			invalid++
		}
		if !record.RunningStateObservedAt.IsZero() {
			if err := appendObservation(&result, slurmJobObject, identity, "job_state", "RUNNING", dimensions, record.RunningStateObservedAt, request.Now); err != nil {
				invalid++
			}
		} else {
			// The old adapter did not expose the running-state sample timestamp.
			// Do not assign the risk query timestamp to it; that would blur two
			// different source observations.
			invalid++
		}
		for _, node := range record.Nodes {
			if strings.TrimSpace(node.Node) == "" || node.ObservedAt.IsZero() || !finiteObservationNumber(node.PredictedGrowthBytes) {
				invalid++
				continue
			}
			nodeDimensions := slurmJobObservationDimensions(record, node.Node)
			nodeDimensions["instance"] = node.Instance
			nodeDimensions["internal_job_id"] = node.InternalJobID
			if err := appendObservation(&result, slurmJobObject, identity, "oom_node_forecast_exceeds_available", true, nodeDimensions, node.ObservedAt, request.Now); err != nil {
				invalid++
			}
			appendObservationValue(&result, identity, nodeDimensions, "memory_predicted_growth_bytes", node.PredictedGrowthBytes, node.ObservedAt, request.Now, &invalid)
			if node.CurrentMemoryBytes != nil && finiteObservationNumber(*node.CurrentMemoryBytes) {
				appendObservationValue(&result, identity, nodeDimensions, "memory_current_bytes", *node.CurrentMemoryBytes, node.ObservedAt, request.Now, &invalid)
				predicted := *node.CurrentMemoryBytes + node.PredictedGrowthBytes
				if finiteObservationNumber(predicted) {
					appendObservationValue(&result, identity, nodeDimensions, "memory_predicted_bytes", predicted, node.ObservedAt, request.Now, &invalid)
				} else {
					invalid++
				}
			}
			if node.NodeMemoryUsageRatio != nil && finiteObservationNumber(*node.NodeMemoryUsageRatio) {
				appendObservationValue(&result, identity, nodeDimensions, "node_memory_usage_percent", *node.NodeMemoryUsageRatio*100, node.ObservedAt, request.Now, &invalid)
			}
			if node.NodeMemoryAvailableBytes != nil && finiteObservationNumber(*node.NodeMemoryAvailableBytes) {
				appendObservationValue(&result, identity, nodeDimensions, "node_memory_available_bytes", *node.NodeMemoryAvailableBytes, node.ObservedAt, request.Now, &invalid)
			}
		}
	}
	result.Stats["observations"] = len(result.Observations)
	if invalid > 0 {
		result.Stats["invalid"] = invalid
		result.Quality = append(result.Quality, extensions.DataQuality{
			Status:  extensions.DataQualityPartial,
			Code:    "slurm_oom_observation_invalid",
			Message: fmt.Sprintf("%d Slurm OOM risk record/node value(s) could not become observations", invalid),
		})
	}
	return result, nil
}

func slurmJobObservationIdentity(record extensions.SlurmOOMRiskRecord) (extensions.ObjectIdentity, error) {
	return extensions.NewObjectIdentity(slurmJobObjectDescriptor(), models.JSONB{
		"cluster_id": record.ClusterID, "cluster_code": record.ClusterCode,
		"job_id": record.JobID, "user": record.User,
		"job_name": record.JobName, "partition": record.Partition,
	})
}

func slurmJobObservationDimensions(record extensions.SlurmOOMRiskRecord, node string) models.JSONB {
	return models.JSONB{
		"cluster_id": record.ClusterID, "cluster_code": record.ClusterCode,
		"job_id": record.JobID, "user": record.User,
		"job_name": record.JobName, "partition": record.Partition,
		"node": node,
	}
}

func appendObservation(result *extensions.ObservationResult, objectType string, identity extensions.ObjectIdentity, metricKey string, value any, dimensions models.JSONB, sourceTimestamp, observedAt time.Time) error {
	observation, err := extensions.NewObservation(objectType, identity, metricKey, value, dimensions, sourceTimestamp, observedAt, extensions.DataQuality{Status: extensions.DataQualityOK})
	if err != nil {
		return err
	}
	result.Observations = append(result.Observations, observation)
	return nil
}

func appendObservationValue(result *extensions.ObservationResult, identity extensions.ObjectIdentity, dimensions models.JSONB, metricKey string, value float64, sourceTimestamp, observedAt time.Time, invalid *int) {
	if err := appendObservation(result, slurmJobObject, identity, metricKey, value, dimensions, sourceTimestamp, observedAt); err != nil {
		(*invalid)++
	}
}

func finiteObservationNumber(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}
