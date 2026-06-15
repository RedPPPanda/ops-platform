package api

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

var (
	jobArrayTaskIDPattern  = regexp.MustCompile(`^\d+_\d+$`)
	jobArrayRangeIDPattern = regexp.MustCompile(`^\d+_\[[^\]]+\]$`)
	numericJobIDPattern    = regexp.MustCompile(`^\d+$`)
)

type jobArchiveRecordContext struct {
	JobID          string
	State          string
	SubmitTime     *time.Time
	StartTime      *time.Time
	ElapsedSeconds *float64
	Values         models.JSONB
}

type jobArchiveRecordType struct {
	Type  string
	Label string
	Note  string
}

func enrichJobArchiveCurrentRecordTypes(items []models.JobCurrent) {
	for i := range items {
		recordType := classifyJobArchiveRecord(jobArchiveRecordContext{
			JobID:          items[i].JobID,
			State:          items[i].State,
			SubmitTime:     items[i].SubmitTime,
			StartTime:      items[i].StartTime,
			ElapsedSeconds: items[i].ElapsedSeconds,
			Values:         items[i].Values,
		})
		items[i].RecordType = recordType.Type
		items[i].RecordTypeLabel = recordType.Label
		items[i].RecordNote = recordType.Note
	}
}

func enrichJobArchiveHistoryRecordTypes(items []models.JobHistory) {
	for i := range items {
		recordType := classifyJobArchiveRecord(jobArchiveRecordContext{
			JobID:      items[i].JobID,
			State:      items[i].FinalState,
			SubmitTime: items[i].SubmitTime,
			StartTime:  items[i].StartTime,
			Values:     items[i].Values,
		})
		items[i].RecordType = recordType.Type
		items[i].RecordTypeLabel = recordType.Label
		items[i].RecordNote = recordType.Note
	}
}

func classifyJobArchiveRecord(ctx jobArchiveRecordContext) jobArchiveRecordType {
	jobID := strings.TrimSpace(ctx.JobID)
	if jobID == "" {
		return jobArchiveRecordType{Type: "unknown", Label: "未知记录", Note: "缺少作业 ID，无法判断记录类型"}
	}
	if jobArrayRangeIDPattern.MatchString(jobID) {
		return jobArchiveRecordType{Type: "array_range", Label: "数组范围占位", Note: "这是 Slurm 数组作业的范围/限制占位记录，不代表单个实际执行任务"}
	}
	if jobArrayTaskIDPattern.MatchString(jobID) {
		return jobArchiveRecordType{Type: "array_task", Label: "数组子任务", Note: "这是 Slurm 数组作业中的实际子任务"}
	}

	if arrayID, ok := jobArrayDisplayIDFromValues(ctx.Values); ok {
		if arrayID == jobID || jobArrayTaskIDPattern.MatchString(jobID) {
			return jobArchiveRecordType{Type: "array_task", Label: "数组子任务", Note: "这是 Slurm 数组作业中的实际子任务"}
		}
		return jobArchiveRecordType{
			Type:  "array_task_alias",
			Label: "数组子任务",
			Note:  fmt.Sprintf("Slurm 内部 JobId 为 %s，数组显示 ID 为 %s；这是数组任务的正常表现", jobID, arrayID),
		}
	}

	if jobArchiveRuntimeTimeMissing(ctx) && jobArchiveHasJobDetailSource(ctx.Values) {
		return jobArchiveRecordType{Type: "runtime_summary", Label: "运行汇总记录", Note: "当前记录来自运行态详情，但缺少提交/开始/运行时长，可能是调度系统汇总行或采集侧未暴露时间字段"}
	}
	return jobArchiveRecordType{Type: "normal", Label: "普通作业", Note: ""}
}

func jobArrayDisplayIDFromValues(values models.JSONB) (string, bool) {
	if len(values) == 0 {
		return "", false
	}
	if displayID := firstArchiveValueString(values, "job.array_display_id", "array_display_id", "job.array_task_job_id", "array_task_job_id"); displayID != "" {
		return displayID, true
	}
	arrayJobID := firstArchiveValueString(values, "job.array_job_id", "array_job_id", "ArrayJobId")
	arrayTaskID := firstArchiveValueString(values, "job.array_task_id", "array_task_id", "ArrayTaskId")
	if arrayJobID == "" || arrayTaskID == "" {
		return "", false
	}
	return arrayJobID + "_" + arrayTaskID, true
}

func firstArchiveValueString(values models.JSONB, keys ...string) string {
	for _, key := range keys {
		value := strings.TrimSpace(fmt.Sprint(values[key]))
		if value != "" && value != "<nil>" {
			return value
		}
	}
	return ""
}

func jobArchiveRuntimeTimeMissing(ctx jobArchiveRecordContext) bool {
	state := strings.ToUpper(strings.TrimSpace(ctx.State))
	if state != "RUNNING" && state != "COMPLETING" && state != "PENDING" {
		return false
	}
	return ctx.SubmitTime == nil && ctx.StartTime == nil && ctx.ElapsedSeconds == nil
}

func jobArchiveHasJobDetailSource(values models.JSONB) bool {
	for _, source := range jobArchiveSourceStrings(values) {
		if source == "cluster_ext_slurm_job_detail" || source == "cluster_ext_slurm_job_detail_info" {
			return true
		}
	}
	return false
}

func jobArchiveSourceStrings(values models.JSONB) []string {
	raw, ok := values["job.sources"]
	if !ok {
		raw = values["sources"]
	}
	switch value := raw.(type) {
	case []any:
		sources := make([]string, 0, len(value))
		for _, item := range value {
			if text := strings.TrimSpace(fmt.Sprint(item)); text != "" {
				sources = append(sources, text)
			}
		}
		return sources
	case []string:
		return value
	case string:
		parts := strings.Split(value, ",")
		sources := make([]string, 0, len(parts))
		for _, part := range parts {
			if text := strings.TrimSpace(part); text != "" {
				sources = append(sources, text)
			}
		}
		return sources
	default:
		return nil
	}
}
