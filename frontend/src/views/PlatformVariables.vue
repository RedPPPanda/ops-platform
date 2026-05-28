<template>
  <section class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">平台参数</h1>
        <p class="page-subtitle">统一管理可调用的数据参数、来源链路、对象域和使用范围</p>
      </div>
      <el-button type="primary" @click="openCreate">新增参数</el-button>
    </div>

    <el-card shadow="never">
      <div class="table-toolbar variable-toolbar">
        <el-input v-model="keyword" placeholder="搜索参数" clearable class="keyword-input" @keyup.enter="loadItems" />
        <el-select v-model="variableKind" placeholder="参数来源" clearable class="filter-select">
          <el-option label="Prometheus 查询" value="prometheus" />
          <el-option label="基于参数生成" value="derived" />
        </el-select>
        <el-select v-model="valueType" placeholder="值类型" clearable class="filter-select">
          <el-option label="数值" value="number" />
          <el-option label="文本" value="string" />
          <el-option label="布尔" value="bool" />
          <el-option label="枚举" value="enum" />
          <el-option label="表格" value="table" />
          <el-option label="查询" value="query" />
        </el-select>
        <el-select v-model="category" placeholder="分类" clearable class="filter-select">
          <el-option v-for="item in categoryOptions" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
        <el-select v-model="managedBy" placeholder="维护方式" clearable class="filter-select">
          <el-option label="配置提供" value="config" />
          <el-option label="用户自定义" value="user" />
          <el-option label="系统保留" value="system" />
        </el-select>
        <el-select v-model="editableFilter" placeholder="编辑性" clearable class="filter-select">
          <el-option label="可编辑" value="true" />
          <el-option label="只读" value="false" />
        </el-select>
        <el-button @click="loadItems">刷新</el-button>
      </div>

      <div class="parameter-overview">
        <button
          v-for="item in parameterViewOptions"
          :key="item.value"
          class="parameter-view"
          :class="{ active: parameterView === item.value }"
          type="button"
          @click="parameterView = item.value"
        >
          <span>{{ item.label }}</span>
          <strong>{{ parameterViewCount(item.value) }}</strong>
        </button>
      </div>

      <el-table :data="filteredItems" v-loading="loading" border>
        <el-table-column prop="key" label="Key" min-width="190" sortable />
        <el-table-column prop="name" label="名称" min-width="150" sortable />
        <el-table-column prop="category" label="分类" width="100" sortable>
          <template #default="{ row }">{{ categoryText(row.category) }}</template>
        </el-table-column>
        <el-table-column prop="managed_by" label="维护" width="105" sortable>
          <template #default="{ row }">
            <el-tag :type="row.managed_by === 'config' ? 'info' : 'success'" size="small">
              {{ managedByText(row.managed_by) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="来源" width="140" sortable :sort-method="variableKindSortMethod">
          <template #default="{ row }">{{ variableKindText(row) }}</template>
        </el-table-column>
        <el-table-column label="参数类型" width="130" sortable :sort-method="parameterKindSortMethod">
          <template #default="{ row }">{{ parameterKindText(row) }}</template>
        </el-table-column>
        <el-table-column label="对象域" width="100" sortable :sort-method="subjectSortMethod">
          <template #default="{ row }">{{ row.scope_type || '-' }}</template>
        </el-table-column>
        <el-table-column label="参数角色" min-width="140" show-overflow-tooltip>
          <template #default="{ row }">{{ parameterRoleSummary(row) }}</template>
        </el-table-column>
        <el-table-column label="可调用范围" min-width="180" show-overflow-tooltip>
          <template #default="{ row }">{{ parameterAvailabilitySummary(row) }}</template>
        </el-table-column>
        <el-table-column prop="value_type" label="类型" width="100" sortable>
          <template #default="{ row }">{{ valueTypeText(row.value_type) }}</template>
        </el-table-column>
        <el-table-column prop="scope_type" label="范围" width="100" sortable />
        <el-table-column prop="refresh_seconds" label="刷新" width="100" sortable>
          <template #default="{ row }">{{ row.refresh_seconds }}s</template>
        </el-table-column>
        <el-table-column prop="retention_seconds" label="保留" width="110" sortable>
          <template #default="{ row }">{{ formatRetention(row.retention_seconds) }}</template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag :type="row.enabled ? 'success' : 'info'" size="small">{{ row.enabled ? '启用' : '停用' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="编辑性" width="90">
          <template #default="{ row }">
            <el-tag :type="row.editable ? 'success' : 'warning'" size="small">{{ row.editable ? '可编辑' : '只读' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="description" label="说明" min-width="220" show-overflow-tooltip />
        <el-table-column label="操作" width="220" fixed="right">
          <template #default="{ row }">
            <el-button size="small" @click="openPreview(row)">预览</el-button>
            <el-button size="small" :disabled="!row.editable" @click="openEdit(row)">编辑</el-button>
            <el-button size="small" type="danger" :disabled="!row.editable" @click="remove(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog v-model="dialogVisible" :title="editing ? '编辑参数' : '新增参数'" width="min(980px, 96vw)">
      <el-form label-width="112px">
        <div class="form-grid">
          <el-form-item label="Key">
            <el-input v-model="form.key" placeholder="job.health" />
          </el-form-item>
          <el-form-item label="名称">
            <el-input v-model="form.name" />
          </el-form-item>
          <el-form-item label="参数来源">
            <el-select v-model="lifecycle.sourceType" @change="applySourceDefaults">
              <el-option label="Prometheus 查询" value="promql" />
              <el-option label="基于参数生成" value="transform" />
            </el-select>
          </el-form-item>
          <el-form-item label="参数类型">
            <el-select v-model="lifecycle.parameterKind" filterable @change="syncLifecycleToForm">
              <el-option v-for="item in parameterKindOptions" :key="item.value" :label="item.label" :value="item.value" />
            </el-select>
          </el-form-item>
          <el-form-item label="运行类型">
            <el-select v-model="lifecycle.runtimeType" filterable @change="syncLifecycleToForm">
              <el-option v-for="item in runtimeTypeOptions" :key="item.value" :label="item.label" :value="item.value" />
            </el-select>
          </el-form-item>
          <el-form-item label="参数角色">
            <el-select v-model="lifecycle.parameterRole" filterable @change="syncLifecycleToForm">
              <el-option v-for="item in parameterRoleOptions" :key="item.value" :label="item.label" :value="item.value" />
            </el-select>
          </el-form-item>
          <el-form-item label="值类型">
            <el-select v-model="form.value_type">
              <el-option label="数值" value="number" />
              <el-option label="文本" value="string" />
              <el-option label="布尔" value="bool" />
              <el-option label="枚举" value="enum" />
              <el-option label="表格" value="table" />
              <el-option label="查询" value="query" />
            </el-select>
          </el-form-item>
          <el-form-item label="范围">
            <el-input v-model="form.scope_type" placeholder="job/node/cluster/global" />
          </el-form-item>
          <el-form-item label="单位">
            <el-input v-model="form.unit" />
          </el-form-item>
          <el-form-item label="分类">
            <el-select v-model="form.category" filterable allow-create>
              <el-option v-for="item in categoryOptions" :key="item.value" :label="item.label" :value="item.value" />
            </el-select>
          </el-form-item>
          <el-form-item label="启用">
            <el-switch v-model="form.enabled" />
          </el-form-item>
        </div>
        <el-tabs v-model="activeLifecycleTab" class="lifecycle-editor">
          <el-tab-pane label="来源" name="source">
            <div class="form-grid">
              <el-form-item label="参数来源">
                <el-select v-model="lifecycle.sourceType" @change="syncLifecycleToForm">
                  <el-option label="Prometheus 查询" value="promql" />
                  <el-option label="基于参数生成" value="transform" />
                </el-select>
              </el-form-item>
              <el-form-item label="运行类型">
                <el-select v-model="lifecycle.runtimeType" filterable @change="syncLifecycleToForm">
                  <el-option v-for="item in runtimeTypeOptions" :key="item.value" :label="item.label" :value="item.value" />
                </el-select>
              </el-form-item>
              <el-form-item label="对象类型">
                <el-input v-model="lifecycle.subjectType" placeholder="job/node/cluster" @input="syncLifecycleToForm" />
              </el-form-item>
            </div>
            <el-form-item v-if="lifecycle.sourceType === 'promql'" label="PromQL">
              <el-input v-model="lifecycle.query" type="textarea" :rows="3" placeholder="输入 PromQL 后点击预览，用样本标签配置提取规则" @input="syncLifecycleToForm" />
            </el-form-item>
            <div v-if="lifecycle.sourceType === 'promql'" class="sample-mapper">
              <div class="sample-mapper-header">
                <div>
                  <strong>样本映射</strong>
                  <p>先预览 Prometheus 样本，再从 labels/value/timestamp 中选择对象主键、变量值和维度。</p>
                </div>
                <el-button size="small" :loading="mappingPreviewing" @click="runMappingPreview">预览样本</el-button>
              </div>
              <el-alert
                v-if="mappingMessage"
                class="mapping-message"
                :title="mappingMessage"
                :type="mappingError ? 'warning' : 'info'"
                show-icon
                :closable="false"
              />
              <div v-if="mappingSamples.length" class="mapping-content">
                <div class="mapping-actions">
                  <el-button size="small" @click="setLifecycleValuePath('value')">值使用 sample value</el-button>
                  <el-button size="small" @click="setLifecycleValuePath('timestamp')">值使用 timestamp</el-button>
                </div>
                <el-table :data="mappingLabelRows" border size="small" max-height="280">
                  <el-table-column prop="label" label="Label" min-width="150" />
                  <el-table-column prop="value" label="示例值" min-width="180" show-overflow-tooltip />
                  <el-table-column label="映射为" min-width="360">
                    <template #default="{ row }">
                      <el-button size="small" @click="setLifecycleSubjectKey(row.label)">对象主键</el-button>
                      <el-button size="small" @click="setLifecycleValuePath(`labels.${row.label}`)">变量值</el-button>
                      <el-button size="small" @click="setLifecycleNodeKey(row.label)">节点主键</el-button>
                      <el-button size="small" @click="addLifecycleDimension(row.label)">维度</el-button>
                    </template>
                  </el-table-column>
                </el-table>
              </div>
            </div>
            <div v-if="lifecycle.sourceType === 'transform'" class="form-grid">
              <el-form-item label="输入参数">
                <el-input v-model="lifecycle.inputsText" type="textarea" :rows="4" placeholder='[{"key":"job.cpu","alias":"cpu","required":true}]' @input="syncLifecycleToForm" />
              </el-form-item>
              <el-form-item label="转换规则">
                <el-input v-model="lifecycle.transformRuleText" type="textarea" :rows="4" placeholder='{"value":"cpu / allocated_cpu * 100"}' @input="syncLifecycleToForm" />
              </el-form-item>
            </div>
            <div v-if="lifecycle.parameterKind === 'aggregation_rule'" class="form-grid">
              <el-form-item label="Kind">
                <el-input v-model="lifecycle.kind" placeholder="cpu/info/gpu" @input="syncLifecycleToForm" />
              </el-form-item>
              <el-form-item label="聚合动作">
                <el-input v-model="lifecycle.actionsText" type="textarea" :rows="4" placeholder='[{"op":"set_field","target":"cpu"}]' @input="syncLifecycleToForm" />
              </el-form-item>
            </div>
          </el-tab-pane>
          <el-tab-pane label="提取" name="extract">
            <div class="form-grid">
              <el-form-item label="对象主键">
                <el-input v-model="lifecycle.subjectKey" placeholder="labels.job_id / {{labels.job_id}}" @input="syncLifecycleToForm" />
              </el-form-item>
              <el-form-item label="取值">
                <el-input v-model="lifecycle.valuePath" placeholder="value / labels.job_id / field name" @input="syncLifecycleToForm" />
              </el-form-item>
              <el-form-item label="字段">
                <el-input v-model="lifecycle.field" placeholder="job_id / cpu_usage" @input="syncLifecycleToForm" />
              </el-form-item>
              <el-form-item label="节点主键">
                <el-input v-model="lifecycle.nodeKey" placeholder="labels.instance|hostname" @input="syncLifecycleToForm" />
              </el-form-item>
            </div>
            <el-form-item label="维度映射">
              <el-input v-model="lifecycle.labelsText" type="textarea" :rows="4" placeholder='{"cluster":"labels.site","user":"labels.user"}' @input="syncLifecycleToForm" />
            </el-form-item>
            <el-form-item label="过滤规则">
              <el-input v-model="lifecycle.filtersText" type="textarea" :rows="3" placeholder='[{"label":"state","operator":"=","value":"RUNNING"}]' @input="syncLifecycleToForm" />
            </el-form-item>
          </el-tab-pane>
        </el-tabs>
        <el-collapse v-model="advancedPanels" class="advanced-collapse">
          <el-collapse-item title="高级配置" name="advanced">
            <el-tabs v-model="activeLifecycleTab" class="lifecycle-editor advanced-tabs">
          <el-tab-pane label="调用" name="call">
            <div class="form-grid">
              <el-form-item label="默认展示">
                <el-switch v-model="lifecycle.displayEnabled" @change="syncLifecycleToForm" />
              </el-form-item>
              <el-form-item label="展示顺序">
                <el-input-number v-model="lifecycle.displayOrder" :min="0" controls-position="right" @change="syncLifecycleToForm" />
              </el-form-item>
              <el-form-item label="格式化">
                <el-select v-model="lifecycle.formatter" clearable filterable allow-create @change="syncLifecycleToForm">
                  <el-option label="文本" value="" />
                  <el-option label="字节" value="bytes" />
                  <el-option label="百分比" value="percent" />
                  <el-option label="整数" value="integer" />
                  <el-option label="速率" value="rate" />
                  <el-option label="列表" value="list" />
                  <el-option label="时间" value="time" />
                  <el-option label="时长" value="duration" />
                </el-select>
              </el-form-item>
              <el-form-item label="可调用">
                <el-switch v-model="lifecycle.availabilityCallable" @change="syncLifecycleToForm" />
              </el-form-item>
              <el-form-item label="调用范围">
                <el-select v-model="lifecycle.availabilityScope" @change="syncLifecycleToForm">
                  <el-option label="全局" value="global" />
                  <el-option label="对象域" value="subject" />
                  <el-option label="集群内" value="cluster" />
                  <el-option label="系统内部" value="internal" />
                </el-select>
              </el-form-item>
              <el-form-item label="可用上下文">
                <el-select v-model="lifecycle.availabilityContexts" multiple filterable allow-create @change="syncLifecycleToForm">
                  <el-option v-for="item in availabilityContextOptions" :key="item.value" :label="item.label" :value="item.value" />
                </el-select>
              </el-form-item>
              <el-form-item label="可见性">
                <el-select v-model="lifecycle.availabilityVisibility" @change="syncLifecycleToForm">
                  <el-option label="普通" value="normal" />
                  <el-option label="高级" value="advanced" />
                  <el-option label="内部" value="internal" />
                </el-select>
              </el-form-item>
            </div>
            <el-form-item label="悬浮提示">
              <el-input v-model="lifecycle.tooltipTemplate" placeholder="{{value}}" @input="syncLifecycleToForm" />
            </el-form-item>
          </el-tab-pane>
          <el-tab-pane label="策略" name="policy">
            <div class="policy-panel">
              <div class="policy-title">采样与缓存策略</div>
              <div class="policy-text">
                后台采样任务按刷新间隔生成变量样本，查询页面优先读取已缓存样本；缓存策略只描述变量数据如何保鲜和保留，不改变变量的业务语义。
              </div>
            </div>
            <div class="form-grid">
              <el-form-item label="后台采样">
                <el-switch v-model="lifecycle.samplingEnabled" @change="syncLifecycleToForm" />
              </el-form-item>
              <el-form-item label="刷新间隔">
                <el-input-number v-model="form.refresh_seconds" :min="10" :max="86400" controls-position="right" @change="syncLifecycleToForm" />
              </el-form-item>
              <el-form-item label="样本保留">
                <el-input-number v-model="form.retention_seconds" :min="60" :max="2592000" controls-position="right" @change="syncLifecycleToForm" />
              </el-form-item>
              <el-form-item label="查询缓存">
                <el-switch v-model="lifecycle.cacheEnabled" @change="syncLifecycleToForm" />
              </el-form-item>
              <el-form-item label="缓存 TTL">
                <el-input-number v-model="lifecycle.cacheTTLSeconds" :min="0" :max="86400" controls-position="right" @change="syncLifecycleToForm" />
              </el-form-item>
              <el-form-item label="过期宽限">
                <el-input-number v-model="lifecycle.staleSeconds" :min="0" :max="86400" controls-position="right" @change="syncLifecycleToForm" />
              </el-form-item>
              <el-form-item label="预览上限">
                <el-input-number v-model="lifecycle.previewLimit" :min="1" :max="1000" controls-position="right" @change="syncLifecycleToForm" />
              </el-form-item>
              <el-form-item label="失败策略">
                <el-select v-model="lifecycle.onError" @change="syncLifecycleToForm">
                  <el-option label="保留旧值" value="keep_last" />
                  <el-option label="标记异常" value="mark_error" />
                  <el-option label="丢弃样本" value="drop_sample" />
                </el-select>
              </el-form-item>
            </div>
          </el-tab-pane>
          <el-tab-pane label="高级" name="advanced">
            <div class="form-grid">
              <el-form-item label="维护方式">
                <el-select v-model="form.managed_by">
                  <el-option label="配置提供" value="config" />
                  <el-option label="用户自定义" value="user" />
                  <el-option label="系统保留" value="system" />
                </el-select>
              </el-form-item>
              <el-form-item label="可见性">
                <el-select v-model="form.visibility">
                  <el-option label="普通" value="normal" />
                  <el-option label="高级" value="advanced" />
                  <el-option label="隐藏" value="hidden" />
                </el-select>
              </el-form-item>
              <el-form-item label="可编辑">
                <el-switch v-model="form.editable" />
              </el-form-item>
              <el-form-item label="优先级">
                <el-input-number v-model="form.priority" :min="1" controls-position="right" />
              </el-form-item>
              <el-form-item label="数据源">
                <el-select v-model="form.data_source_key" clearable filterable>
                  <el-option v-for="item in dataSources" :key="item.id" :label="item.name" :value="item.definition_key" />
                </el-select>
              </el-form-item>
              <el-form-item label="模板">
                <el-select v-model="form.metric_template_key" clearable filterable>
                  <el-option v-for="item in templates" :key="item.id" :label="item.name" :value="item.definition_key || item.name" />
                </el-select>
              </el-form-item>
            </div>
            <el-form-item label="高级配置">
              <div class="advanced-config-note">
                JSON 是生命周期配置的高级落盘形式，用于导入、导出、调试和迁移；普通创建和修改流程应优先通过生命周期表单生成它。
              </div>
              <el-input v-model="configText" type="textarea" :rows="8" spellcheck="false" @blur="syncLifecycleFromAdvanced" />
            </el-form-item>
            <el-form-item label="维度 JSON">
              <el-input v-model="dimensionsText" type="textarea" :rows="4" spellcheck="false" />
            </el-form-item>
            <el-form-item label="锁定字段">
              <el-input v-model="lockFieldsText" type="textarea" :rows="3" spellcheck="false" />
            </el-form-item>
          </el-tab-pane>
            </el-tabs>
          </el-collapse-item>
        </el-collapse>
        <el-form-item v-if="lifecycle.sourceType === 'promql'" label="提取辅助">
          <div class="rule-helper">
            <div class="rule-helper-text">
              原始 PromQL 返回 metric labels、value、timestamp。extract_rule 用模板把这些样本转换成平台变量样本，例如 <code v-pre>{{ labels.instance|hostname }}</code>、<code v-pre>{{ value }}</code>。
            </div>
            <div class="rule-helper-actions">
              <el-button size="small" @click="applyClusterExtractRule">集群变量规则</el-button>
              <el-button size="small" @click="applyNodeExtractRule">节点变量规则</el-button>
              <el-button size="small" @click="applyJobExtractRule">作业变量规则</el-button>
            </div>
          </div>
        </el-form-item>
        <el-form-item label="说明">
          <el-input v-model="form.description" type="textarea" :rows="2" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button :loading="previewing" @click="previewDraft">预览</el-button>
        <el-button type="primary" :loading="saving" :disabled="editing ? !editing.editable : false" @click="save">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="previewVisible" title="变量预览" width="min(980px, 96vw)">
      <div v-if="previewTarget" class="variable-explain">
        <div class="explain-title">{{ previewTarget.key }} 生命周期</div>
        <div class="explain-text">{{ variableSourceDescription(previewTarget) }}</div>
        <div class="lifecycle-summary">
          <div v-for="item in variableLifecycleItems(previewTarget)" :key="item.label" class="lifecycle-summary-item">
            <span>{{ item.label }}</span>
            <strong>{{ item.value }}</strong>
          </div>
        </div>
        <div class="config-list">
          <div v-for="item in configExplainItems(previewTarget)" :key="item.key" class="config-item">
            <span class="config-key">{{ item.key }}</span>
            <span class="config-value">{{ item.value }}</span>
            <span class="config-help">{{ item.help }}</span>
          </div>
        </div>
      </div>
      <el-alert
        v-if="previewMessage"
        class="preview-message"
        :title="previewMessage"
        :type="previewError ? 'warning' : 'info'"
        show-icon
        :closable="false"
      />
      <div v-if="previewLineage.length" class="lineage-panel">
        <div class="explain-title">数据来源链路</div>
        <el-table :data="previewLineage" border size="small" max-height="260">
          <el-table-column prop="stage" label="阶段" width="130" />
          <el-table-column prop="title" label="名称" min-width="150" show-overflow-tooltip />
          <el-table-column prop="variable_key" label="变量" min-width="190" show-overflow-tooltip />
          <el-table-column prop="kind" label="Kind" width="130" show-overflow-tooltip />
          <el-table-column prop="field" label="字段" width="130" show-overflow-tooltip />
          <el-table-column prop="query" label="查询/规则" min-width="320" show-overflow-tooltip />
          <el-table-column prop="description" label="说明" min-width="260" show-overflow-tooltip />
        </el-table>
      </div>
      <div class="lineage-panel">
        <div class="explain-title">引用与影响</div>
        <el-table :data="previewReferences" v-loading="referencesLoading" border size="small" max-height="220">
          <el-table-column prop="source_type" label="来源" width="125">
            <template #default="{ row }">{{ referenceSourceText(row.source_type) }}</template>
          </el-table-column>
          <el-table-column prop="source_name" label="配置项" min-width="170" show-overflow-tooltip />
          <el-table-column prop="relation_type" label="关系" width="135">
            <template #default="{ row }">{{ referenceRelationText(row.relation_type) }}</template>
          </el-table-column>
          <el-table-column prop="path" label="配置路径" min-width="220" show-overflow-tooltip />
          <el-table-column prop="description" label="说明" min-width="240" show-overflow-tooltip />
        </el-table>
      </div>
      <div class="preview-toolbar">
        <el-select v-model="previewClusterID" placeholder="选择集群" clearable filterable>
          <el-option v-for="item in clusters" :key="item.id" :label="item.name" :value="item.id" />
        </el-select>
        <el-input-number v-model="previewLimit" :min="1" :max="200" controls-position="right" />
        <el-button :loading="previewing" @click="runPreview">刷新预览</el-button>
      </div>
      <el-table :data="previewSamples" v-loading="previewing" border>
        <el-table-column prop="subject_type" label="对象类型" width="110" />
        <el-table-column prop="subject_key" label="对象" min-width="180" show-overflow-tooltip />
        <el-table-column label="值" min-width="140">
          <template #default="{ row }">{{ previewValue(row) }}</template>
        </el-table-column>
        <el-table-column label="标签" min-width="260" show-overflow-tooltip>
          <template #default="{ row }">{{ JSON.stringify(row.labels || {}) }}</template>
        </el-table-column>
        <el-table-column label="观测时间" min-width="170">
          <template #default="{ row }">{{ formatTime(row.observed_at) }}</template>
        </el-table-column>
      </el-table>
    </el-dialog>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { getClusters, type ClusterItem } from '../api/assets'
import { getDataSources, type DataSourceItem } from '../api/datasources'
import { getMetricTemplates, type MetricTemplateItem } from '../api/metricTemplates'
import {
  createPlatformVariable,
  deletePlatformVariable,
  getPlatformVariableReferences,
  getPlatformVariables,
  previewPlatformVariable,
  previewPlatformVariableDraft,
  updatePlatformVariable,
  type PlatformVariableItem,
  type PlatformVariableLineageItem,
  type PlatformVariablePayload,
  type PlatformVariablePreviewSample,
  type PlatformVariableReferenceItem,
} from '../api/platformVariables'

const loading = ref(false)
const saving = ref(false)
const previewing = ref(false)
const dialogVisible = ref(false)
const previewVisible = ref(false)
const keyword = ref('')
const variableKind = ref('')
const valueType = ref('')
const category = ref('')
const managedBy = ref('')
const editableFilter = ref('')
const parameterView = ref('all')
const items = ref<PlatformVariableItem[]>([])
const dataSources = ref<DataSourceItem[]>([])
const templates = ref<MetricTemplateItem[]>([])
const clusters = ref<ClusterItem[]>([])
const editing = ref<PlatformVariableItem | null>(null)
const previewTarget = ref<PlatformVariableItem | null>(null)
const previewClusterID = ref<number>()
const previewLimit = ref(20)
const previewSamples = ref<PlatformVariablePreviewSample[]>([])
const previewLineage = ref<PlatformVariableLineageItem[]>([])
const previewReferences = ref<PlatformVariableReferenceItem[]>([])
const previewMessage = ref('')
const previewError = ref(false)
const referencesLoading = ref(false)
const configText = ref('{}')
const dimensionsText = ref('{}')
const lockFieldsText = ref('{}')
const activeLifecycleTab = ref<'source' | 'extract' | 'call' | 'policy' | 'advanced'>('source')
const advancedPanels = ref<string[]>([])
const mappingPreviewing = ref(false)
const mappingSamples = ref<PlatformVariablePreviewSample[]>([])
const mappingMessage = ref('')
const mappingError = ref(false)

interface VariableLifecycleForm {
  sourceType: string
  parameterKind: string
  runtimeType: string
  parameterRole: string
  subjectType: string
  subjectKey: string
  valuePath: string
  nodeKey: string
  field: string
  query: string
  kind: string
  labelsText: string
  filtersText: string
  inputsText: string
  transformRuleText: string
  actionsText: string
  availabilityScope: string
  availabilityCallable: boolean
  availabilityContexts: string[]
  availabilityVisibility: string
  displayEnabled: boolean
  displayOrder: number
  formatter: string
  tooltipTemplate: string
  samplingEnabled: boolean
  cacheEnabled: boolean
  cacheTTLSeconds: number
  staleSeconds: number
  previewLimit: number
  onError: string
}

const lifecycle = reactive<VariableLifecycleForm>(defaultLifecycle())

const mappingLabelRows = computed(() => {
  const sample = mappingSamples.value[0]
  const labels = sample?.labels && typeof sample.labels === 'object' ? sample.labels : {}
  return Object.entries(labels)
    .sort(([left], [right]) => left.localeCompare(right))
    .map(([label, value]) => ({ label, value: stringifyConfigValue(value) }))
})

const categoryOptions = [
  { label: '作业', value: 'job' },
  { label: '节点', value: 'node' },
  { label: '集群', value: 'cluster' },
  { label: '存储', value: 'storage' },
  { label: 'GPU', value: 'gpu' },
  { label: '硬件', value: 'hardware' },
  { label: '用户', value: 'user' },
  { label: '监控', value: 'monitoring' },
  { label: '数据源', value: 'datasource' },
  { label: '调度器', value: 'scheduler' },
  { label: '派生', value: 'derived' },
  { label: '自定义', value: 'custom' },
]

const parameterKindOptions = [
  { label: 'Prometheus 查询', value: 'metric_query' },
  { label: '对象身份', value: 'object_identity' },
  { label: '对象字段', value: 'object_field' },
  { label: '派生参数', value: 'derived' },
  { label: '聚合规则', value: 'aggregation_rule' },
  { label: '展示参数', value: 'display' },
  { label: 'Top 配置', value: 'top' },
  { label: '汇总配置', value: 'summary' },
  { label: '调度规则', value: 'scheduler_rule' },
  { label: '发现规则', value: 'discovery_rule' },
  { label: '常量', value: 'constant' },
]

const runtimeTypeOptions = [
  { label: 'PromQL', value: 'promql' },
  { label: '转换参数', value: 'transform' },
  { label: '作业监控', value: 'job_monitoring' },
  { label: '节点健康', value: 'node_health' },
  { label: '数据源规则', value: 'datasource' },
  { label: '调度规则', value: 'scheduler' },
]

const parameterRoleOptions = [
  { label: '身份', value: 'identity' },
  { label: '来源', value: 'source' },
  { label: '字段', value: 'field' },
  { label: '规则', value: 'rule' },
  { label: '汇总', value: 'summary' },
  { label: 'Top', value: 'top' },
  { label: '辅助', value: 'support' },
  { label: '配置', value: 'config' },
]

const availabilityContextOptions = [
  { label: '作业监控', value: 'job_monitoring' },
  { label: '节点健康', value: 'node_health' },
  { label: '监控看板', value: 'dashboard' },
  { label: '告警', value: 'alert' },
  { label: '报表', value: 'report' },
  { label: '调度', value: 'scheduler' },
]

const form = reactive<PlatformVariablePayload>(defaultForm())

const parameterViewOptions = [
  { label: '全部参数', value: 'all' },
  { label: '对象身份', value: 'identity' },
  { label: 'Prometheus 查询', value: 'metric_query' },
  { label: '对象字段', value: 'object_field' },
  { label: '派生参数', value: 'derived' },
  { label: '规则参数', value: 'rule' },
  { label: '可调用', value: 'callable' },
]

const filteredItems = computed(() => {
  return items.value.filter((item) => {
    if (variableKind.value && variableKindValue(item) !== variableKind.value) return false
    return parameterViewMatches(item, parameterView.value)
  })
})

onMounted(() => {
  loadOptions()
  loadItems()
})

function defaultForm(): PlatformVariablePayload {
  return {
    key: '',
    name: '',
    source_type: '',
    value_type: 'string',
    scope_type: '',
    data_source_key: undefined,
    metric_template_key: undefined,
    unit: '',
    managed_by: 'user',
    category: '',
    visibility: 'normal',
    editable: true,
    lock_fields: {},
    dimensions: {},
    config: {},
    refresh_seconds: 60,
    retention_seconds: 604800,
    priority: 100,
    enabled: true,
    description: '',
  }
}

function defaultLifecycle(): VariableLifecycleForm {
  return {
    sourceType: '',
    parameterKind: '',
    runtimeType: '',
    parameterRole: '',
    subjectType: '',
    subjectKey: '',
    valuePath: '',
    nodeKey: '',
    field: '',
    query: '',
    kind: '',
    labelsText: '{}',
    filtersText: '[]',
    inputsText: '[]',
    transformRuleText: '{}',
    actionsText: '[]',
    availabilityScope: '',
    availabilityCallable: true,
    availabilityContexts: [],
    availabilityVisibility: 'normal',
    displayEnabled: true,
    displayOrder: 100,
    formatter: '',
    tooltipTemplate: '',
    samplingEnabled: true,
    cacheEnabled: true,
    cacheTTLSeconds: 60,
    staleSeconds: 0,
    previewLimit: 20,
    onError: 'keep_last',
  }
}

async function loadOptions() {
  const [clusterRes, sourceRes, templateRes] = await Promise.all([
    getClusters({ page: 1, page_size: 200 }),
    getDataSources({ page: 1, page_size: 200 }),
    getMetricTemplates({ page: 1, page_size: 500 }),
  ])
  clusters.value = clusterRes.items
  if (!previewClusterID.value && clusters.value.length > 0) {
    previewClusterID.value = clusters.value[0].id
  }
  dataSources.value = sourceRes.items
  templates.value = templateRes.items
}

async function loadItems() {
  loading.value = true
  try {
    const result = await getPlatformVariables({
      page: 1,
      page_size: 200,
      keyword: keyword.value,
      source_kind: variableKind.value === 'derived' ? 'variable' : variableKind.value || undefined,
      value_type: valueType.value,
      category: category.value,
      managed_by: managedBy.value,
      editable: editableFilter.value ? editableFilter.value === 'true' : undefined,
    })
    items.value = result.items
  } catch {
    ElMessage.error('加载平台变量失败')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editing.value = null
  resetMappingPreview()
  Object.assign(form, defaultForm())
  Object.assign(lifecycle, lifecycleFromVariable(form))
  syncLifecycleToForm()
  syncTextFromForm()
  activeLifecycleTab.value = 'source'
  advancedPanels.value = []
  dialogVisible.value = true
}

function openEdit(item: PlatformVariableItem) {
  if (!item.editable) {
    openPreview(item)
    return
  }
  editing.value = item
  resetMappingPreview()
  Object.assign(form, {
    ...item,
    data_source_key: item.data_source?.definition_key || item.data_source_key || undefined,
    metric_template_key: item.metric_template?.definition_key || item.metric_template_key || undefined,
  })
  Object.assign(lifecycle, lifecycleFromVariable(form))
  syncLifecycleToForm()
  syncTextFromForm()
  activeLifecycleTab.value = 'source'
  advancedPanels.value = []
  dialogVisible.value = true
}

function resetMappingPreview() {
  mappingSamples.value = []
  mappingMessage.value = ''
  mappingError.value = false
}

function lifecycleFromVariable(item: PlatformVariablePayload | PlatformVariableItem): VariableLifecycleForm {
  const config = item.config || {}
  const extractRule = objectValue(config.extract_rule)
  const labels = objectValue(extractRule.labels || config.labels)
  const sourceKind = lifecycleSourceType(item.source_type, config)
  const availability = objectValue(config.availability)
  return {
    sourceType: sourceKind,
    parameterKind: stringValue(config.parameter_kind),
    runtimeType: stringValue(config.runtime_type),
    parameterRole: stringValue(config.parameter_role),
    subjectType: stringValue(extractRule.subject_type) || item.scope_type || '',
    subjectKey: normalizeTemplatePath(stringValue(extractRule.subject_key)),
    valuePath: normalizeTemplatePath(stringValue(extractRule.value)) || stringValue(config.value) || stringValue(config.field),
    nodeKey: normalizeTemplatePath(stringValue(extractRule.node_key)),
    field: stringValue(config.field),
    query: stringValue(config.query),
    kind: stringValue(config.kind),
    labelsText: JSON.stringify(unTemplateObject(labels), null, 2),
    filtersText: JSON.stringify(arrayValue(extractRule.filters || config.filters), null, 2),
    inputsText: JSON.stringify(arrayValue(config.inputs), null, 2),
    transformRuleText: JSON.stringify(objectValue(config.transform_rule), null, 2),
    actionsText: JSON.stringify(arrayValue(config.actions), null, 2),
    availabilityScope: stringValue(availability.scope),
    availabilityCallable: availability.callable === true,
    availabilityContexts: stringArrayValue(availability.contexts),
    availabilityVisibility: stringValue(availability.visibility) || 'normal',
    displayEnabled: config.display_enabled !== false,
    displayOrder: numberValue(config.display_order, item.priority || 100),
    formatter: stringValue(config.formatter),
    tooltipTemplate: stringValue(config.tooltip_template),
    samplingEnabled: config.sampling_enabled !== false,
    cacheEnabled: config.cache_enabled !== false,
    cacheTTLSeconds: numberValue(config.cache_ttl_seconds ?? config.ttl_seconds, item.refresh_seconds || 60),
    staleSeconds: numberValue(config.stale_seconds, 0),
    previewLimit: numberValue(config.limit, 20),
    onError: stringValue(config.on_error) || 'keep_last',
  }
}

function lifecycleSourceType(sourceType: string, config: Record<string, unknown>) {
  const sourceKind = stringValue(config.source_kind)
  if (sourceKind === 'prometheus') return 'promql'
  if (sourceKind === 'variable') return 'transform'
  if (sourceType === 'prometheus') return 'promql'
  if (sourceType === 'variable') return 'transform'
  return 'transform'
}

function syncLifecycleToForm() {
  const source = lifecycle.sourceType
  const config = currentConfigObject()
  const nextConfig: Record<string, unknown> = {}

  form.source_type = formSourceType(source)
  form.scope_type = lifecycle.subjectType || form.scope_type || ''
  form.category = form.scope_type ? defaultString(form.category, defaultCategory(form.scope_type)) : form.category

  if (source) nextConfig.source_kind = source === 'promql' ? 'prometheus' : 'variable'
  if (lifecycle.subjectType || form.scope_type) nextConfig.subject_type = lifecycle.subjectType || form.scope_type
  if (lifecycle.parameterKind) nextConfig.parameter_kind = lifecycle.parameterKind
  if (lifecycle.runtimeType) nextConfig.runtime_type = lifecycle.runtimeType
  if (lifecycle.parameterRole) nextConfig.parameter_role = lifecycle.parameterRole
  if (lifecycle.availabilityScope || lifecycle.availabilityContexts.length || lifecycle.availabilityVisibility) {
    nextConfig.availability = {
      scope: lifecycle.availabilityScope,
      callable: lifecycle.availabilityCallable,
      contexts: [...lifecycle.availabilityContexts],
      visibility: lifecycle.availabilityVisibility,
    }
  }

  if (source === 'promql') {
    nextConfig.query = lifecycle.query
  }
  if (source === 'promql') {
    nextConfig.extract_rule = extractRuleFromLifecycle()
  }
  if (source === 'transform') {
    nextConfig.inputs = parseJSONValue(lifecycle.inputsText, [])
    nextConfig.transform_rule = parseJSONValue(lifecycle.transformRuleText, {})
  }
  if (lifecycle.kind) {
    nextConfig.kind = lifecycle.kind || config.kind || lifecycle.field || form.key
  }
  if (lifecycle.parameterKind === 'aggregation_rule') {
    nextConfig.kind = lifecycle.kind || config.kind || form.key
    nextConfig.actions = parseJSONValue(lifecycle.actionsText, [])
  }
  if (lifecycle.field || lifecycle.valuePath) nextConfig.field = lifecycle.field || lifecycle.valuePath
  if (lifecycle.runtimeType === 'scheduler') {
    nextConfig.values = config.values || []
  }

  nextConfig.display_enabled = lifecycle.displayEnabled
  nextConfig.display_order = lifecycle.displayOrder
  if (lifecycle.formatter) nextConfig.formatter = lifecycle.formatter
  if (lifecycle.tooltipTemplate) nextConfig.tooltip_template = lifecycle.tooltipTemplate
  nextConfig.sampling_enabled = lifecycle.samplingEnabled
  nextConfig.cache_enabled = lifecycle.cacheEnabled
  nextConfig.cache_ttl_seconds = lifecycle.cacheTTLSeconds
  if (lifecycle.staleSeconds > 0) nextConfig.stale_seconds = lifecycle.staleSeconds
  if (lifecycle.previewLimit > 0) nextConfig.limit = lifecycle.previewLimit
  if (lifecycle.onError) nextConfig.on_error = lifecycle.onError

  form.config = cleanConfig({ ...stripLifecycleConfig(config), ...nextConfig })
  configText.value = JSON.stringify(form.config || {}, null, 2)
}

function syncLifecycleFromAdvanced() {
  try {
    form.config = parseJSON(configText.value, '高级配置')
    Object.assign(lifecycle, lifecycleFromVariable(form))
    syncLifecycleToForm()
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '高级配置格式错误')
  }
}

function extractRuleFromLifecycle() {
  const labels = parseJSONValue(lifecycle.labelsText, {})
  const filters = parseJSONValue(lifecycle.filtersText, [])
  const rule: Record<string, unknown> = {
    subject_type: lifecycle.subjectType || form.scope_type,
    subject_key: templatePath(lifecycle.subjectKey || defaultSubjectKey(lifecycle.subjectType)),
    value: templatePath(lifecycle.valuePath || 'value'),
    include_raw_labels: true,
    labels: templateObject(labels),
  }
  if (lifecycle.nodeKey) rule.node_key = templatePath(lifecycle.nodeKey)
  if (Array.isArray(filters) && filters.length > 0) rule.filters = filters
  return rule
}

function formSourceType(source: string) {
  return source === 'promql' ? 'prometheus' : 'variable'
}

function defaultSubjectKey(subjectType: string) {
  if (subjectType === 'job') return 'labels.job_id'
  if (subjectType === 'node') return 'labels.instance|hostname'
  if (subjectType === 'cluster') return 'labels.site'
  return 'subject_key'
}

function defaultCategory(scopeType: string) {
  return ['job', 'node', 'cluster'].includes(scopeType) ? scopeType : 'custom'
}

function applySourceDefaults() {
  const source = lifecycle.sourceType
  Object.assign(lifecycle, defaultLifecycle(), {
    sourceType: source,
    parameterKind: source === 'promql' ? 'metric_query' : '',
    runtimeType: source === 'promql' ? 'promql' : '',
    parameterRole: source === 'promql' ? 'source' : '',
    subjectType: '',
    availabilityScope: '',
    availabilityContexts: [],
    field: '',
  })
  syncLifecycleToForm()
}

function applyClusterExtractRule() {
  const config = currentConfigObject()
  form.scope_type = 'cluster'
  form.config = {
    ...config,
    extract_rule: {
      subject_type: 'cluster',
      subject_key: '{{labels.site}}',
      value: '{{value}}',
      include_raw_labels: true,
      labels: { site: '{{labels.site}}' },
    },
  }
  Object.assign(lifecycle, lifecycleFromVariable(form))
  syncTextFromForm()
}

function applyNodeExtractRule() {
  const config = currentConfigObject()
  form.scope_type = 'node'
  form.config = {
    ...config,
    extract_rule: {
      subject_type: 'node',
      subject_key: '{{labels.instance|hostname}}',
      node_key: '{{labels.instance|hostname}}',
      value: '{{value}}',
      include_raw_labels: true,
      labels: {
        instance: '{{labels.instance}}',
        hostname: '{{labels.instance|hostname}}',
        site: '{{labels.site}}',
      },
    },
  }
  Object.assign(lifecycle, lifecycleFromVariable(form))
  syncTextFromForm()
}

function applyJobExtractRule() {
  const config = currentConfigObject()
  form.scope_type = 'job'
  form.config = {
    ...config,
    extract_rule: {
      subject_type: 'job',
      subject_key: '{{labels.job_id|or:jobid}}',
      value: '{{value}}',
      include_raw_labels: true,
      labels: {
        job_id: '{{labels.job_id|or:jobid}}',
        user: '{{labels.user}}',
        node: '{{labels.instance|hostname}}',
        state: '{{labels.state}}',
      },
    },
  }
  Object.assign(lifecycle, lifecycleFromVariable(form))
  syncTextFromForm()
}

function stringValue(value: unknown) {
  return typeof value === 'string' ? value : value === undefined || value === null ? '' : String(value)
}

function numberValue(value: unknown, fallback: number) {
  const next = Number(value)
  return Number.isFinite(next) ? next : fallback
}

function objectValue(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : {}
}

function arrayValue(value: unknown): unknown[] {
  return Array.isArray(value) ? value : []
}

function stringArrayValue(value: unknown): string[] {
  if (!Array.isArray(value)) return []
  return value.map((item) => stringValue(item).trim()).filter(Boolean)
}

function defaultString(value: string, fallback: string) {
  return value && value.trim() ? value : fallback
}

function parseJSONValue<T>(text: string, fallback: T): T {
  try {
    const parsed = JSON.parse(text || JSON.stringify(fallback))
    return parsed as T
  } catch {
    return fallback
  }
}

function cleanConfig(config: Record<string, unknown>) {
  const next: Record<string, unknown> = {}
  for (const [key, value] of Object.entries(config)) {
    if (value === undefined || value === null || value === '') continue
    if (Array.isArray(value) && value.length === 0) continue
    if (value && typeof value === 'object' && !Array.isArray(value) && Object.keys(value).length === 0) continue
    next[key] = value
  }
  return next
}

function stripLifecycleConfig(config: Record<string, unknown>) {
  const lifecycleKeys = new Set([
    'query',
    'node_query',
    'extract_rule',
    'inputs',
    'transform_rule',
    'source_kind',
    'subject_type',
    'usage',
    'display_section',
    'parameter_kind',
    'runtime_type',
    'parameter_role',
    'availability',
    'display_enabled',
    'display_order',
    'field',
    'formatter',
    'tooltip_template',
    'sampling_enabled',
    'cache_enabled',
    'cache_ttl_seconds',
    'stale_seconds',
    'limit',
    'on_error',
    'kind',
    'actions',
    'filters',
    'labels',
  ])
  const next: Record<string, unknown> = {}
  for (const [key, value] of Object.entries(config)) {
    if (!lifecycleKeys.has(key)) next[key] = value
  }
  return next
}

function templatePath(value: string) {
  const text = value.trim()
  if (!text) return ''
  if (text.startsWith('{{') && text.endsWith('}}')) return text
  if (text === 'value' || text === 'sample.value') return '{{value}}'
  if (text === 'timestamp' || text === 'sample.timestamp') return '{{timestamp}}'
  if (text.startsWith('labels.')) return `{{${text}}}`
  return text
}

function normalizeTemplatePath(value: string) {
  const text = value.trim()
  if (text.startsWith('{{') && text.endsWith('}}')) {
    return text.slice(2, -2).trim()
  }
  return text
}

function templateObject(value: Record<string, unknown>) {
  const result: Record<string, unknown> = {}
  for (const [key, item] of Object.entries(value)) {
    result[key] = typeof item === 'string' ? templatePath(item) : item
  }
  return result
}

function unTemplateObject(value: Record<string, unknown>) {
  const result: Record<string, unknown> = {}
  for (const [key, item] of Object.entries(value)) {
    result[key] = typeof item === 'string' ? normalizeTemplatePath(item) : item
  }
  return result
}

function currentConfigObject() {
  try {
    const parsed = JSON.parse(configText.value || '{}')
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? parsed : {}
  } catch {
    return form.config || {}
  }
}

function syncTextFromForm() {
  configText.value = JSON.stringify(form.config || {}, null, 2)
  dimensionsText.value = JSON.stringify(form.dimensions || {}, null, 2)
  lockFieldsText.value = JSON.stringify(form.lock_fields || {}, null, 2)
}

function syncFormFromText() {
  if (activeLifecycleTab.value !== 'advanced') {
    syncLifecycleToForm()
  }
  form.config = parseJSON(configText.value, '配置 JSON')
  form.dimensions = parseJSON(dimensionsText.value, '维度 JSON')
  form.lock_fields = parseJSON(lockFieldsText.value, '锁定字段')
}

function parseJSON(text: string, label: string) {
  try {
    return JSON.parse(text || '{}')
  } catch {
    throw new Error(`${label} 格式错误`)
  }
}

async function save() {
  saving.value = true
  try {
    syncFormFromText()
    if (!form.source_type.trim()) {
      throw new Error('请选择参数来源')
    }
    if (!form.scope_type.trim()) {
      throw new Error('请选择对象范围')
    }
    if (!lifecycle.parameterKind.trim()) {
      throw new Error('请选择参数类型')
    }
    if (!lifecycle.runtimeType.trim()) {
      throw new Error('请选择运行类型')
    }
    if (!lifecycle.parameterRole.trim()) {
      throw new Error('请选择参数角色')
    }
    if (!lifecycle.availabilityScope.trim()) {
      throw new Error('请选择调用范围')
    }
    if (lifecycle.availabilityCallable && lifecycle.availabilityContexts.length === 0) {
      throw new Error('请选择至少一个可用上下文')
    }
    if (!lifecycle.availabilityVisibility.trim()) {
      throw new Error('请选择可见性')
    }
    if (lifecycle.sourceType === 'promql' && !lifecycle.query.trim()) {
      throw new Error('请输入 PromQL')
    }
    if (lifecycle.sourceType === 'transform' && !lifecycle.inputsText.trim()) {
      throw new Error('请输入输入参数')
    }
    if (editing.value) {
      await updatePlatformVariable(editing.value.id, form)
    } else {
      await createPlatformVariable(form)
    }
    ElMessage.success('平台变量已保存')
    dialogVisible.value = false
    loadItems()
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : '保存平台变量失败')
  } finally {
    saving.value = false
  }
}

async function remove(item: PlatformVariableItem) {
  try {
    const references = await loadVariableReferences(item)
    const impactText = references.length
      ? `当前变量被 ${references.length} 处配置引用，删除后这些配置需要重新选择变量。确认删除 ${item.name}？`
      : `确认删除变量 ${item.name}？`
    await ElMessageBox.confirm(impactText, '删除平台变量', { type: 'warning' })
    await deletePlatformVariable(item.id)
    ElMessage.success('平台变量已删除')
    loadItems()
  } catch (error) {
    if (error !== 'cancel') ElMessage.error(apiErrorMessage(error, '删除平台变量失败'))
  }
}

function openPreview(item: PlatformVariableItem) {
  previewTarget.value = item
  previewVisible.value = true
  previewSamples.value = []
  previewLineage.value = []
  previewReferences.value = []
  previewMessage.value = ''
  previewError.value = false
  if (!previewClusterID.value && clusters.value.length > 0) {
    previewClusterID.value = clusters.value[0].id
  }
  loadPreviewReferences(item)
  runPreview()
}

async function previewDraft() {
  previewing.value = true
  try {
    syncFormFromText()
    const response = await previewPlatformVariableDraft({
      variable: form,
      cluster_id: previewClusterID.value,
      limit: previewLimit.value,
    })
    previewTarget.value = response.variable
    previewSamples.value = response.samples
    previewLineage.value = response.lineage || []
    previewReferences.value = []
    previewMessage.value = response.message || emptyPreviewMessage(response.samples.length)
    previewError.value = false
    previewVisible.value = true
  } catch (error) {
    previewMessage.value = apiErrorMessage(error, '预览变量失败')
    previewError.value = true
    previewVisible.value = true
    ElMessage.error(previewMessage.value)
  } finally {
    previewing.value = false
  }
}

async function runMappingPreview() {
  if (lifecycle.sourceType !== 'promql') return
  mappingPreviewing.value = true
  try {
    syncLifecycleToForm()
    const response = await previewPlatformVariableDraft({
      variable: form,
      cluster_id: previewClusterID.value,
      limit: Math.min(previewLimit.value || 20, 20),
    })
    mappingSamples.value = response.samples
    mappingMessage.value = response.message || emptyPreviewMessage(response.samples.length)
    mappingError.value = false
  } catch (error) {
    mappingSamples.value = []
    mappingMessage.value = apiErrorMessage(error, '预览样本失败')
    mappingError.value = true
  } finally {
    mappingPreviewing.value = false
  }
}

function setLifecycleSubjectKey(label: string) {
  lifecycle.subjectKey = `labels.${label}`
  if (!lifecycle.subjectType) lifecycle.subjectType = inferredSubjectType(label)
  syncLifecycleToForm()
}

function setLifecycleValuePath(path: string) {
  lifecycle.valuePath = path
  syncLifecycleToForm()
}

function setLifecycleNodeKey(label: string) {
  lifecycle.nodeKey = label === 'instance' ? 'labels.instance|hostname' : `labels.${label}`
  syncLifecycleToForm()
}

function addLifecycleDimension(label: string) {
  const labels = parseJSONValue<Record<string, unknown>>(lifecycle.labelsText, {})
  const key = dimensionKeyFromLabel(label)
  labels[key] = `labels.${label}`
  lifecycle.labelsText = JSON.stringify(labels, null, 2)
  syncLifecycleToForm()
}

function inferredSubjectType(label: string) {
  if (label.includes('job')) return 'job'
  if (label === 'instance' || label.includes('node') || label.includes('host')) return 'node'
  if (label === 'site' || label === 'cluster') return 'cluster'
  return lifecycle.subjectType || form.scope_type || 'global'
}

function dimensionKeyFromLabel(label: string) {
  if (label === 'site') return 'cluster'
  if (label === 'instance') return 'instance'
  if (label === 'jobid') return 'job_id'
  return label
}

async function runPreview() {
  if (!previewTarget.value) return
  previewing.value = true
  try {
    const response = await previewPlatformVariable(previewTarget.value.id, {
      cluster_id: previewClusterID.value,
      limit: previewLimit.value,
    })
    previewSamples.value = response.samples
    previewLineage.value = response.lineage || []
    previewMessage.value = response.message || emptyPreviewMessage(response.samples.length)
    previewError.value = false
  } catch (error) {
    previewSamples.value = []
    previewLineage.value = []
    previewMessage.value = apiErrorMessage(error, '预览变量失败')
    previewError.value = true
    ElMessage.error(previewMessage.value)
  } finally {
    previewing.value = false
  }
}

async function loadPreviewReferences(item: PlatformVariableItem) {
  referencesLoading.value = true
  try {
    previewReferences.value = await loadVariableReferences(item)
  } catch (error) {
    previewReferences.value = []
    if (!isHTTPStatus(error, 404)) {
      ElMessage.error(apiErrorMessage(error, '加载变量引用失败'))
    }
  } finally {
    referencesLoading.value = false
  }
}

async function loadVariableReferences(item: PlatformVariableItem) {
  const response = await getPlatformVariableReferences(item.id)
  return response.items || []
}

function emptyPreviewMessage(count: number) {
  return count === 0 ? '预览成功，但当前筛选条件下没有返回样本。可以换集群、放大限制数量，或检查变量的数据来源。' : ''
}

function apiErrorMessage(error: unknown, fallback: string) {
  const value = error as { response?: { data?: { error?: string } }; message?: string }
  return value?.response?.data?.error || value?.message || fallback
}

function isHTTPStatus(error: unknown, status: number) {
  const value = error as { response?: { status?: number } }
  return value?.response?.status === status
}

function variableSourceDescription(item: PlatformVariableItem) {
  const sourceKind = variableKindValue(item)
  const kind = parameterKindValue(item)
  if (sourceKind === 'prometheus') {
    return '执行 config.query 中的原始 PromQL，再按 extract_rule 把返回样本转换成平台变量样本；页面、告警和后台采样都复用同一套规则。'
  }
  if (kind === 'aggregation_rule') {
    return '该参数读取查询样本并执行聚合动作，生成对象字段；规则本身由配置声明，不再靠旧用途字段触发。'
  }
  if (kind === 'object_field' || kind === 'object_identity') {
    return '该参数表示对象身份或对象字段，值来自 Prometheus 查询参数、转换参数或 generated_by 声明的聚合动作。'
  }
  if (kind === 'top' || kind === 'summary') {
    return '该参数表示视图配置，控制相关模块如何组织 Top 或汇总结果，不直接生成业务数据。'
  }
  if (sourceKind === 'derived') {
    return '读取 config.inputs 指定的平台变量样本，再按 transform_rule 分组、过滤、计算，生成新的平台变量样本。'
  }
  return '按变量语义解析 config，并生成可缓存、可告警、可复用的样本。'
}

function variableLifecycleItems(item: PlatformVariableItem) {
  const config = item.config || {}
  const extractRule = config.extract_rule && typeof config.extract_rule === 'object' ? config.extract_rule as Record<string, unknown> : {}
  return [
    { label: '语义', value: `${item.name || item.key} / ${valueTypeText(item.value_type)} / ${item.scope_type || '-'}` },
    { label: '来源', value: variableSourceSummary(item) },
    { label: '对象', value: String(extractRule.subject_type || item.scope_type || '-') },
    { label: '主键', value: String(extractRule.subject_key || config.field || config.key || '-') },
    { label: '取值', value: String(extractRule.value || config.field || config.query || '-') },
    { label: '调用', value: parameterAvailabilitySummary(item) },
    { label: '策略', value: variablePolicySummary(item) },
  ]
}

function variableSourceSummary(item: PlatformVariableItem) {
  const config = item.config || {}
  if (variableKindValue(item) === 'prometheus') return config.query ? 'Prometheus 查询' : 'Prometheus 查询未配置'
  return '基于变量生成'
}

function parameterRoleSummary(item: PlatformVariableItem) {
  const kind = parameterKindText(item)
  const role = parameterRoleValue(item)
  return role ? `${kind} / ${role}` : kind
}

function variableKindValue(item: PlatformVariableItem) {
  const sourceKind = String(item.config?.source_kind || '')
  if (sourceKind === 'prometheus') return 'prometheus'
  if (sourceKind === 'variable') return 'derived'
  return item.source_type === 'prometheus' ? 'prometheus' : 'derived'
}

function variableKindText(item: PlatformVariableItem) {
  return variableKindValue(item) === 'prometheus' ? 'Prometheus 查询' : '基于参数生成'
}

function variableKindSortMethod(left: PlatformVariableItem, right: PlatformVariableItem) {
  return variableKindText(left).localeCompare(variableKindText(right))
}

function parameterKindSortMethod(left: PlatformVariableItem, right: PlatformVariableItem) {
  return parameterKindText(left).localeCompare(parameterKindText(right))
}

function parameterKindText(item: PlatformVariableItem) {
  const kind = String(item.config?.parameter_kind || '')
  const role = String(item.config?.parameter_role || '')
  if (kind === 'object_identity' || role === 'identity') return '对象身份'
  if (kind === 'metric_query') return '指标查询'
  if (kind === 'object_field') return '对象字段'
  if (kind === 'derived') return '派生参数'
  if (kind === 'aggregation_rule') return '聚合规则'
  if (kind === 'summary') return '汇总参数'
  if (kind === 'top') return 'Top 参数'
  if (kind === 'scheduler_rule') return '调度规则'
  if (kind === 'discovery_rule') return '发现规则'
  return role || kind || '-'
}

function parameterKindValue(item: PlatformVariableItem) {
  return String(item.config?.parameter_kind || '')
}

function parameterRoleValue(item: PlatformVariableItem) {
  return String(item.config?.parameter_role || '')
}

function parameterViewMatches(item: PlatformVariableItem, view: string) {
  const kind = parameterKindValue(item)
  const role = parameterRoleValue(item)
  if (view === 'all') return true
  if (view === 'identity') return kind === 'object_identity' || role === 'identity'
  if (view === 'metric_query') return kind === 'metric_query'
  if (view === 'object_field') return kind === 'object_field'
  if (view === 'derived') return kind === 'derived'
  if (view === 'rule') return ['aggregation_rule', 'scheduler_rule', 'discovery_rule'].includes(kind) || role === 'rule'
  if (view === 'callable') return parameterCallable(item)
  return true
}

function parameterViewCount(view: string) {
  return items.value.filter((item) => parameterViewMatches(item, view)).length
}

function parameterCallable(item: PlatformVariableItem) {
  const availability = (item.config?.availability || {}) as Record<string, unknown>
  return availability.callable === true
}

function parameterAvailabilitySummary(item: PlatformVariableItem) {
  const availability = (item.config?.availability || {}) as Record<string, unknown>
  if (Object.keys(availability).length === 0) return '-'
  const callable = parameterCallable(item) ? '可调用' : '不可调用'
  const scope = availability.scope === 'global' ? '全局' : availability.scope === 'internal' ? '内部' : '对象域'
  const contexts = Array.isArray(availability.contexts) ? availability.contexts.join(', ') : ''
  return contexts ? `${scope} / ${callable} / ${contexts}` : `${scope} / ${callable}`
}

function subjectSortMethod(left: PlatformVariableItem, right: PlatformVariableItem) {
  return String(left.scope_type || '').localeCompare(String(right.scope_type || ''))
}

function variablePolicySummary(item: PlatformVariableItem) {
  const config = item.config || {}
  const sampling = config.sampling_enabled === false ? '不采样' : `采样 ${item.refresh_seconds || 0}s`
  const cache = config.cache_enabled === false ? '不缓存' : `缓存 ${Number(config.cache_ttl_seconds || config.ttl_seconds || item.refresh_seconds || 0)}s`
  return `${sampling} / ${cache} / 保留 ${formatRetention(item.retention_seconds || 0)}`
}

function configExplainItems(item: PlatformVariableItem) {
  const config = item.config || {}
  const labels: Record<string, string> = {
    source_kind: '变量数据来源，只允许 prometheus 或 variable；页面名、作业名、节点名不再作为来源类型。',
    subject_type: '变量绑定的对象域，例如 job、node、cluster、global。',
    display_order: '默认展示排序，数字越小越靠前。',
    display_enabled: '是否默认在对应页面展示；关闭后变量仍可存在，但默认配置不会显示。',
    field: '从聚合后的对象里读取哪个字段，例如 job_id 表示读取作业明细的 job_id 字段。',
    preview_field: '变量预览时优先展示哪个聚合字段。作业查询变量和聚合规则变量通常用它说明预览值来自哪里。',
    formatter: '前端显示格式，例如 bytes、percent、duration、time、integer、list。',
    query: 'Prometheus 查询变量会直接执行该 PromQL。',
    extract_rule: 'Prometheus 样本提取规则，声明 subject_type、subject_key、node_key、labels、value 和 filters，把标准 Prometheus 样本转换成平台变量样本。',
    inputs: '转换变量的输入变量列表。每项包含 key、alias、required，规则表达式用 alias 引用输入值。',
    transform_rule: '平台变量转换规则，支持 group_by、filters、value、rules、status_rules、labels、lookup；输入支持 aggregate，表达式支持 sum/avg/min/max/count/fallback。',
    node_query: '节点详情场景使用的查询语句。',
    kind: '作业处理类型。查询参数和聚合规则使用同一个 kind 关联查询样本和聚合动作。',
    actions: '变量聚合动作列表，例如 set_field 写入字段，collect_from_label 收集标签，touch 标记对象被观测到。',
    block_key: '监控模板 block 的稳定 key，用于把旧模板或展示块匹配到该变量。',
    column_type: '节点健康列或监控块的展示类型，例如 stat、status、line_chart。',
    ttl_seconds: '该字段单独的缓存保鲜时间，适合 IPMI 这类低频采集指标。',
    sampling_enabled: '是否由后台采样任务定期生成变量样本。关闭后变量仍可被实时预览或被其他配置引用。',
    cache_enabled: '页面和后台查询是否优先复用缓存样本，适合查询慢或采集低频的指标。',
    cache_ttl_seconds: '变量样本作为缓存数据的保鲜时间；过期后后台采样会重新刷新。',
    stale_seconds: '缓存过期后的宽限时间，允许页面短时间继续展示旧值，减少低频指标空窗。',
    limit: '预览或采样时默认最多返回多少条样本。',
    on_error: '采样失败时的处理策略，例如 keep_last 保留旧值，mark_error 标记异常，drop_sample 丢弃本次样本。',
  }
  return Object.keys(config)
    .sort()
    .map((key) => ({
      key,
      value: stringifyConfigValue(config[key]),
      help: labels[key] || '自定义配置项，具体含义由变量来源类型和调用页面决定。',
    }))
}

function stringifyConfigValue(value: unknown) {
  if (typeof value === 'string') return value || '""'
  if (typeof value === 'number' || typeof value === 'boolean') return String(value)
  return JSON.stringify(value)
}

function previewValue(row: PlatformVariablePreviewSample) {
  if (typeof row.value_number === 'number') return row.value_number
  if (typeof row.value_bool === 'boolean') return row.value_bool ? 'true' : 'false'
  return row.value_string || '-'
}

function managedByText(value: string) {
  return value === 'config' ? '配置提供' : value === 'user' ? '用户自定义' : value === 'system' ? '系统保留' : value || '-'
}

function categoryText(value: string) {
  return categoryOptions.find((item) => item.value === value)?.label || value || '-'
}

function valueTypeText(value: string) {
  return ({ number: '数值', string: '文本', bool: '布尔', enum: '枚举', table: '表格', query: '查询' } as Record<string, string>)[value] || value
}

function referenceSourceText(value: string) {
  return (
    {
      metric_template: '监控模板',
      platform_variable: '平台变量',
      alert_rule: '告警规则',
      scheduled_task: '调度任务',
      data_source: '数据源',
    } as Record<string, string>
  )[value] || value
}

function referenceRelationText(value: string) {
  return (
    {
      template_config: '模板配置',
      variable_dependency: '参数依赖',
      variable_dimension: '参数维度',
      variable_input: '参数输入',
      variable_key: '参数引用',
      display_block: '展示块',
      tooltip_template: '悬浮提示',
      rule_variable: '告警变量',
      rule_selector: '告警选择器',
      rule_group_by: '告警分组',
      task_config: '任务配置',
      data_source_config: '数据源配置',
      template_reference: '模板引用',
    } as Record<string, string>
  )[value] || value
}

function formatRetention(seconds: number) {
  if (seconds >= 86400) return `${Math.round(seconds / 86400)}d`
  if (seconds >= 3600) return `${Math.round(seconds / 3600)}h`
  return `${seconds}s`
}

function formatTime(value?: string) {
  return value ? new Date(value).toLocaleString() : '-'
}
</script>

<style scoped>
.variable-toolbar,
.preview-toolbar {
  gap: 10px;
}

.keyword-input {
  width: 240px;
}

.filter-select,
.preview-toolbar .el-select {
  width: 160px;
}

.parameter-overview {
  display: grid;
  grid-template-columns: repeat(7, minmax(0, 1fr));
  gap: 8px;
  margin: 12px 0;
}

.parameter-view {
  min-width: 0;
  height: 58px;
  padding: 8px 10px;
  border: 1px solid #dcdfe6;
  border-radius: 6px;
  background: #fff;
  color: #303133;
  text-align: left;
  cursor: pointer;
}

.parameter-view span {
  display: block;
  overflow: hidden;
  color: #606266;
  font-size: 12px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.parameter-view strong {
  display: block;
  margin-top: 4px;
  font-size: 20px;
  line-height: 1;
}

.parameter-view.active {
  border-color: #409eff;
  background: #ecf5ff;
}

.parameter-view.active span,
.parameter-view.active strong {
  color: #1d4f91;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 16px;
}

.lifecycle-panel {
  margin-bottom: 16px;
  padding: 14px;
  border: 1px solid #e4e7ed;
  border-radius: 8px;
  background: #fafafa;
}

.lifecycle-title {
  margin-bottom: 10px;
  font-weight: 600;
  color: #303133;
}

.lifecycle-steps {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
}

.lifecycle-step {
  display: flex;
  gap: 8px;
  min-width: 0;
}

.lifecycle-step strong {
  display: block;
  margin-bottom: 2px;
  color: #303133;
  font-size: 13px;
}

.lifecycle-step p {
  margin: 0;
  color: #606266;
  font-size: 12px;
  line-height: 1.45;
}

.step-index {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex: 0 0 22px;
  width: 22px;
  height: 22px;
  border-radius: 50%;
  background: #409eff;
  color: #fff;
  font-size: 12px;
  font-weight: 600;
}

.advanced-config-note {
  width: 100%;
  margin-bottom: 8px;
  color: #606266;
  font-size: 13px;
  line-height: 1.6;
}

.sample-mapper {
  margin-bottom: 16px;
  padding: 12px;
  border: 1px solid #e4e7ed;
  border-radius: 8px;
  background: #fafafa;
}

.sample-mapper-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 10px;
}

.sample-mapper-header strong {
  display: block;
  margin-bottom: 3px;
  color: #303133;
}

.sample-mapper-header p {
  margin: 0;
  color: #606266;
  font-size: 13px;
  line-height: 1.5;
}

.mapping-message {
  margin-bottom: 10px;
}

.mapping-content {
  display: grid;
  gap: 10px;
}

.mapping-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.rule-helper {
  width: 100%;
  padding: 10px 12px;
  border: 1px solid #dcdfe6;
  border-radius: 6px;
  background: #fafafa;
}

.rule-helper-text {
  color: #606266;
  font-size: 13px;
  line-height: 1.6;
}

.rule-helper-text code {
  padding: 1px 5px;
  border-radius: 4px;
  background: #eef2f7;
  color: #303133;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", monospace;
}

.rule-helper-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 8px;
}

.policy-panel {
  margin-bottom: 12px;
  padding: 10px 12px;
  border: 1px solid #e4e7ed;
  border-radius: 6px;
  background: #fafafa;
}

.policy-title {
  font-weight: 600;
  color: #303133;
  margin-bottom: 4px;
}

.policy-text {
  color: #606266;
  font-size: 13px;
  line-height: 1.6;
}

.preview-toolbar {
  display: flex;
  align-items: center;
  margin-bottom: 12px;
}

.variable-explain {
  border: 1px solid #e4e7ed;
  border-radius: 8px;
  padding: 12px;
  margin-bottom: 12px;
  background: #fafafa;
}

.explain-title {
  font-weight: 600;
  margin-bottom: 6px;
}

.explain-text {
  color: #606266;
  line-height: 1.6;
  margin-bottom: 10px;
}

.lifecycle-summary {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  margin-bottom: 12px;
}

.lifecycle-summary-item {
  display: grid;
  grid-template-columns: 74px minmax(0, 1fr);
  gap: 8px;
  align-items: start;
  padding: 8px 10px;
  border: 1px solid #e4e7ed;
  border-radius: 6px;
  background: #fff;
  font-size: 13px;
}

.lifecycle-summary-item span {
  color: #909399;
}

.lifecycle-summary-item strong {
  color: #303133;
  font-weight: 500;
  overflow-wrap: anywhere;
}

.config-list {
  display: grid;
  gap: 6px;
}

.config-item {
  display: grid;
  grid-template-columns: 150px minmax(160px, 1fr) minmax(220px, 1.6fr);
  gap: 10px;
  align-items: start;
  font-size: 13px;
}

.config-key {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  color: #303133;
}

.config-value {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  color: #409eff;
  overflow-wrap: anywhere;
}

.config-help {
  color: #606266;
  line-height: 1.5;
}

.preview-message {
  margin-bottom: 12px;
}

.lineage-panel {
  margin-bottom: 12px;
}

@media (max-width: 760px) {
  .form-grid {
    grid-template-columns: 1fr;
  }

  .lifecycle-steps,
  .lifecycle-summary,
  .parameter-overview {
    grid-template-columns: 1fr;
  }

  .config-item {
    grid-template-columns: 1fr;
  }
}
</style>
