<template>
  <section class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">指标与字段</h1>
        <p class="page-subtitle">把 Prometheus 数据整理成名称明确、可验证、可发布的平台字段。</p>
      </div>
      <div class="header-actions">
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
        <el-dropdown @command="handlePageTool">
          <el-button>配置工具<el-icon class="el-icon--right"><ArrowDown /></el-icon></el-button>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item command="export">导出已发布配置</el-dropdown-item>
              <el-dropdown-item command="import">导入为草稿</el-dropdown-item>
              <el-dropdown-item command="compatibility" divided>兼容参数（高级）</el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
        <el-button type="primary" @click="openCreate">新增指标</el-button>
      </div>
    </div>

    <div class="concept-grid">
      <div class="concept-card primary"><strong>指标</strong><span>定义从哪里查询数据</span></div>
      <div class="concept-arrow">→</div>
      <div class="concept-card"><strong>字段</strong><span>将标签和值转换为稳定业务含义</span></div>
      <div class="concept-arrow">→</div>
      <div class="concept-card"><strong>使用位置</strong><span>供作业、节点、告警和页面读取</span></div>
    </div>

    <el-tabs v-model="activeSection" class="workspace-tabs" @tab-change="handleSectionChange">
      <el-tab-pane label="指标配置" name="definitions">
        <div class="panel">
          <div class="table-toolbar">
            <div><h2 class="section-title">指标配置</h2><p class="section-description">保存只修改草稿；校验并发布后才切换运行版本。</p></div>
            <el-input v-model="keyword" clearable placeholder="搜索名称、标识或来源" class="keyword" @keyup.enter="loadData" />
          </div>
          <el-table v-loading="loading" :data="items" border>
            <el-table-column label="指标" min-width="230"><template #default="{ row }"><div class="definition-name">{{ row.name }}</div><div class="definition-key">{{ row.key }}</div></template></el-table-column>
            <el-table-column label="数据来源" min-width="280" show-overflow-tooltip><template #default="{ row }"><el-tag size="small" type="info">{{ row.source_mode === 'promql' ? 'PromQL' : '指标名' }}</el-tag><span class="source-text">{{ row.source_mode === 'promql' ? row.query : row.metric_name }}</span></template></el-table-column>
            <el-table-column label="输出" min-width="170"><template #default="{ row }"><div>{{ row.field_mappings?.length || 0 }} 个字段</div><div class="definition-key">{{ enabledConsumerCount(row.consumer_bindings) }} 个使用位置</div></template></el-table-column>
            <el-table-column label="运行状态" width="120"><template #default="{ row }"><el-tag :type="row.status === 'published' ? 'success' : 'warning'">{{ definitionStatusText(row.status) }}</el-tag></template></el-table-column>
            <el-table-column label="操作" width="240" fixed="right"><template #default="{ row }"><el-button link @click="openEdit(row)">编辑草稿</el-button><el-button link type="primary" @click="publish(row)">发布</el-button><el-dropdown @command="handleRowAction($event, row)"><el-button link>更多<el-icon class="el-icon--right"><ArrowDown /></el-icon></el-button><template #dropdown><el-dropdown-menu><el-dropdown-item command="validate">校验</el-dropdown-item><el-dropdown-item v-if="canCompareCurrentJobs(row)" command="compare">作业字段比对</el-dropdown-item><el-dropdown-item command="preview" divided>运行预览</el-dropdown-item><el-dropdown-item command="materialize">立即采集</el-dropdown-item><el-dropdown-item command="data">查看当前数据</el-dropdown-item><el-dropdown-item command="dependencies" divided>关系与影响</el-dropdown-item><el-dropdown-item command="runs">版本与记录</el-dropdown-item></el-dropdown-menu></template></el-dropdown></template></el-table-column>
          </el-table>
          <div class="pagination"><el-pagination v-model:current-page="page" :page-size="pageSize" layout="prev, pager, next, total" :total="total" @current-change="loadData" /></div>
        </div>
      </el-tab-pane>

      <el-tab-pane label="字段目录" name="fields">
        <div class="panel section-panel"><h2 class="section-title">平台字段目录</h2><p class="section-description">字段是下游功能读取的稳定契约；原始标签可以变化，字段键保持稳定。</p>
          <el-table :data="fieldCatalog" border size="small"><el-table-column prop="display_name" label="字段名称" min-width="150" /><el-table-column prop="field_key" label="稳定字段键" min-width="210" /><el-table-column prop="value_type" label="类型" width="90" /><el-table-column prop="unit" label="单位" width="100" /><el-table-column prop="role" label="作用" width="90" /><el-table-column label="来源" min-width="180"><template #default="{ row }"><el-tag v-if="row.platform_variable_key" type="info" size="small">兼容字段</el-tag><el-tag v-if="row.mapping_count" size="small">指标输出</el-tag></template></el-table-column><el-table-column label="使用定义" min-width="250"><template #default="{ row }">{{ row.definition_keys.join('、') || '—' }}</template></el-table-column><el-table-column label="状态" width="100"><template #default="{ row }"><el-tag v-if="row.inconsistent" type="warning">需处理</el-tag><el-tag v-else type="success">正常</el-tag></template></el-table-column></el-table>
        </div>
      </el-tab-pane>

      <el-tab-pane label="采集来源" name="sources">
        <div class="panel section-panel"><h2 class="section-title">采集来源</h2><p class="section-description">只读核对实际查询、输出字段和重复来源，不会改变运行路径。</p>
          <el-descriptions :column="3" border size="small" class="catalog-summary"><el-descriptions-item label="指标配置">{{ sourceDefinitionCount }}</el-descriptions-item><el-descriptions-item label="兼容查询规则">{{ sourceExistingRuleCount }}</el-descriptions-item><el-descriptions-item label="相同查询组">{{ sourceDuplicateQueryGroups }}</el-descriptions-item></el-descriptions>
          <el-table v-loading="sourceCatalogLoading" :data="sourceCatalog" border size="small" class="source-table"><el-table-column label="来源" width="110"><template #default="{ row }"><el-tag v-if="row.origin === 'monitor_definition'">指标配置</el-tag><el-tag v-else type="info">兼容规则</el-tag></template></el-table-column><el-table-column prop="name" label="名称" min-width="160" /><el-table-column prop="key" label="稳定键" min-width="190" show-overflow-tooltip /><el-table-column prop="query" label="实际查询" min-width="320" show-overflow-tooltip><template #default="{ row }"><code>{{ row.query }}</code></template></el-table-column><el-table-column label="输出字段" min-width="230"><template #default="{ row }">{{ row.output_fields?.join('、') || '未找到显式输出字段' }}</template></el-table-column><el-table-column prop="refresh_seconds" label="周期" width="90"><template #default="{ row }">{{ row.refresh_seconds }} 秒</template></el-table-column><el-table-column label="状态" width="90"><template #default="{ row }"><el-tag v-if="row.published && row.enabled" type="success">运行中</el-tag><el-tag v-else type="info">未运行</el-tag></template></el-table-column></el-table>
        </div>
      </el-tab-pane>

      <el-tab-pane label="使用说明" name="guide">
        <div class="panel guide-panel"><h2 class="section-title">应该在哪里配置？</h2><div class="guide-grid"><div><strong>新增采集指标</strong><p>在“指标配置”中新建、预览标签、映射字段并发布。</p></div><div><strong>查找已有业务字段</strong><p>在“字段目录”中查看字段含义、类型及由哪些指标输出。</p></div><div><strong>排查旧模板和规则</strong><p>进入兼容参数高级页；这里不作为新指标的常规配置入口。</p><el-button @click="router.push('/platform-variables')">打开兼容参数</el-button></div></div></div>
      </el-tab-pane>
    </el-tabs>

    <el-dialog v-model="dialogVisible" :title="editingID ? '配置指标草稿' : '新增指标'" width="min(1080px, 96vw)" class="definition-editor">
      <el-form label-width="120px">
        <el-steps :active="editorStep" finish-status="success" align-center class="editor-steps">
          <el-step title="数据来源" description="查询并预览原始数据" />
          <el-step title="字段映射" description="形成稳定平台字段" />
          <el-step title="运行设置" description="配置采集和使用位置" />
          <el-step title="确认保存" description="检查后保存为草稿" />
        </el-steps>

        <div v-show="editorStep === 0" class="editor-step">
        <el-alert title="先完成数据来源并执行预览。确认返回的标签和值符合预期后，再进入字段映射。" type="info" :closable="false" show-icon />
        <el-divider content-position="left">指标与来源</el-divider>
        <div class="form-grid">
          <el-form-item label="名称" required><el-input v-model="form.name" placeholder="例如：登录节点用户违规" /></el-form-item>
          <el-form-item label="稳定标识" required><el-input v-model="form.key" placeholder="例如：login_node_user_violation" /></el-form-item>
          <el-form-item label="数据源" required><el-select v-model="form.data_source_id" filterable class="full"><el-option v-for="source in dataSources" :key="source.id" :label="source.name" :value="source.id" /></el-select></el-form-item>
          <el-form-item label="来源方式"><el-radio-group v-model="form.source_mode"><el-radio value="metric_name">完整指标名</el-radio><el-radio value="promql">高级 PromQL</el-radio></el-radio-group></el-form-item>
        </div>
        <el-form-item v-if="form.source_mode === 'metric_name'" label="完整指标名" required><el-input v-model="form.metric_name" placeholder="例如：cluster_ext_login_node_audit_user_violation" /></el-form-item>
        <el-form-item v-else label="PromQL" required><el-input v-model="form.query" type="textarea" :rows="4" placeholder="填写完整 PromQL" /></el-form-item>
        <el-form-item v-if="form.source_mode === 'metric_name'" label="精确标签筛选">
          <div class="selector-editor">
            <p class="muted">可选。只保留标签值完全相等的样本；无需填写 PromQL 或 JSON。</p>
            <div v-for="(selector, index) in selectorRows" :key="index" class="selector-row"><el-input v-model="selector.key" placeholder="标签名，例如 hostname" /><span>=</span><el-input v-model="selector.value" placeholder="精确值" /><el-button link type="danger" @click="selectorRows.splice(index, 1)">删除</el-button></div>
            <el-button size="small" @click="selectorRows.push({ key: '', value: '' })">添加筛选条件</el-button>
          </div>
        </el-form-item>
        <el-form-item label="说明"><el-input v-model="form.description" type="textarea" :rows="2" /></el-form-item>
        <el-divider content-position="left">真实查询预览</el-divider>
        <div class="preview-actions"><el-button type="primary" plain :loading="previewing" @click="preview">执行预览</el-button><span v-if="previewResult" class="muted">{{ previewResult.sample_count }} 条样本；实际查询：{{ previewResult.query }}</span></div>
        <el-table v-if="previewResult" :data="previewResult.samples" border size="small" max-height="260">
          <el-table-column label="原始标签" min-width="330"><template #default="{ row }"><code>{{ JSON.stringify(row.labels) }}</code></template></el-table-column>
          <el-table-column prop="value" label="样本值" width="100" />
          <el-table-column label="当前映射结果" min-width="250"><template #default="{ row }"><code>{{ JSON.stringify(row.mapped) }}</code></template></el-table-column>
        </el-table>
        </div>

        <div v-show="editorStep === 1" class="editor-step">
        <el-divider content-position="left">字段映射</el-divider>
        <p class="muted">先执行预览，查看真实标签；再将任意标签或样本值映射为稳定的平台字段。平台不会预设用户、节点或作业标签。</p>
        <el-table :data="form.field_mappings" border size="small" class="mapping-table">
          <el-table-column type="expand" width="42">
            <template #default="{ row }">
              <div class="mapping-rules">
                <el-form-item label="数据类型"><el-select v-model="row.value_type"><el-option label="文本" value="string" /><el-option label="文本集合" value="string_list" /><el-option label="数值" value="number" /><el-option label="整数" value="integer" /><el-option label="布尔值" value="boolean" /></el-select></el-form-item>
                <el-form-item label="单位"><el-input v-model="row.unit" placeholder="例如 bytes、cores、%" /></el-form-item>
                <el-form-item label="缺失时"><el-select v-model="row.missing_policy" :disabled="row.unique_key_part"><el-option label="拒绝该样本" value="reject" /><el-option label="忽略此字段" value="skip_field" /><el-option label="使用默认值" value="default" /></el-select></el-form-item>
                <el-form-item v-if="row.missing_policy === 'default'" label="默认值"><el-input v-model="row.default_value" /></el-form-item>
                <el-form-item label="忽略值"><el-select v-model="row.ignored_values" multiple filterable allow-create default-first-option placeholder="输入后回车，可配置多个精确值" /></el-form-item>
                <el-form-item label="条件忽略" class="condition-editor-item">
                  <div class="condition-editor">
                    <p class="muted">全部条件满足时忽略当前字段；“当前原始值”可用于判断节点列表。</p>
                    <div v-for="(condition, conditionIndex) in row.ignore_when" :key="conditionIndex" class="condition-row">
                      <el-select v-model="condition.field_key" filterable placeholder="条件字段"><el-option label="当前原始值" value="$value" /><el-option v-for="field in form.field_mappings.filter((item) => item.field_key && item.field_key !== row.field_key)" :key="field.field_key" :label="field.field_key" :value="field.field_key" /></el-select>
                      <el-select v-model="condition.operator" placeholder="判断"><el-option label="等于" value="equals" /><el-option label="等于（忽略大小写）" value="equals_ci" /><el-option label="不等于" value="not_equals" /><el-option label="存在" value="present" /><el-option label="缺失" value="missing" /><el-option label="可解析为 Slurm 节点列表" value="slurm_node_list" /></el-select>
                      <el-input v-if="['equals', 'equals_ci', 'not_equals'].includes(condition.operator)" v-model="condition.value" placeholder="比较值" />
                      <el-button link type="danger" @click="row.ignore_when.splice(conditionIndex, 1)">删除</el-button>
                    </div>
                    <el-button size="small" @click="addIgnoreCondition(row)">添加条件</el-button>
                  </div>
                </el-form-item>
                <el-form-item label="重复身份冲突"><el-select v-model="row.conflict_policy"><el-option label="拒绝冲突" value="reject" /><el-option label="保留先到值" value="keep_first" /><el-option label="使用后到值" value="replace" /><el-option label="仅补充空值" value="fill_if_empty" /><el-option label="集合并集" value="union" /></el-select></el-form-item>
                <el-form-item label="执行优先级"><el-input-number v-model="row.priority" :min="1" :max="10000" /></el-form-item>
                <el-form-item label="必填"><el-checkbox v-model="row.required" :disabled="row.unique_key_part">缺失时拒绝该样本</el-checkbox></el-form-item>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="平台字段键" min-width="180"><template #default="{ row }"><el-select v-model="row.field_key" filterable allow-create default-first-option placeholder="选择已有字段或输入新字段" @change="applyFieldCatalog(row)"><el-option v-for="field in reusableFieldCatalog" :key="field.field_key" :label="`${field.field_key} · ${field.display_name}`" :value="field.field_key"><span>{{ field.field_key }} · {{ field.display_name }}</span><el-tag v-if="field.inconsistent" type="warning" size="small" class="field-warning">定义不一致</el-tag></el-option></el-select></template></el-table-column>
          <el-table-column label="显示名称" min-width="130"><template #default="{ row }"><el-input v-model="row.display_name" /></template></el-table-column>
          <el-table-column label="来源" width="110"><template #default="{ row }"><el-select v-model="row.source_kind"><el-option label="标签" value="label" /><el-option label="样本值" value="value" /></el-select></template></el-table-column>
          <el-table-column label="标签名" min-width="125"><template #default="{ row }"><el-input v-model="row.source_key" :disabled="row.source_kind === 'value'" placeholder="预览后选择" /></template></el-table-column>
          <el-table-column label="角色" width="110"><template #default="{ row }"><el-select v-model="row.role"><el-option label="身份" value="identity" /><el-option label="维度" value="dimension" /><el-option label="属性" value="attribute" /><el-option label="值" value="value" /></el-select></template></el-table-column>
          <el-table-column label="唯一键" width="75"><template #default="{ row }"><el-checkbox v-model="row.unique_key_part" @change="syncUniqueKeyRule(row)" /></template></el-table-column>
          <el-table-column label="操作" width="72"><template #default="{ $index }"><el-button link type="danger" @click="form.field_mappings.splice($index, 1)">删除</el-button></template></el-table-column>
        </el-table>
        <div class="mapping-actions"><el-button @click="addMapping">添加字段</el-button></div>
        <el-form-item label="敏感字段确认"><el-checkbox v-model="form.sensitive_fields_confirmed">我确认 PID、命令行、路径、令牌或邮箱等字段的权限和保留范围</el-checkbox></el-form-item>
        </div>

        <div v-show="editorStep === 2" class="editor-step">
        <el-divider content-position="left">采集与存储</el-divider>
        <div class="form-grid">
          <el-form-item label="采样周期"><el-input-number v-model="form.sample_interval_seconds" :min="60" :step="60" /> <span class="unit">秒</span></el-form-item>
          <el-form-item label="数据失效时间"><el-input-number v-model="form.stale_after_seconds" :min="form.sample_interval_seconds" :step="60" /> <span class="unit">秒</span></el-form-item>
          <el-form-item label="保留时间"><el-input-number v-model="form.retention_seconds" :min="3600" :step="86400" /> <span class="unit">秒</span></el-form-item>
          <el-form-item label="最大序列数"><el-input-number v-model="form.max_series" :min="1" :step="100" /></el-form-item>
          <el-form-item label="存储方式"><el-select v-model="form.storage_policy" class="full"><el-option label="仅保留当前结果" value="current" /><el-option label="当前结果和历史采样" value="history" /></el-select></el-form-item>
          <el-form-item v-if="form.storage_policy === 'history'" label="最大保留样本"><el-input-number v-model="form.max_retention_samples" :min="1000" :step="100000" /></el-form-item>
          <el-form-item label="身份处理"><el-select v-model="form.identity_strategy" class="full"><el-option label="按已配置唯一键直接生成" value="direct" /><el-option label="作为数组作业身份基础来源" value="array_source_id" /><el-option label="将数组展示 ID 关联为稳定作业 ID" value="array_display_id" /></el-select></el-form-item>
          <el-form-item v-if="form.identity_strategy === 'array_display_id'" label="身份基础定义" required><el-select v-model="form.identity_reference_definition_id" filterable class="full" placeholder="选择已发布的作业基础定义"><el-option v-for="definition in identityReferenceOptions" :key="definition.id" :label="definition.name" :value="definition.id" /></el-select></el-form-item>
        </div>
        <el-divider content-position="left">使用位置</el-divider>
        <p class="muted">明确选择该定义可供哪些平台功能读取；不绑定时只采集和展示，不会进入业务页面。</p>
        <el-table :data="form.consumer_bindings" border size="small"><el-table-column label="功能键" min-width="190"><template #default="{ row }"><el-input v-model="row.consumer_key" placeholder="例如 job_monitoring.current" /></template></el-table-column><el-table-column label="显示名称" min-width="180"><template #default="{ row }"><el-input v-model="row.title" placeholder="例如 作业当前监控" /></template></el-table-column><el-table-column label="启用" width="80"><template #default="{ row }"><el-switch v-model="row.enabled" /></template></el-table-column><el-table-column label="操作" width="72"><template #default="{ $index }"><el-button link type="danger" @click="form.consumer_bindings.splice($index, 1)">删除</el-button></template></el-table-column></el-table>
        <div class="mapping-actions"><el-button @click="form.consumer_bindings.push({ consumer_key: '', title: '', enabled: true, priority: 100 })">添加使用位置</el-button></div>
        </div>

        <div v-show="editorStep === 3" class="editor-step">
          <el-alert title="保存只更新草稿，不会改变当前运行版本。保存后仍需在列表中校验并发布。" type="warning" :closable="false" show-icon />
          <el-divider content-position="left">配置摘要</el-divider>
          <el-descriptions :column="2" border>
            <el-descriptions-item label="指标名称">{{ form.name || '未填写' }}</el-descriptions-item>
            <el-descriptions-item label="稳定标识"><code>{{ form.key || '未填写' }}</code></el-descriptions-item>
            <el-descriptions-item label="来源方式">{{ form.source_mode === 'promql' ? '高级 PromQL' : '完整指标名' }}</el-descriptions-item>
            <el-descriptions-item label="预览结果">{{ previewResult ? `${previewResult.sample_count} 条样本` : '尚未预览' }}</el-descriptions-item>
            <el-descriptions-item label="输出字段">{{ form.field_mappings.length }} 个</el-descriptions-item>
            <el-descriptions-item label="启用位置">{{ form.consumer_bindings.filter((item) => item.enabled).length }} 个</el-descriptions-item>
            <el-descriptions-item label="采样周期">{{ form.sample_interval_seconds }} 秒</el-descriptions-item>
            <el-descriptions-item label="存储方式">{{ form.storage_policy === 'history' ? '当前结果和历史采样' : '仅保留当前结果' }}</el-descriptions-item>
          </el-descriptions>
        </div>
      </el-form>
      <template #footer>
        <div class="editor-footer"><el-button @click="dialogVisible = false">取消</el-button><div><el-button v-if="editorStep > 0" @click="editorStep--">上一步</el-button><el-button v-if="editorStep < 3" type="primary" @click="editorStep++">下一步</el-button><el-button v-else type="primary" :loading="saving" @click="save">保存草稿</el-button></div></div>
      </template>
    </el-dialog>

    <el-drawer v-model="dependencyVisible" title="指标定义关系" size="560px">
      <el-descriptions v-if="selectedDefinition" :column="1" border><el-descriptions-item label="名称">{{ selectedDefinition.name }}</el-descriptions-item><el-descriptions-item label="标识">{{ selectedDefinition.key }}</el-descriptions-item></el-descriptions>
      <el-divider content-position="left">当前运行关系{{ activeDependencyVersion ? `（v${activeDependencyVersion.version}）` : '' }}</el-divider>
      <el-table :data="activeDependencies" border size="small" class="dependency-table"><el-table-column prop="direction" label="方向" width="90" /><el-table-column prop="target_type" label="类型" width="120" /><el-table-column prop="title" label="名称" min-width="140" /><el-table-column prop="target_key" label="稳定键" min-width="160" /></el-table>
      <el-divider content-position="left">编辑草稿关系</el-divider>
      <el-table :data="dependencies" border size="small" class="dependency-table"><el-table-column prop="direction" label="方向" width="90" /><el-table-column prop="target_type" label="类型" width="120" /><el-table-column prop="title" label="名称" min-width="140" /><el-table-column prop="target_key" label="稳定键" min-width="160" /></el-table>
    </el-drawer>

    <el-drawer v-model="runsVisible" title="版本与运行记录" size="min(900px, 96vw)">
      <el-divider content-position="left">配置版本</el-divider>
      <p class="muted">恢复操作只生成可编辑草稿，不会立即改变当前运行版本；校验并发布后才会切换。</p>
      <el-table :data="versions" border size="small" max-height="280"><el-table-column prop="version" label="版本" width="80"><template #default="{ row }">v{{ row.version }}</template></el-table-column><el-table-column label="运行状态" width="110"><template #default="{ row }"><el-tag v-if="row.id === publishedVersionID" type="success" size="small">当前运行</el-tag><el-tag v-else size="small" type="info">历史</el-tag></template></el-table-column><el-table-column prop="created_by" label="创建人" width="120" /><el-table-column prop="created_at" label="时间" min-width="170"><template #default="{ row }">{{ new Date(row.created_at).toLocaleString() }}</template></el-table-column><el-table-column label="操作" width="110"><template #default="{ row }"><el-button link :disabled="row.id === publishedVersionID" @click="restoreVersion(row)">恢复为草稿</el-button></template></el-table-column></el-table>
      <el-divider content-position="left">校验与发布记录</el-divider>
      <el-descriptions v-if="dualReadSummary" :column="2" border size="small"><el-descriptions-item label="比对次数">{{ dualReadSummary.total_runs }}</el-descriptions-item><el-descriptions-item label="异常次数">{{ dualReadSummary.abnormal_runs }}</el-descriptions-item><el-descriptions-item label="累计一致">{{ dualReadSummary.matched }}</el-descriptions-item><el-descriptions-item label="累计不一致/缺失">{{ dualReadSummary.mismatched }} / {{ dualReadSummary.missing_in_platform }}</el-descriptions-item></el-descriptions>
      <el-table :data="runs" border size="small"><el-table-column prop="created_at" label="时间" min-width="170"><template #default="{ row }">{{ new Date(row.created_at).toLocaleString() }}</template></el-table-column><el-table-column prop="action" label="动作" width="100" /><el-table-column prop="status" label="结果" width="90" /><el-table-column prop="actor" label="执行者" width="120" /><el-table-column label="诊断" min-width="260"><template #default="{ row }"><code>{{ JSON.stringify(row.diagnostics) }}</code></template></el-table-column></el-table>
    </el-drawer>
    <el-drawer v-model="runtimePreviewVisible" title="当前运行版本预览" size="min(900px, 96vw)"><template v-if="runtimePreview"><p class="muted">{{ runtimePreview.total_samples }} 条原始样本，形成 {{ runtimePreview.stable_rows }} 条稳定记录；拒绝/转换失败 {{ runtimePreview.rejected_samples }} / {{ runtimePreview.conversion_errors }}；缺失默认值补充 {{ runtimePreview.defaulted_fields }}；重复身份 {{ runtimePreview.duplicate_identities }}（规则已解决 {{ runtimePreview.resolved_conflicts }}，拒绝冲突 {{ runtimePreview.conflicting_identities }}）；未解析 {{ runtimePreview.unresolved_identities }}，忽略数组汇总 {{ runtimePreview.ignored_array_summaries || 0 }}。这里读取当前发布快照，不写入数据。</p><el-table :data="runtimePreview.rows" border size="small" max-height="560"><el-table-column prop="identity" label="稳定身份" width="220" /><el-table-column label="稳定字段"><template #default="{ row }"><code>{{ JSON.stringify(row.fields) }}</code></template></el-table-column></el-table></template></el-drawer>
    <el-drawer v-model="currentRowsVisible" title="已存储的当前数据" size="min(900px, 96vw)"><p class="muted">共 {{ currentRowsTotal }} 条；这里展示平台已持久化、可供后续页面和规则读取的稳定字段。</p><el-table :data="currentRows" border size="small" max-height="600"><el-table-column prop="identity" label="稳定身份" width="220" /><el-table-column label="稳定字段"><template #default="{ row }"><code>{{ JSON.stringify(row.fields) }}</code></template></el-table-column><el-table-column prop="sampled_at" label="采集时间" width="180"><template #default="{ row }">{{ new Date(row.sampled_at).toLocaleString() }}</template></el-table-column></el-table></el-drawer>

    <el-drawer v-model="comparisonVisible" title="作业字段比对" size="min(980px, 96vw)">
      <p class="muted">只读检查当前定义映射的字段和现有 <code>job_currents</code>。不会写入作业、历史或告警数据，也不会改变运行路径。</p>
      <template v-if="comparisonResult">
        <p class="muted">实际查询：<code>{{ comparisonResult.query }}</code></p>
        <el-descriptions :column="2" border size="small">
          <el-descriptions-item label="原始样本">{{ comparisonResult.raw_sample_count }}</el-descriptions-item>
          <el-descriptions-item label="有作业 ID 的原始作业">{{ comparisonResult.raw_jobs_with_id }}</el-descriptions-item>
          <el-descriptions-item label="原始数据自身冲突">{{ comparisonResult.raw_job_ids_with_conflicts }}</el-descriptions-item>
          <el-descriptions-item label="规则忽略字段">{{ comparisonResult.raw_fields_ignored }}</el-descriptions-item>
          <el-descriptions-item label="一致">{{ comparisonResult.matched }}</el-descriptions-item>
          <el-descriptions-item label="字段不一致">{{ comparisonResult.mismatched }}</el-descriptions-item>
          <el-descriptions-item label="平台未找到">{{ comparisonResult.missing_in_platform }}</el-descriptions-item>
          <el-descriptions-item label="跨集群歧义">{{ comparisonResult.ambiguous_platform_job_ids }}</el-descriptions-item>
          <el-descriptions-item label="无法映射集群">{{ comparisonResult.raw_samples_unknown_cluster }}</el-descriptions-item>
        </el-descriptions>
        <p class="muted">本次比对字段：<code>{{ comparisonResult.compared_fields.join(', ') }}</code></p>
        <el-alert v-if="comparisonResult.unsupported_mapped_fields.length" :title="`暂不可与当前作业表比对：${comparisonResult.unsupported_mapped_fields.join(', ')}`" type="warning" :closable="false" class="comparison-note" />
        <el-table :data="Object.entries(comparisonResult.field_stats).map(([field, stats]) => ({ field, ...stats }))" border size="small" class="comparison-table">
          <el-table-column prop="field" label="字段" min-width="190" />
          <el-table-column prop="raw_present" label="来源有值" width="90" />
          <el-table-column prop="platform_present" label="平台有值" width="90" />
          <el-table-column prop="matched" label="一致" width="80" />
          <el-table-column prop="mismatched" label="不一致" width="80" />
          <el-table-column prop="raw_missing" label="来源缺失" width="90" />
          <el-table-column prop="platform_missing" label="平台缺失" width="90" />
        </el-table>
        <el-alert v-for="note in comparisonResult.notes" :key="note" :title="note" type="info" :closable="false" class="comparison-note" />
        <el-table :data="comparisonResult.samples" border size="small" max-height="460" class="comparison-table">
          <el-table-column prop="status" label="结果" width="190" />
          <el-table-column prop="job_id" label="作业 ID" width="130" />
          <el-table-column label="详情" min-width="360"><template #default="{ row }"><code>{{ JSON.stringify(row) }}</code></template></el-table-column>
        </el-table>
      </template>
    </el-drawer>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ArrowDown, Refresh } from '@element-plus/icons-vue'
import { getDataSources, type DataSourceItem } from '../api/datasources'
import { compareMonitorDefinitionCurrentJobs, createMonitorDefinition, exportPublishedMonitorDefinitions, getMonitorDefinitionCurrentRows, getMonitorDefinitionDependencies, getMonitorDefinitionDualReadSummary, getMonitorDefinitionRuns, getMonitorDefinitionVersions, getMonitorDefinitions, getMonitorFieldCatalog, getMonitorSourceCatalog, importMonitorDefinitionsAsDrafts, materializeMonitorDefinition, previewMonitorDefinition, previewMonitorDefinitionImport, previewMonitorDefinitionRuntimeRows, publishMonitorDefinition, rollbackMonitorDefinitionVersion, updateMonitorDefinition, validateMonitorDefinition, type MonitorDefinition, type MonitorDefinitionCurrentRow, type MonitorDefinitionDependency, type MonitorDefinitionDualReadSummary, type MonitorDefinitionExportPackage, type MonitorDefinitionJobComparison, type MonitorDefinitionPayload, type MonitorDefinitionPreview, type MonitorDefinitionRun, type MonitorDefinitionRuntimePreview, type MonitorDefinitionVersion, type MonitorFieldCatalogItem, type MonitorFieldMapping, type MonitorSourceCatalogItem } from '../api/monitorDefinitions'

const pageSize = 20
const router = useRouter()
const activeSection = ref('definitions')
const loading = ref(false)
const saving = ref(false)
const previewing = ref(false)
const dialogVisible = ref(false)
const editorStep = ref(0)
const sourceCatalogLoading = ref(false)
const editingID = ref<number | null>(null)
const keyword = ref('')
const page = ref(1)
const total = ref(0)
const items = ref<MonitorDefinition[]>([])
const dataSources = ref<DataSourceItem[]>([])
const fieldCatalog = ref<MonitorFieldCatalogItem[]>([])
const sourceCatalog = ref<MonitorSourceCatalogItem[]>([])
const sourceDefinitionCount = ref(0)
const sourceExistingRuleCount = ref(0)
const sourceDuplicateQueryGroups = ref(0)
const previewResult = ref<MonitorDefinitionPreview | null>(null)
const dependencyVisible = ref(false)
const comparisonVisible = ref(false)
const runsVisible = ref(false)
const runtimePreviewVisible = ref(false)
const currentRowsVisible = ref(false)
const selectedDefinition = ref<MonitorDefinition | null>(null)
const dependencies = ref<MonitorDefinitionDependency[]>([])
const activeDependencies = ref<MonitorDefinitionDependency[]>([])
const activeDependencyVersion = ref<MonitorDefinitionVersion | undefined>()
const comparisonResult = ref<MonitorDefinitionJobComparison | null>(null)
const runs = ref<MonitorDefinitionRun[]>([])
const versions = ref<MonitorDefinitionVersion[]>([])
const publishedVersionID = ref<number | undefined>()
const dualReadSummary = ref<MonitorDefinitionDualReadSummary | null>(null)
const runtimePreview = ref<MonitorDefinitionRuntimePreview | null>(null)
const currentRows = ref<MonitorDefinitionCurrentRow[]>([])
const currentRowsTotal = ref(0)
const selectorRows = ref<Array<{ key: string; value: string }>>([])
const form = reactive<MonitorDefinitionPayload>(emptyForm())

function emptyMapping(): MonitorFieldMapping { return { field_key: '', display_name: '', source_kind: 'label', source_key: '', value_type: 'string', unit: '', role: 'attribute', required: false, unique_key_part: false, missing_policy: 'skip_field', default_value: '', ignored_values: [], ignore_when: [], conflict_policy: 'fill_if_empty', priority: 100 } }
function emptyForm(): MonitorDefinitionPayload { return { key: '', name: '', description: '', data_source_id: 0, source_mode: 'metric_name', metric_name: '', query: '', selector: {}, sample_interval_seconds: 60, stale_after_seconds: 180, retention_seconds: 604800, max_series: 5000, max_retention_samples: 5000000, sensitive_fields_confirmed: false, storage_policy: 'current', identity_strategy: 'direct', field_mappings: [], consumer_bindings: [] } }
const identityReferenceOptions = computed(() => items.value.filter((item) => item.published_version_id && item.id !== editingID.value && item.field_mappings?.some((mapping) => mapping.field_key === 'job.array_job_id') && item.field_mappings?.some((mapping) => mapping.field_key === 'job.array_task_id')))
const comparableJobFields = new Set(['job.array_job_id', 'job.array_task_id', 'job.user', 'job.name', 'job.partition', 'job.state', 'job.reason', 'job.allocated_cpu_cores', 'job.allocated_memory_bytes', 'job.allocated_gpu_count', 'job.submit_time', 'job.start_time', 'job.elapsed_seconds', 'job.queue_seconds', 'job.time_limit_seconds', 'job.time_left_seconds'])
function canCompareCurrentJobs(item: MonitorDefinition) { const fields = item.field_mappings || []; return fields.some((mapping) => mapping.field_key === 'job.id') && fields.some((mapping) => comparableJobFields.has(mapping.field_key)) }
function enabledConsumerCount(bindings: MonitorDefinition['consumer_bindings']) { return (bindings || []).filter((item) => item.enabled).length }
watch(() => form.identity_strategy, (strategy) => { if (strategy === 'direct') form.identity_reference_definition_id = undefined })

async function loadData() {
  loading.value = true
  try { const response = await getMonitorDefinitions({ page: page.value, page_size: pageSize, keyword: keyword.value || undefined }); items.value = response.items; total.value = response.total } catch { ElMessage.error('加载指标定义失败') } finally { loading.value = false }
}
async function loadSourceCatalog() { if (sourceCatalog.value.length) return; sourceCatalogLoading.value = true; try { const response = await getMonitorSourceCatalog(); sourceCatalog.value = response.items; sourceDefinitionCount.value = response.definition_count; sourceExistingRuleCount.value = response.existing_rule_count; sourceDuplicateQueryGroups.value = response.duplicate_query_groups } catch { ElMessage.error('加载采集来源失败') } finally { sourceCatalogLoading.value = false } }
function handleSectionChange(section: string | number) { if (section === 'sources') loadSourceCatalog() }
function definitionStatusText(status: string) { if (status === 'published') return '已发布'; if (status === 'draft') return '草稿'; if (status === 'disabled') return '已停用'; return status || '未知' }
function handlePageTool(command: string) { if (command === 'export') exportPublished(); else if (command === 'import') importAsDrafts(); else if (command === 'compatibility') router.push('/platform-variables') }
async function exportPublished() { try { const payload = await exportPublishedMonitorDefinitions(); const blob = new Blob([JSON.stringify(payload, null, 2) + '\n'], { type: 'application/json' }); const url = URL.createObjectURL(blob); const link = document.createElement('a'); link.href = url; link.download = 'monitor-definitions-published.json'; link.click(); URL.revokeObjectURL(url); ElMessage.success(`已导出 ${payload.definitions.length} 条发布定义`) } catch (error: any) { ElMessage.error(error?.response?.data?.error || '导出失败') } }
function importAsDrafts() { const input = document.createElement('input'); input.type = 'file'; input.accept = 'application/json,.json'; input.onchange = async () => { const file = input.files?.[0]; if (!file) return; try { const payload = JSON.parse(await file.text()) as MonitorDefinitionExportPackage; const plan = await previewMonitorDefinitionImport(payload); const creates = plan.items.filter((item) => item.action === 'create').length; const updates = plan.items.filter((item) => item.action === 'update_draft').length; await ElMessageBox.confirm(`预检通过：新建 ${creates} 条、更新草稿 ${updates} 条。导入不会改变当前运行版本，是否继续？`, '导入发布配置', { type: 'warning', confirmButtonText: '导入为草稿', cancelButtonText: '取消' }); const result = await importMonitorDefinitionsAsDrafts(payload); ElMessage.success(`导入完成：新建 ${result.created} 条，更新草稿 ${result.updated} 条；运行版本未变化`); await loadData() } catch (error: any) { if (error !== 'cancel' && error !== 'close') { const data = error?.response?.data; ElMessage.error(data?.issues?.join('；') || data?.error || error?.message || '导入失败') } } }; input.click() }
function openCreate() { editingID.value = null; editorStep.value = 0; Object.assign(form, emptyForm()); selectorRows.value = []; previewResult.value = null; dialogVisible.value = true }
function openEdit(item: MonitorDefinition) { editingID.value = item.id; editorStep.value = 0; Object.assign(form, { key: item.key, name: item.name, description: item.description || '', data_source_id: item.data_source_id, source_mode: item.source_mode, metric_name: item.metric_name || '', query: item.query || '', selector: { ...(item.selector || {}) }, sample_interval_seconds: item.sample_interval_seconds, stale_after_seconds: item.stale_after_seconds || item.sample_interval_seconds * 3, retention_seconds: item.retention_seconds, max_series: item.max_series || 5000, max_retention_samples: item.max_retention_samples || 5000000, sensitive_fields_confirmed: item.sensitive_fields_confirmed || false, storage_policy: item.storage_policy || 'current', identity_strategy: item.identity_strategy === ('raw_job_id' as any) ? 'direct' : (item.identity_strategy || 'direct'), identity_reference_definition_id: item.identity_reference_definition_id, field_mappings: (item.field_mappings || []).map((mapping) => ({ ...mapping, ignored_values: [...(mapping.ignored_values || [])], ignore_when: (mapping.ignore_when || []).map((condition) => ({ ...condition })) })), consumer_bindings: (item.consumer_bindings || []).map((binding) => ({ ...binding })) }); selectorRows.value = Object.entries(item.selector || {}).map(([key, value]) => ({ key, value: String(value) })); previewResult.value = null; dialogVisible.value = true }
function addMapping() { form.field_mappings.push(emptyMapping()) }
function addIgnoreCondition(mapping: MonitorFieldMapping) { mapping.ignore_when.push({ field_key: '$value', operator: 'equals', value: '' }) }
const reusableFieldCatalog = computed(() => fieldCatalog.value.filter((item) => item.available_for_mapping))
function applyFieldCatalog(mapping: MonitorFieldMapping) { const field = fieldCatalog.value.find((item) => item.field_key === mapping.field_key); if (!field || !field.available_for_mapping) return; mapping.display_name = field.display_name; mapping.value_type = field.value_type; mapping.unit = field.unit || ''; mapping.role = field.role }
function syncUniqueKeyRule(mapping: MonitorFieldMapping) { if (mapping.unique_key_part) { mapping.required = true; mapping.missing_policy = 'reject' } }
function syncSelectors() { form.selector = Object.fromEntries(selectorRows.value.map((item) => [item.key.trim(), item.value]).filter(([key]) => Boolean(key))) }
async function preview() { syncSelectors(); previewing.value = true; try { previewResult.value = await previewMonitorDefinition(form) } catch (error: any) { ElMessage.error(error?.response?.data?.error || '预览失败') } finally { previewing.value = false } }
async function save() { syncSelectors(); saving.value = true; try { if (editingID.value) await updateMonitorDefinition(editingID.value, form); else await createMonitorDefinition(form); ElMessage.success(editingID.value ? '草稿已更新，需重新发布才会形成新版本' : '草稿已保存'); dialogVisible.value = false; await loadData() } catch (error: any) { ElMessage.error(error?.response?.data?.error || '保存失败') } finally { saving.value = false } }
async function validate(item: MonitorDefinition) { try { const result = await validateMonitorDefinition(item.id); if (result.valid) ElMessage.success(`校验通过：${result.sample_count} 条样本，预计每天 ${result.estimated_daily_samples.toFixed(0)} 条`); else ElMessage.error(result.issues.join('；')) } catch (error: any) { ElMessage.error(error?.response?.data?.error || '校验失败') } }
async function compareCurrentJobs(item: MonitorDefinition) { comparisonResult.value = null; comparisonVisible.value = true; try { comparisonResult.value = await compareMonitorDefinitionCurrentJobs(item.id) } catch (error: any) { comparisonVisible.value = false; ElMessage.error(error?.response?.data?.error || '作业字段比对失败') } }
async function publish(item: MonitorDefinition) { try { await publishMonitorDefinition(item.id); ElMessage.success('已发布并原子切换到新运行版本'); await loadData() } catch (error: any) { const data = error?.response?.data; ElMessage.error(data?.issues?.join('；') || data?.error || '发布失败') } }
async function showDependencies(item: MonitorDefinition) { selectedDefinition.value = item; dependencyVisible.value = true; try { const result = await getMonitorDefinitionDependencies(item.id); dependencies.value = result.draft_items || result.items; activeDependencies.value = result.active_items || []; activeDependencyVersion.value = result.active_version } catch { dependencies.value = []; activeDependencies.value = []; activeDependencyVersion.value = undefined; ElMessage.error('加载关系失败') } }
async function showRuns(item: MonitorDefinition) { selectedDefinition.value = item; runsVisible.value = true; dualReadSummary.value = null; try { const [result, summary, versionResult] = await Promise.all([getMonitorDefinitionRuns(item.id), getMonitorDefinitionDualReadSummary(item.id), getMonitorDefinitionVersions(item.id)]); runs.value = result.items; dualReadSummary.value = summary; versions.value = versionResult.items; publishedVersionID.value = versionResult.published_version_id } catch { runs.value = []; versions.value = []; ElMessage.error('加载记录失败') } }
async function restoreVersion(version: MonitorDefinitionVersion) { if (!selectedDefinition.value) return; try { await ElMessageBox.confirm(`将 v${version.version} 恢复为新的编辑草稿？当前运行版本不会变化。`, '恢复历史版本', { type: 'warning', confirmButtonText: '恢复为草稿', cancelButtonText: '取消' }); await rollbackMonitorDefinitionVersion(selectedDefinition.value.id, version.version); ElMessage.success(`已将 v${version.version} 恢复为草稿，当前运行版本未变化`); runsVisible.value = false; await loadData() } catch (error: any) { if (error !== 'cancel' && error !== 'close') ElMessage.error(error?.response?.data?.error || '恢复版本失败') } }
async function showRuntimePreview(item: MonitorDefinition) { runtimePreviewVisible.value = true; runtimePreview.value = null; try { runtimePreview.value = await previewMonitorDefinitionRuntimeRows(item.id) } catch (error: any) { runtimePreviewVisible.value = false; ElMessage.error(error?.response?.data?.error || '加载运行预览失败') } }
async function materialize(item: MonitorDefinition) { try { const result = await materializeMonitorDefinition(item.id); ElMessage.success(`已采集并存储 ${result.stored_rows} 条稳定记录`) } catch (error: any) { ElMessage.error(error?.response?.data?.error || '采集失败') } }
async function showCurrentRows(item: MonitorDefinition) { currentRowsVisible.value = true; currentRows.value = []; currentRowsTotal.value = 0; try { const result = await getMonitorDefinitionCurrentRows(item.id); currentRows.value = result.items; currentRowsTotal.value = result.total } catch (error: any) { currentRowsVisible.value = false; ElMessage.error(error?.response?.data?.error || '加载已存储数据失败') } }
function handleRowAction(command: string, item: MonitorDefinition) {
  if (command === 'validate') validate(item)
  else if (command === 'compare') compareCurrentJobs(item)
  else if (command === 'preview') showRuntimePreview(item)
  else if (command === 'materialize') materialize(item)
  else if (command === 'data') showCurrentRows(item)
  else if (command === 'dependencies') showDependencies(item)
  else if (command === 'runs') showRuns(item)
}

onMounted(async () => { try { const [sourceResponse, fieldResponse] = await Promise.all([getDataSources({ page: 1, page_size: 200 }), getMonitorFieldCatalog()]); dataSources.value = sourceResponse.items; fieldCatalog.value = fieldResponse.items } catch { ElMessage.warning('数据源或字段目录加载失败') }; await loadData() })
</script>

<style scoped>
.header-actions,
.table-toolbar,
.preview-actions {
  display: flex;
  align-items: center;
  gap: 12px;
}

.header-actions {
  margin-left: auto;
}

.concept-grid {
  display: grid;
  grid-template-columns: minmax(180px, 1fr) 32px minmax(220px, 1fr) 32px minmax(220px, 1fr);
  align-items: center;
  gap: 10px;
  margin: 0 0 18px;
}

.concept-card {
  min-height: 74px;
  padding: 15px 18px;
  border: 1px solid var(--ops-border);
  border-radius: 10px;
  background: var(--ops-surface);
}

.concept-card.primary {
  border-color: #a8c7fa;
  background: #f3f8ff;
}

.concept-card strong,
.concept-card span {
  display: block;
}

.concept-card strong {
  margin-bottom: 6px;
  color: var(--ops-text);
  font-size: 16px;
}

.concept-card span,
.section-description,
.definition-key {
  color: var(--el-text-color-secondary);
  font-size: 13px;
}

.concept-arrow {
  color: #94a3b8;
  font-size: 22px;
  text-align: center;
}

.workspace-tabs :deep(.el-tabs__header) {
  margin-bottom: 16px;
}

.table-toolbar {
  justify-content: space-between;
  margin-bottom: 16px;
}

.section-title {
  margin: 0;
  color: var(--ops-text);
  font-size: 18px;
}

.section-description {
  margin: 6px 0 0;
}

.section-panel,
.guide-panel {
  padding-top: 20px;
}

.section-panel > .section-description {
  margin-bottom: 18px;
}

.definition-name {
  margin-bottom: 4px;
  font-weight: 600;
}

.source-text {
  margin-left: 8px;
}

.source-table {
  margin-top: 16px;
}

.guide-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 16px;
  margin-top: 18px;
}

.guide-grid > div {
  min-height: 145px;
  padding: 18px;
  border: 1px solid var(--ops-border);
  border-radius: 8px;
  background: var(--ops-surface);
}

.guide-grid p {
  min-height: 44px;
  color: var(--el-text-color-secondary);
  line-height: 1.6;
}

.keyword {
  width: 280px;
}

.pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}

.editor-steps {
  margin: 4px 0 28px;
}

.editor-step {
  min-height: 420px;
}

.editor-step > .el-alert {
  margin-bottom: 18px;
}

.editor-footer {
  display: flex;
  justify-content: space-between;
  width: 100%;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 16px;
}

.full,
.selector-editor,
.condition-editor {
  width: 100%;
}

.unit {
  margin-left: 8px;
  color: var(--el-text-color-secondary);
}

.selector-row,
.condition-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 6px 0;
}

.mapping-table {
  margin-top: 10px;
}

.mapping-rules {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 0 16px;
  padding: 12px 24px 0;
}

.condition-editor-item {
  grid-column: 1/-1;
}

.condition-row > * {
  flex: 1;
}

.condition-row .el-button {
  flex: 0 0 auto;
}

.field-warning {
  float: right;
  margin-left: 8px;
}

.mapping-actions {
  margin-top: 10px;
}

.preview-actions {
  margin: 8px 0 12px;
}

.dependency-table,
.comparison-table,
.catalog-summary {
  margin-top: 16px;
}

.comparison-note {
  margin-top: 10px;
}

.muted {
  color: var(--el-text-color-secondary);
  font-size: 13px;
}

code {
  white-space: normal;
  word-break: break-all;
}

@media (max-width: 900px) {
  .concept-grid,
  .guide-grid {
    grid-template-columns: 1fr;
  }

  .concept-arrow {
    display: none;
  }

  .editor-steps :deep(.el-step__description) {
    display: none;
  }
}

@media (max-width: 720px) {
  .form-grid,
  .mapping-rules {
    grid-template-columns: 1fr;
  }

  .table-toolbar,
  .header-actions,
  .selector-row,
  .condition-row {
    align-items: stretch;
    flex-direction: column;
  }

  .keyword {
    width: 100%;
  }
}
</style>
