package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"ops-platform/backend/internal/config"
)

type monitoringDescriptionRule struct {
	Old string
	New string
}

type metricTemplateDescriptionTarget struct {
	Type        string
	Description string
	Nested      []string
}

var monitoringDescriptionRules = map[string]monitoringDescriptionRule{
	"cluster_performance": {
		Old: "基于 node_ext 指标展示集群整体平均 CPU、内存、负载和网络传输趋势",
		New: "展示集群整体平均 CPU、内存、负载和网络传输趋势",
	},
	"gpu": {
		Old: "基于 node_ext GPU 指标展示利用率、显存、温度和功率趋势",
		New: "展示 GPU 利用率、显存、温度和功率趋势",
	},
	"hardware": {
		Old: "基于 node_ext IPMI 指标展示风扇、整机功耗和温度趋势",
		New: "展示风扇、整机功耗和温度趋势",
	},
	"gpfs": {
		Old: "基于 cluster_ext_gpfs_api 指标展示 GPFS 集群吞吐、IOPS 和容量",
		New: "展示 GPFS 集群吞吐、IOPS 和容量",
	},
	"gpfs_storage_pool": {
		Old: "来自 cluster_ext_gpfs_api_storage_pool_*，按文件系统和 Pool 展示 Data/Meta 容量",
		New: "按文件系统和存储池展示数据及元数据容量",
	},
	"gpfs_pdisk": {
		Old: "来自 cluster_ext_gpfs_api_pdisk_*，按 Recovery Group 和 Pdisk 展示磁盘状态",
		New: "按 Recovery Group 和物理盘展示磁盘状态",
	},
	"job": {
		Old: "基于 cluster_ext_slurm 和 node_ext_slurm 指标展示作业状态、申请量和实际资源消耗",
		New: "展示作业状态、资源申请量和实际资源消耗",
	},
	"node_list": {
		Old: "基于 node_ext 指标展示节点级 CPU、内存、网络、GPU、IPMI 和本地 IO 列表",
		New: "展示节点级 CPU、内存、网络、GPU、IPMI 和本地 IO 列表",
	},
	"node_detail": {
		Old: "基于 node_ext 指标展示单节点系统、网络、磁盘、IB、GPU、IPMI 和硬件错误细节",
		New: "展示单节点系统、网络、磁盘、IB、GPU、IPMI 和硬件错误细节",
	},
}

var unifiedExporterDescriptionTargets = map[string]metricTemplateDescriptionTarget{
	"{{prefix}} 新 Exporter 性能监控":    {Type: "cluster_panel", Description: "cluster_performance"},
	"{{prefix}} 新 Exporter 加速卡监控":   {Type: "gpu_panel", Description: "gpu"},
	"{{prefix}} 新 Exporter 硬件监控":    {Type: "hardware_panel", Description: "hardware"},
	"{{prefix}} 新 Exporter GPFS 监控": {Type: "storage_panel", Description: "gpfs", Nested: []string{"gpfs_storage_pool", "gpfs_pdisk"}},
	"{{prefix}} 新 Exporter 作业调度监控":  {Type: "job_panel", Description: "job"},
	"{{prefix}} 新 Exporter 节点监控列表":  {Type: "node_health_table", Description: "node_list"},
	"{{prefix}} 新 Exporter 节点详情监控":  {Type: "node_panel", Description: "node_detail"},
}

func metricTemplateDescriptionTargets() map[string]metricTemplateDescriptionTarget {
	targets := make(map[string]metricTemplateDescriptionTarget, 12)
	for _, prefix := range []string{"hanhai22-新-exporter-", "hanhai25-新-exporter-"} {
		for suffix, target := range map[string]metricTemplateDescriptionTarget{
			"性能监控":    {Type: "cluster_panel", Description: "cluster_performance"},
			"加速卡监控":   {Type: "gpu_panel", Description: "gpu"},
			"硬件监控":    {Type: "hardware_panel", Description: "hardware"},
			"gpfs-监控": {Type: "storage_panel", Description: "gpfs", Nested: []string{"gpfs_storage_pool", "gpfs_pdisk"}},
			"节点监控列表":  {Type: "node_health_table", Description: "node_list"},
			"节点详情监控":  {Type: "node_panel", Description: "node_detail"},
		} {
			targets[prefix+suffix] = target
		}
	}
	return targets
}

// reconcileDefaultMonitoringDescriptions upgrades only known, exact legacy
// platform descriptions in preserved runtime files. It runs under the existing
// metric-template projection lock and before those files are read for projection.
func reconcileDefaultMonitoringDescriptions() (int, error) {
	changed := 0
	metricDir, err := config.ResolveConfigDir("metric-templates")
	if err != nil {
		return 0, fmt.Errorf("resolve metric template config dir for description reconciliation: %w", err)
	}
	for key := range metricTemplateDescriptionTargets() {
		path := filepath.Join(metricDir, key+".json")
		count, err := reconcileExistingJSONFile(path, func(data []byte) ([]byte, int, error) {
			return reconcileMetricTemplateDescriptions(data, key)
		})
		if err != nil {
			return changed, err
		}
		changed += count
	}

	monitoringDir, err := config.ResolveConfigDir("monitoring-templates")
	if err != nil {
		return changed, fmt.Errorf("resolve monitoring template config dir for description reconciliation: %w", err)
	}
	path := filepath.Join(monitoringDir, "unified_exporter.json")
	count, err := reconcileExistingJSONFile(path, reconcileUnifiedExporterDescriptions)
	if err != nil {
		return changed, err
	}
	changed += count
	if changed > 0 {
		log.Printf("reconciled %d legacy platform monitoring descriptions before metric-template projection", changed)
	}
	return changed, nil
}

func reconcileExistingJSONFile(path string, transform func([]byte) ([]byte, int, error)) (int, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	updated, count, err := transform(content)
	if err != nil {
		return 0, fmt.Errorf("reconcile %s: %w", path, err)
	}
	if count == 0 {
		return 0, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	if err := os.WriteFile(path, updated, info.Mode().Perm()); err != nil {
		return 0, fmt.Errorf("write reconciled config %s: %w", path, err)
	}
	return count, nil
}

func reconcileMetricTemplateDescriptions(data []byte, expectedKey string) ([]byte, int, error) {
	target, ok := metricTemplateDescriptionTargets()[expectedKey]
	if !ok {
		return data, 0, nil
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil {
		return nil, 0, err
	}
	if key := rawJSONString(object["key"]); key != "" && key != expectedKey {
		return data, 0, nil
	}
	if templateType := rawJSONString(object["type"]); templateType != target.Type {
		return data, 0, nil
	}

	changed := reconcileDescriptionField(object, target.Description)
	if len(target.Nested) > 0 {
		configRaw, nestedChanged, err := reconcileNestedDescriptionFields(object["config"], target.Nested)
		if err != nil {
			return nil, 0, err
		}
		if nestedChanged > 0 {
			object["config"] = configRaw
			changed += nestedChanged
		}
	}
	return marshalReconciledJSON(data, object, changed)
}

func reconcileUnifiedExporterDescriptions(data []byte) ([]byte, int, error) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, 0, err
	}
	var templates []json.RawMessage
	if err := json.Unmarshal(root["templates"], &templates); err != nil {
		return nil, 0, fmt.Errorf("templates must be an array: %w", err)
	}
	changed := 0
	for index, rawTemplate := range templates {
		var item map[string]json.RawMessage
		if err := json.Unmarshal(rawTemplate, &item); err != nil {
			return nil, 0, fmt.Errorf("template %d: %w", index, err)
		}
		name := rawJSONString(item["name"])
		target, ok := unifiedExporterDescriptionTargets[name]
		if !ok || rawJSONString(item["type"]) != target.Type {
			continue
		}
		itemChanged := reconcileDescriptionField(item, target.Description)
		if len(target.Nested) > 0 {
			configRaw, nestedChanged, err := reconcileNestedDescriptionFields(item["config"], target.Nested)
			if err != nil {
				return nil, 0, fmt.Errorf("template %q config: %w", name, err)
			}
			if nestedChanged > 0 {
				item["config"] = configRaw
				itemChanged += nestedChanged
			}
		}
		if itemChanged > 0 {
			encoded, err := marshalJSONMap(item)
			if err != nil {
				return nil, 0, err
			}
			templates[index] = encoded
			changed += itemChanged
		}
	}
	if changed == 0 {
		return data, 0, nil
	}
	encodedTemplates, err := json.Marshal(templates)
	if err != nil {
		return nil, 0, err
	}
	root["templates"] = encodedTemplates
	return marshalReconciledJSON(data, root, changed)
}

func reconcileDescriptionField(object map[string]json.RawMessage, ruleID string) int {
	rule, ok := monitoringDescriptionRules[ruleID]
	if !ok || rawJSONString(object["description"]) != rule.Old {
		return 0
	}
	encoded, err := json.Marshal(rule.New)
	if err != nil {
		return 0
	}
	object["description"] = encoded
	return 1
}

func reconcileNestedDescriptionFields(raw json.RawMessage, ruleIDs []string) (json.RawMessage, int, error) {
	if len(raw) == 0 || len(ruleIDs) == 0 {
		return raw, 0, nil
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err == nil && object != nil {
		changed := 0
		for key, value := range object {
			if key == "description" {
				for _, ruleID := range ruleIDs {
					if rawJSONString(value) == monitoringDescriptionRules[ruleID].Old {
						encoded, _ := json.Marshal(monitoringDescriptionRules[ruleID].New)
						object[key] = encoded
						changed++
						break
					}
				}
				continue
			}
			updated, count, err := reconcileNestedDescriptionFields(value, ruleIDs)
			if err != nil {
				return nil, 0, err
			}
			if count > 0 {
				object[key] = updated
				changed += count
			}
		}
		if changed == 0 {
			return raw, 0, nil
		}
		encoded, err := marshalJSONMap(object)
		return encoded, changed, err
	}

	var array []json.RawMessage
	if err := json.Unmarshal(raw, &array); err == nil {
		changed := 0
		for index, value := range array {
			updated, count, err := reconcileNestedDescriptionFields(value, ruleIDs)
			if err != nil {
				return nil, 0, err
			}
			if count > 0 {
				array[index] = updated
				changed += count
			}
		}
		if changed == 0 {
			return raw, 0, nil
		}
		encoded, err := json.Marshal(array)
		return encoded, changed, err
	}
	return raw, 0, nil
}

func rawJSONString(raw json.RawMessage) string {
	var value string
	if len(raw) == 0 || json.Unmarshal(raw, &value) != nil {
		return ""
	}
	return value
}

func marshalReconciledJSON(original []byte, object map[string]json.RawMessage, changed int) ([]byte, int, error) {
	if changed == 0 {
		return original, 0, nil
	}
	encoded, err := marshalJSONMap(object)
	if err != nil {
		return nil, 0, err
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, encoded, "", "  "); err != nil {
		return nil, 0, err
	}
	pretty.WriteByte('\n')
	return pretty.Bytes(), changed, nil
}

func marshalJSONMap(object map[string]json.RawMessage) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(object); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(buffer.Bytes()), nil
}
