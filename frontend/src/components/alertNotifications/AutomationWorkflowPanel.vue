<template>
  <div class="automation-panel">
    <div class="table-toolbar automation-toolbar">
      <el-input v-model="keyword" clearable placeholder="搜索流程名称或标识" class="search-input" />
      <div class="toolbar-actions">
        <el-button :icon="Refresh" :loading="loading" @click="loadWorkflows">刷新</el-button>
        <el-button type="primary" :icon="Plus" @click="openCreate">新建流程</el-button>
      </div>
    </div>

    <el-alert type="info" :closable="false" show-icon>
      流程负责节点顺序、条件、模板和通道选择；账号密码等敏感信息仍保存在通知通道或 Connector 中。
    </el-alert>

    <el-table :data="filteredWorkflows" v-loading="loading" border class="workflow-table">
      <el-table-column prop="name" label="流程名称" min-width="180" />
      <el-table-column prop="key" label="标识" min-width="170" />
      <el-table-column prop="category" label="分类" width="140" />
      <el-table-column label="版本" width="90">
        <template #default="{ row }">{{ row.published_version || '未发布' }}</template>
      </el-table-column>
      <el-table-column label="状态" width="100">
        <template #default="{ row }">
          <el-tag :type="row.enabled ? 'success' : 'info'">{{ row.enabled ? '已启用' : '已停用' }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column prop="description" label="说明" min-width="220" show-overflow-tooltip />
      <el-table-column label="操作" width="390" fixed="right">
        <template #default="{ row }">
          <el-button size="small" @click="openEditor(row)">配置</el-button>
          <el-button size="small" :disabled="!row.published_version" @click="openRuns(row)">运行记录</el-button>
          <el-button size="small" type="primary" plain :disabled="!row.enabled" @click="openRun(row)">手动运行</el-button>
          <el-button size="small" :type="row.enabled ? 'warning' : 'success'" plain :disabled="!row.published_version" @click="toggleWorkflow(row)">
            {{ row.enabled ? '停用' : '启用' }}
          </el-button>
          <el-button size="small" type="danger" text @click="removeWorkflow(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-dialog v-model="createVisible" title="新建自动化流程" width="620px">
      <el-form label-width="90px">
        <el-form-item label="流程标识" :error="workflowKeyError">
          <el-input v-model="createForm.key" placeholder="例如 job-health-email" />
          <div class="field-help">须以英文字母开头，只能包含字母、数字、下划线和短横线。</div>
        </el-form-item>
        <el-form-item label="流程名称"><el-input v-model="createForm.name" /></el-form-item>
        <el-form-item label="分类"><el-input v-model="createForm.category" placeholder="例如 job_notification" /></el-form-item>
        <el-form-item label="说明"><el-input v-model="createForm.description" type="textarea" :rows="3" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="createWorkflow">创建并配置</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="editorVisible" title="自动化流程编辑器" width="min(1500px, 96vw)" top="3vh" destroy-on-close>
      <div v-if="editingWorkflow" class="editor-meta">
        <el-input v-model="editingWorkflow.name" placeholder="流程名称" />
        <el-input v-model="editingWorkflow.category" placeholder="分类" />
        <el-input v-model="editingWorkflow.description" placeholder="说明" />
        <el-tag>{{ editingWorkflow.key }}</el-tag>
      </div>

      <div class="workflow-editor">
        <aside class="node-palette">
          <h3>节点库</h3>
          <el-button
            v-for="item in nodeTypes"
            :key="item.type"
            class="palette-node"
            plain
            @click="addNode(item)"
          >
            <span>{{ item.title }}</span>
            <small>{{ item.category }}</small>
          </el-button>
        </aside>

        <main class="flow-canvas">
          <div v-if="!definition.nodes.length" class="empty-canvas">从左侧添加触发节点和执行节点</div>
          <div v-for="(node, index) in definition.nodes" :key="node.id" class="flow-row">
            <button class="flow-node" :class="{ selected: selectedNode?.id === node.id }" @click="selectNode(node)">
              <el-tag size="small" :type="nodeType(node.type)?.trigger ? 'warning' : node.type === 'end' ? 'success' : 'info'">
                {{ nodeType(node.type)?.title || node.type }}
              </el-tag>
              <strong>{{ node.name }}</strong>
              <code>{{ node.id }}</code>
            </button>
            <div v-if="index < definition.nodes.length - 1" class="flow-links">
              <span v-for="edge in outgoingEdges(node.id)" :key="edge.id">
                {{ edge.route || '默认' }} → {{ nodeName(edge.to) }}
              </span>
              <span v-if="!outgoingEdges(node.id).length" class="missing-link">尚未连线</span>
            </div>
          </div>
        </main>

        <aside class="node-properties">
          <template v-if="selectedNode">
            <div class="property-title">
              <h3>节点配置</h3>
              <el-button size="small" type="danger" text @click="removeSelectedNode">删除节点</el-button>
            </div>
            <el-form label-position="top" size="small">
              <el-form-item label="节点 ID"><el-input v-model="selectedNode.id" disabled /></el-form-item>
              <el-form-item label="节点名称"><el-input v-model="selectedNode.name" /></el-form-item>
              <el-form-item v-for="field in selectedNodeType?.config_schema || []" :key="field.key" :label="field.title">
                <el-select v-if="field.type === 'select'" v-model="selectedNode.config[field.key]" class="full-width">
                  <el-option v-for="option in field.options || []" :key="option" :label="option" :value="option" />
                </el-select>
                <el-select v-else-if="field.type === 'multi_select'" v-model="selectedNode.config[field.key]" multiple class="full-width">
                  <el-option v-for="option in field.options || []" :key="option" :label="option" :value="option" />
                </el-select>
                <el-input-number v-else-if="field.type === 'number'" v-model="numberConfig[field.key]" :min="0" class="full-width" @change="syncNumberConfig(field.key)" />
                <el-select v-else-if="field.type === 'notification_channel'" v-model="selectedNode.config[field.key]" filterable class="full-width">
                  <el-option v-for="channel in channels" :key="channel.key" :label="`${channel.name}（${channel.key}${channel.enabled ? '' : '，未启用'}）`" :value="channel.key" />
                </el-select>
                <el-input v-else v-model="textConfig[field.key]" :type="field.type === 'textarea' ? 'textarea' : 'text'" :rows="field.type === 'textarea' ? 6 : undefined" @focus="activeConfigKey = field.key" @input="syncTextConfig(field.key)" />
                <small v-if="field.description" class="field-help">{{ field.description }}</small>
              </el-form-item>
              <section v-if="availableFields.length" class="available-fields">
                <div class="available-fields-title">
                  <strong>可插入字段</strong>
                  <span>点击后插入当前输入框</span>
                </div>
                <div v-for="group in availableFieldGroups" :key="group.nodeId" class="field-group">
                  <div class="field-group-name">{{ group.nodeName }}</div>
                  <el-tooltip v-for="field in group.fields" :key="field.token" placement="top" :content="fieldHelp(field)">
                    <el-button size="small" plain class="field-chip" @click="insertAvailableField(field.token)">
                      {{ field.label }}<span v-if="field.sensitive"> · 敏感</span>
                    </el-button>
                  </el-tooltip>
                </div>
              </section>
              <section v-if="selectedNode.type === 'render_template'" class="template-preview">
                <strong>示例预览</strong>
                <div class="preview-subject">{{ templatePreview.subject || '尚未填写标题' }}</div>
                <pre>{{ templatePreview.content || '尚未填写正文' }}</pre>
              </section>
              <div v-if="!selectedNodeType?.trigger && selectedNode.type !== 'end'" class="retry-grid">
                <el-form-item label="最大尝试次数"><el-input-number v-model="selectedNode.retry!.max_attempts" :min="1" :max="20" /></el-form-item>
                <el-form-item label="退避秒数"><el-input-number v-model="selectedNode.retry!.backoff_seconds" :min="0" /></el-form-item>
              </div>
            </el-form>
          </template>
          <el-empty v-else description="选择画布中的节点" :image-size="70" />
        </aside>
      </div>

      <section class="edge-editor">
        <div class="edge-header"><h3>节点连线</h3><el-button size="small" :icon="Plus" @click="addEdge">新增连线</el-button></div>
        <el-table :data="definition.edges" size="small" border max-height="230">
          <el-table-column label="来源" min-width="160"><template #default="{ row }"><el-select v-model="row.from" class="full-width"><el-option v-for="node in definition.nodes" :key="node.id" :label="node.name" :value="node.id" /></el-select></template></el-table-column>
          <el-table-column label="分支" min-width="130"><template #default="{ row }"><el-select v-model="row.route" allow-create filterable class="full-width"><el-option v-for="route in routesFor(row.from)" :key="route" :label="route" :value="route" /></el-select></template></el-table-column>
          <el-table-column label="目标" min-width="160"><template #default="{ row }"><el-select v-model="row.to" class="full-width"><el-option v-for="node in definition.nodes" :key="node.id" :label="node.name" :value="node.id" /></el-select></template></el-table-column>
          <el-table-column width="80"><template #default="{ $index }"><el-button type="danger" text @click="definition.edges.splice($index, 1)">删除</el-button></template></el-table-column>
        </el-table>
      </section>

      <el-alert v-if="validation && !validation.valid" type="error" :closable="false" class="validation-alert">
        <div v-for="issue in validation.issues" :key="`${issue.path}-${issue.code}`"><code>{{ issue.path }}</code>：{{ issue.message }}</div>
      </el-alert>
      <template #footer>
        <span class="draft-status">草稿节点 {{ definition.nodes.length }} 个，连线 {{ definition.edges.length }} 条</span>
        <el-button @click="editorVisible = false">关闭</el-button>
        <el-button :loading="saving" @click="saveDraft(false)">保存草稿</el-button>
        <el-button type="primary" :loading="saving" @click="saveDraft(true)">校验并发布</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="runVisible" title="手动运行" width="680px">
      <el-alert type="warning" :closable="false">发送通知节点会真实投递，请确认当前流程使用的通道和接收人。</el-alert>
      <el-input v-model="runInputText" type="textarea" :rows="12" class="run-input" />
      <template #footer><el-button @click="runVisible = false">取消</el-button><el-button type="primary" :loading="running" @click="runWorkflow">确认运行</el-button></template>
    </el-dialog>

    <el-drawer v-model="runsVisible" title="流程运行记录" size="min(900px, 92vw)">
      <el-table :data="runs" v-loading="runsLoading" border @row-click="loadRunDetail">
        <el-table-column prop="id" label="运行 ID" width="90" />
        <el-table-column prop="trigger_type" label="触发方式" width="110" />
        <el-table-column label="状态" width="110"><template #default="{ row }"><el-tag :type="runStatusType(row.status)">{{ runStatusText(row.status) }}</el-tag></template></el-table-column>
        <el-table-column prop="current_node_id" label="当前节点" min-width="140" />
        <el-table-column label="开始时间" min-width="170"><template #default="{ row }">{{ timeText(row.started_at) }}</template></el-table-column>
        <el-table-column prop="error" label="错误" min-width="180" show-overflow-tooltip />
        <el-table-column label="操作" width="150" fixed="right">
          <template #default="{ row }">
            <el-button v-if="['pending', 'running', 'waiting'].includes(row.status)" size="small" type="warning" text @click.stop="cancelRun(row)">取消</el-button>
            <el-button v-if="['failed', 'timed_out', 'cancelled'].includes(row.status)" size="small" type="primary" text @click.stop="retryRun(row)">重新运行</el-button>
          </template>
        </el-table-column>
      </el-table>
      <div v-if="runDetail" class="run-detail">
        <h3>运行 #{{ runDetail.run.id }} 节点轨迹</h3>
        <el-timeline>
          <el-timeline-item v-for="step in runDetail.steps" :key="step.id" :type="runStatusType(step.status)" :timestamp="timeText(step.started_at)">
            <strong>{{ step.node_id }}</strong> · {{ step.node_type }} · {{ runStatusText(step.status) }} · 第 {{ step.attempt }} 次
            <pre v-if="step.error">{{ step.error }}</pre>
          </el-timeline-item>
        </el-timeline>
      </div>
    </el-drawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus, Refresh } from '@element-plus/icons-vue'
import type { AlertNotificationChannelItem } from '../../api/alertNotifications'
import {
  cancelAutomationRun,
  createAutomationWorkflow,
  deleteAutomationWorkflow,
  getAutomationNodeTypes,
  getAutomationRun,
  getAutomationRuns,
  getAutomationWorkflow,
  getAutomationWorkflows,
  publishAutomationWorkflow,
  saveAutomationDraft,
  startAutomationRun,
  retryAutomationRun,
  updateAutomationWorkflow,
} from '../../api/automation'
import type {
  AutomationDefinition,
  AutomationEdge,
  AutomationNode,
  AutomationNodeType,
  AutomationOutputField,
  AutomationRun,
  AutomationStepRun,
  AutomationValidation,
  AutomationWorkflow,
} from '../../api/automation'

const props = defineProps<{ channels: AlertNotificationChannelItem[] }>()
const loading = ref(false)
const saving = ref(false)
const running = ref(false)
const runsLoading = ref(false)
const keyword = ref('')
const workflows = ref<AutomationWorkflow[]>([])
const nodeTypes = ref<AutomationNodeType[]>([])
const editorVisible = ref(false)
const createVisible = ref(false)
const runVisible = ref(false)
const runsVisible = ref(false)
const editingWorkflow = ref<AutomationWorkflow | null>(null)
const selectedNode = ref<AutomationNode | null>(null)
const validation = ref<AutomationValidation | null>(null)
const runTarget = ref<AutomationWorkflow | null>(null)
const runInputText = ref('{\n  "job_id": "",\n  "cluster_id": 0\n}')
const runs = ref<AutomationRun[]>([])
const runDetail = ref<{ run: AutomationRun; steps: AutomationStepRun[] } | null>(null)
const definition = reactive<AutomationDefinition>({ schema_version: 1, nodes: [], edges: [] })
const textConfig = reactive<Record<string, string>>({})
const numberConfig = reactive<Record<string, number>>({})
const activeConfigKey = ref('')
const createForm = reactive({ key: '', name: '', category: 'notification', description: '' })
const workflowKeyPattern = /^[A-Za-z][A-Za-z0-9_-]{0,127}$/
const workflowKeyError = computed(() => {
  const key = createForm.key.trim()
  return key && !workflowKeyPattern.test(key) ? '标识须以英文字母开头，且只能包含字母、数字、_、-' : ''
})
const channels = computed(() => props.channels)
const filteredWorkflows = computed(() => {
  const query = keyword.value.trim().toLowerCase()
  return query ? workflows.value.filter((item) => `${item.name} ${item.key} ${item.category}`.toLowerCase().includes(query)) : workflows.value
})
const selectedNodeType = computed(() => selectedNode.value ? nodeType(selectedNode.value.type) : undefined)
interface AvailableField extends AutomationOutputField { token: string; nodeId: string; nodeName: string }
const availableFields = computed<AvailableField[]>(() => {
  if (!selectedNode.value) return []
  const upstream = upstreamNodeIDs(selectedNode.value.id)
  const result: AvailableField[] = []
  for (const node of definition.nodes) {
    if (!upstream.has(node.id)) continue
    for (const field of nodeType(node.type)?.output_schema || []) {
      result.push({ ...field, token: `{{ ${node.id}.${field.path} }}`, nodeId: node.id, nodeName: node.name })
    }
  }
  return result
})
const availableFieldGroups = computed(() => {
  const groups: Array<{ nodeId: string; nodeName: string; fields: AvailableField[] }> = []
  for (const field of availableFields.value) {
    let group = groups.find((item) => item.nodeId === field.nodeId)
    if (!group) {
      group = { nodeId: field.nodeId, nodeName: field.nodeName, fields: [] }
      groups.push(group)
    }
    group.fields.push(field)
  }
  return groups
})
const templatePreview = computed(() => ({
  subject: renderExample(String(selectedNode.value?.config.subject_template || '')),
  content: renderExample(String(selectedNode.value?.config.content_template || '')),
}))

async function loadWorkflows() {
  loading.value = true
  try {
    const [workflowResult, typeResult] = await Promise.all([getAutomationWorkflows(), getAutomationNodeTypes()])
    workflows.value = workflowResult.items || []
    nodeTypes.value = typeResult.items || []
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || '加载自动化流程失败')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  Object.assign(createForm, { key: '', name: '', category: 'notification', description: '' })
  createVisible.value = true
}

async function createWorkflow() {
  if (!createForm.key.trim() || !createForm.name.trim() || !createForm.category.trim()) return ElMessage.warning('请填写流程标识、名称和分类')
  if (!workflowKeyPattern.test(createForm.key.trim())) return ElMessage.warning('流程标识格式不正确，请按输入框下方规则填写')
  saving.value = true
  try {
    const detail = await createAutomationWorkflow({ ...createForm })
    createVisible.value = false
    await loadWorkflows()
    await openEditor(detail.workflow)
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || '创建流程失败')
  } finally {
    saving.value = false
  }
}

async function removeWorkflow(workflow: AutomationWorkflow) {
  try {
    await ElMessageBox.confirm(
      `确认删除流程“${workflow.name}”？没有运行记录时会直接删除；已有运行记录时会归档并停用。`,
      '删除自动化流程',
      { type: 'warning', confirmButtonText: '确认删除' },
    )
    const result = await deleteAutomationWorkflow(workflow.id)
    ElMessage.success(result.deleted ? '流程已删除' : '流程已有运行历史，已归档并停用')
    await loadWorkflows()
  } catch (error: any) {
    if (error !== 'cancel' && error !== 'close') ElMessage.error(error?.response?.data?.error || '删除流程失败')
  }
}

async function openEditor(workflow: AutomationWorkflow) {
  try {
    const detail = await getAutomationWorkflow(workflow.id)
    editingWorkflow.value = { ...detail.workflow }
    const source = detail.draft?.definition || detail.published?.definition || { schema_version: 1, nodes: [], edges: [] }
    definition.schema_version = source.schema_version || 1
    definition.nodes.splice(0, definition.nodes.length, ...structuredClone(source.nodes || []))
    definition.edges.splice(0, definition.edges.length, ...structuredClone(source.edges || []))
    selectedNode.value = null
    validation.value = null
    editorVisible.value = true
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || '加载流程详情失败')
  }
}

function nodeType(type: string) { return nodeTypes.value.find((item) => item.type === type) }
function nodeName(id: string) { return definition.nodes.find((item) => item.id === id)?.name || id }
function outgoingEdges(id: string) { return definition.edges.filter((item) => item.from === id) }
function routesFor(id: string) { return nodeType(definition.nodes.find((item) => item.id === id)?.type || '')?.routes || [] }

function addNode(type: AutomationNodeType) {
  const base = type.type.replace(/[^A-Za-z0-9_]/g, '_') || 'node'
  let id = base
  let sequence = 2
  while (definition.nodes.some((item) => item.id === id)) id = `${base}_${sequence++}`
  const config: Record<string, unknown> = {}
  for (const field of type.config_schema || []) {
    if (field.default !== undefined) config[field.key] = structuredClone(field.default)
    else if (field.type === 'multi_select') config[field.key] = []
    else config[field.key] = ''
  }
  const node: AutomationNode = { id, type: type.type, name: type.title, config, retry: { max_attempts: 1, backoff_seconds: 0 } }
  definition.nodes.push(node)
  selectNode(node)
}

function selectNode(node: AutomationNode) {
  if (!node.retry) node.retry = { max_attempts: 1, backoff_seconds: 0 }
  selectedNode.value = node
  Object.keys(textConfig).forEach((key) => delete textConfig[key])
  Object.keys(numberConfig).forEach((key) => delete numberConfig[key])
  for (const field of nodeType(node.type)?.config_schema || []) {
    if (field.type === 'number') numberConfig[field.key] = Number(node.config[field.key] || 0)
    else if (!['select', 'multi_select', 'notification_channel'].includes(field.type)) textConfig[field.key] = String(node.config[field.key] ?? '')
  }
  activeConfigKey.value = (nodeType(node.type)?.config_schema || []).find((field) => ['expression', 'template', 'textarea', 'text'].includes(field.type))?.key || ''
}

function syncTextConfig(key: string) { if (selectedNode.value) selectedNode.value.config[key] = textConfig[key] }
function syncNumberConfig(key: string) { if (selectedNode.value) selectedNode.value.config[key] = numberConfig[key] }

function upstreamNodeIDs(nodeId: string) {
  const result = new Set<string>()
  const queue = definition.edges.filter((edge) => edge.to === nodeId).map((edge) => edge.from)
  while (queue.length) {
    const current = queue.shift()!
    if (result.has(current)) continue
    result.add(current)
    queue.push(...definition.edges.filter((edge) => edge.to === current).map((edge) => edge.from))
  }
  return result
}

function insertAvailableField(token: string) {
  if (!selectedNode.value || !activeConfigKey.value) return ElMessage.warning('请先点击要填写的标题、正文或表达式输入框')
  const current = String(selectedNode.value.config[activeConfigKey.value] || '')
  const separator = current && !current.endsWith(' ') && !current.endsWith('\n') ? ' ' : ''
  const next = `${current}${separator}${token}`
  selectedNode.value.config[activeConfigKey.value] = next
  textConfig[activeConfigKey.value] = next
}

function fieldHelp(field: AvailableField) {
  const parts = [field.description, `字段：${field.token}`, field.example !== undefined ? `示例：${String(field.example)}` : '', field.optional ? '可能为空' : '']
  return parts.filter(Boolean).join('；')
}

function renderExample(source: string) {
  const examples = new Map(availableFields.value.map((field) => [field.token.replace(/\s/g, ''), field.sensitive ? 'o***@example.com' : String(field.example ?? `[${field.label}]`)]))
  return source.replace(/\{\{\s*([A-Za-z][A-Za-z0-9_-]*(?:\.[A-Za-z][A-Za-z0-9_-]*)+)\s*\}\}/g, (_match, path) => examples.get(`{{${path}}}`) || `[未知字段：${path}]`)
}

function removeSelectedNode() {
  if (!selectedNode.value) return
  const id = selectedNode.value.id
  definition.nodes.splice(definition.nodes.findIndex((item) => item.id === id), 1)
  definition.edges.splice(0, definition.edges.length, ...definition.edges.filter((item) => item.from !== id && item.to !== id))
  selectedNode.value = null
}

function addEdge() {
  const from = selectedNode.value?.id || definition.nodes[0]?.id || ''
  const to = definition.nodes.find((item) => item.id !== from)?.id || ''
  const edge: AutomationEdge = { id: `edge_${Date.now()}`, from, to, route: routesFor(from)[0] || 'success' }
  definition.edges.push(edge)
}

async function saveDraft(publish: boolean) {
  if (!editingWorkflow.value) return
  saving.value = true
  try {
    await updateAutomationWorkflow(editingWorkflow.value.id, {
      name: editingWorkflow.value.name,
      category: editingWorkflow.value.category,
      description: editingWorkflow.value.description,
      enabled: editingWorkflow.value.enabled,
    })
    // `definition` is a deeply reactive Vue proxy. Browsers cannot
    // structuredClone proxies, so convert it through its JSON wire format
    // before passing it to the API client.
    const definitionPayload = JSON.parse(JSON.stringify(definition)) as AutomationDefinition
    const result = await saveAutomationDraft(editingWorkflow.value.id, definitionPayload)
    validation.value = result.validation
    if (!publish) {
      ElMessage.success(result.validation.valid ? '草稿已保存，校验通过' : '草稿已保存，但仍有校验问题')
      return
    }
    if (!result.validation.valid) return ElMessage.error('流程校验未通过，请按提示修正')
    await publishAutomationWorkflow(editingWorkflow.value.id)
    ElMessage.success('流程已发布，新运行将使用该版本')
    editorVisible.value = false
    await loadWorkflows()
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || error?.message || '保存流程失败')
  } finally {
    saving.value = false
  }
}

async function toggleWorkflow(workflow: AutomationWorkflow) {
  try {
    await updateAutomationWorkflow(workflow.id, { name: workflow.name, category: workflow.category, description: workflow.description, enabled: !workflow.enabled })
    ElMessage.success(workflow.enabled ? '流程已停用' : '流程已启用')
    await loadWorkflows()
  } catch (error: any) { ElMessage.error(error?.response?.data?.error || '更新流程状态失败') }
}

function openRun(workflow: AutomationWorkflow) {
  runTarget.value = workflow
  runInputText.value = '{\n  "job_id": "",\n  "cluster_id": 0\n}'
  runVisible.value = true
}

async function runWorkflow() {
  if (!runTarget.value) return
  let input: Record<string, unknown>
  try { input = JSON.parse(runInputText.value) } catch { return ElMessage.error('运行输入不是有效 JSON') }
  await ElMessageBox.confirm('流程中的通知节点可能会真实发送消息，确认继续？', '确认运行', { type: 'warning' })
  running.value = true
  try {
    const result = await startAutomationRun(runTarget.value.id, input)
    ElMessage.success(`运行 #${result.run.id}：${runStatusText(result.run.status)}`)
    runVisible.value = false
    await openRuns(runTarget.value)
  } catch (error: any) { ElMessage.error(error?.response?.data?.error || '启动流程失败') } finally { running.value = false }
}

async function openRuns(workflow: AutomationWorkflow) {
  runTarget.value = workflow
  runsVisible.value = true
  runDetail.value = null
  runsLoading.value = true
  try { runs.value = (await getAutomationRuns(workflow.id)).items || [] } catch (error: any) { ElMessage.error(error?.response?.data?.error || '加载运行记录失败') } finally { runsLoading.value = false }
}

async function loadRunDetail(run: AutomationRun) {
  try { runDetail.value = await getAutomationRun(run.id) } catch (error: any) { ElMessage.error(error?.response?.data?.error || '加载运行轨迹失败') }
}

async function cancelRun(run: AutomationRun) {
  try {
    await ElMessageBox.confirm(`确认取消运行 #${run.id}？`, '取消运行', { type: 'warning' })
    runDetail.value = await cancelAutomationRun(run.id)
    if (runTarget.value) await openRuns(runTarget.value)
    ElMessage.success('运行已取消')
  } catch (error: any) {
    if (error !== 'cancel' && error !== 'close') ElMessage.error(error?.response?.data?.error || '取消运行失败')
  }
}

async function retryRun(run: AutomationRun) {
  try {
    const result = await retryAutomationRun(run.id)
    ElMessage.success(`已创建重试运行 #${result.run.id}`)
    if (runTarget.value) await openRuns(runTarget.value)
  } catch (error: any) { ElMessage.error(error?.response?.data?.error || '重新运行失败') }
}

function runStatusText(status: string) { return ({ pending: '等待', running: '运行中', waiting: '等待恢复', succeeded: '成功', failed: '失败', skipped: '已忽略', cancelled: '已取消', timed_out: '已超时' } as Record<string, string>)[status] || status }
function runStatusType(status: string): 'success' | 'warning' | 'danger' | 'info' | 'primary' { return status === 'succeeded' ? 'success' : status === 'failed' || status === 'timed_out' ? 'danger' : status === 'waiting' || status === 'running' ? 'warning' : 'info' }
function timeText(value?: string) { return value ? new Date(value).toLocaleString() : '-' }

onMounted(loadWorkflows)
</script>

<style scoped>
.automation-panel { display: grid; gap: 14px; }
.automation-toolbar, .toolbar-actions, .editor-meta, .edge-header { display: flex; gap: 10px; align-items: center; justify-content: space-between; }
.search-input { max-width: 300px; }
.workflow-table { margin-top: 2px; }
.editor-meta { margin-bottom: 12px; }
.editor-meta .el-input { max-width: 300px; }
.workflow-editor { display: grid; grid-template-columns: 190px minmax(420px, 1fr) 320px; min-height: 520px; border: 1px solid var(--el-border-color); border-radius: 8px; overflow: hidden; }
.node-palette, .node-properties { padding: 14px; background: var(--el-fill-color-lighter); overflow: auto; }
.node-palette h3, .node-properties h3, .edge-editor h3, .run-detail h3 { margin: 0 0 12px; }
.palette-node { width: 100%; height: auto; margin: 0 0 8px; padding: 9px 10px; display: flex; justify-content: space-between; }
.palette-node small { color: var(--el-text-color-secondary); }
.flow-canvas { padding: 22px; overflow: auto; background-image: radial-gradient(var(--el-border-color-light) 1px, transparent 1px); background-size: 18px 18px; }
.empty-canvas { min-height: 420px; display: grid; place-items: center; color: var(--el-text-color-secondary); }
.flow-row { display: grid; justify-items: center; }
.flow-node { width: 250px; min-height: 82px; padding: 12px; display: grid; gap: 6px; text-align: left; border: 2px solid var(--el-border-color); border-radius: 9px; background: var(--el-bg-color); cursor: pointer; box-shadow: var(--el-box-shadow-light); }
.flow-node.selected { border-color: var(--el-color-primary); }
.flow-node code, .validation-alert code { color: var(--el-text-color-secondary); }
.flow-links { min-height: 56px; display: grid; align-content: center; justify-items: center; gap: 2px; color: var(--el-color-primary); font-size: 12px; }
.flow-links::before { content: '↓'; font-size: 20px; }
.missing-link { color: var(--el-color-danger); }
.property-title { display: flex; justify-content: space-between; align-items: center; }
.full-width { width: 100%; }
.field-help { color: var(--el-text-color-secondary); }
.available-fields, .template-preview { margin: 10px 0 16px; padding: 10px; border: 1px solid var(--el-border-color); border-radius: 7px; background: var(--el-bg-color); }
.available-fields-title { display: flex; justify-content: space-between; margin-bottom: 8px; }
.available-fields-title span, .field-group-name { color: var(--el-text-color-secondary); font-size: 12px; }
.field-group { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 8px; }
.field-group-name { width: 100%; }
.field-chip { margin: 0; }
.template-preview { display: grid; gap: 8px; }
.preview-subject { padding: 8px; border-radius: 5px; background: var(--el-fill-color-light); font-weight: 600; }
.template-preview pre { margin: 0; padding: 8px; max-height: 180px; overflow: auto; white-space: pre-wrap; background: var(--el-fill-color-light); border-radius: 5px; font-family: inherit; }
.retry-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.edge-editor { margin-top: 14px; }
.edge-header { margin-bottom: 8px; }
.validation-alert, .run-input, .run-detail { margin-top: 14px; }
.draft-status { margin-right: auto; color: var(--el-text-color-secondary); }
.run-detail { padding-top: 14px; border-top: 1px solid var(--el-border-color); }
.run-detail pre { white-space: pre-wrap; color: var(--el-color-danger); }
@media (max-width: 1100px) { .workflow-editor { grid-template-columns: 160px 1fr; } .node-properties { grid-column: 1 / -1; max-height: 360px; } }
</style>
