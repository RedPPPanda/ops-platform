<template>
  <el-dialog v-model="visible" :title="editingPolicy ? '编辑通知策略' : '新建通知策略'" width="min(980px, 96vw)">
    <el-form label-width="110px" class="config-form">
      <div class="form-grid">
        <el-form-item label="名称"><el-input v-model="policyForm.name" /></el-form-item>
        <el-form-item label="标识"><el-input v-model="policyForm.key" :disabled="Boolean(editingPolicy)" /></el-form-item>
        <el-form-item label="启用"><el-switch v-model="policyForm.enabled" /></el-form-item>
        <el-form-item label="优先级"><el-input-number v-model="policyForm.priority" :min="1" :max="10000" class="full-width" /></el-form-item>
        <el-form-item label="重复间隔"><el-input-number v-model="policyForm.repeat_interval_seconds" :min="0" :max="31536000" :step="3600" class="full-width" /></el-form-item>
      </div>

      <section class="policy-section">
        <div class="section-title">匹配条件</div>
        <div class="form-grid">
          <el-form-item label="告警规则">
            <el-select v-model="policyMatchForm.rule_key" multiple filterable clearable collapse-tags class="full-width" placeholder="全部规则">
              <el-option v-for="rule in alertRules" :key="rule.key" :label="ruleLabel(rule)" :value="rule.key" />
            </el-select>
          </el-form-item>
          <el-form-item label="告警级别">
            <el-select v-model="policyMatchForm.severity" multiple clearable collapse-tags class="full-width" placeholder="全部级别">
              <el-option v-for="item in severityOptions" :key="item.value" :label="item.label" :value="item.value" />
            </el-select>
          </el-form-item>
          <el-form-item label="告警状态">
            <el-select v-model="policyMatchForm.status" multiple clearable collapse-tags class="full-width" placeholder="全部状态">
              <el-option v-for="item in eventStatusOptions" :key="item.value" :label="item.label" :value="item.value" />
            </el-select>
          </el-form-item>
          <el-form-item label="集群标识">
            <el-input v-model="policyClusterCodesText" placeholder="多个集群用英文逗号分隔，留空表示全部" />
          </el-form-item>
          <el-form-item label="主机/对象" class="wide">
            <el-input v-model="policyHostnamesText" placeholder="多个对象用英文逗号分隔，留空表示全部；作业告警通常不用填" />
          </el-form-item>
        </div>
      </section>

      <section class="policy-section">
        <div class="section-header">
          <div class="section-title">通知路由</div>
          <el-button size="small" type="primary" @click="addPolicyRoute">添加路由</el-button>
        </div>
        <div v-if="!policyRoutes.length" class="empty-routes">至少添加一条通知路由</div>
        <div v-for="(route, index) in policyRoutes" :key="index" class="route-editor">
          <div class="route-main">
            <el-form-item label="通知通道">
              <el-select v-model="route.channel_key" filterable class="full-width" placeholder="选择通道">
                <el-option v-for="channel in channels" :key="channel.key" :label="channelLabel(channel)" :value="channel.key" />
              </el-select>
            </el-form-item>
            <el-form-item label="通知动作">
              <el-select v-model="route.on" multiple clearable collapse-tags class="full-width" placeholder="默认仅触发时">
                <el-option v-for="item in eventStatusOptions" :key="item.value" :label="item.label" :value="item.value" />
              </el-select>
            </el-form-item>
            <el-form-item label="重复间隔">
              <el-input-number v-model="route.repeat_interval_seconds" :min="0" :max="31536000" :step="3600" class="full-width" />
            </el-form-item>
            <el-button type="danger" size="small" @click="removePolicyRoute(index)">删除</el-button>
          </div>
          <el-form-item label="模板覆盖">
            <el-input v-model="route.template" type="textarea" :rows="2" placeholder="可选；留空使用通道模板" />
          </el-form-item>
          <el-form-item label="上下文覆盖">
            <el-input v-model="route.contextText" type="textarea" :rows="3" placeholder='可选，例如 {"job_id":"event.labels.job_id"}' />
          </el-form-item>
        </div>
      </section>

      <el-form-item label="说明"><el-input v-model="policyForm.description" /></el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="visible = false">取消</el-button>
      <el-button type="primary" :loading="saving" @click="savePolicy">保存</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import type { AlertRuleItem } from '../../api/alertRules'
import type {
  AlertNotificationChannelItem,
  AlertNotificationPolicyItem,
  AlertNotificationPolicyPayload,
} from '../../api/alertNotifications'
import type {
  AlertNotificationOptionItem,
  AlertNotificationPolicyMatchForm,
  AlertNotificationPolicyRouteDraft,
} from '../../modules/alertNotifications/useAlertNotificationPolicyEditor'

const visible = defineModel<boolean>('visible', { required: true })
const policyClusterCodesText = defineModel<string>('policyClusterCodesText', { required: true })
const policyHostnamesText = defineModel<string>('policyHostnamesText', { required: true })

defineProps<{
  addPolicyRoute: () => void
  alertRules: AlertRuleItem[]
  channels: AlertNotificationChannelItem[]
  editingPolicy: AlertNotificationPolicyItem | null
  eventStatusOptions: AlertNotificationOptionItem[]
  policyForm: AlertNotificationPolicyPayload
  policyMatchForm: AlertNotificationPolicyMatchForm
  policyRoutes: AlertNotificationPolicyRouteDraft[]
  removePolicyRoute: (index: number) => void
  ruleLabel: (rule: AlertRuleItem) => string
  savePolicy: () => void
  saving: boolean
  severityOptions: AlertNotificationOptionItem[]
}>()

function channelLabel(channel: AlertNotificationChannelItem) {
  return channel.type === 'sms' ? `${channel.name}（短信服务提供方尚未配置）` : channel.name
}
</script>

<style scoped>
.config-form {
  padding-top: 4px;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 16px;
}

.wide {
  grid-column: 1 / -1;
}

.full-width {
  width: 100%;
}

.policy-section {
  border-top: 1px solid #ebeef5;
  padding-top: 14px;
  margin-top: 8px;
}

.section-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  margin-bottom: 12px;
}

.section-title {
  color: #303133;
  font-size: 14px;
  font-weight: 600;
  line-height: 32px;
}

.route-editor {
  min-width: 0;
  border: 1px solid #ebeef5;
  border-radius: 6px;
  padding: 14px 14px 2px;
  margin-bottom: 12px;
}

.route-main {
  display: grid;
  grid-template-columns: minmax(180px, 1.2fr) minmax(180px, 1.1fr) minmax(150px, 0.8fr) auto;
  gap: 12px;
  align-items: start;
}

.empty-routes {
  color: #909399;
  padding: 12px 0;
}

@media (max-width: 760px) {
  .form-grid {
    grid-template-columns: 1fr;
  }

  .route-main {
    grid-template-columns: 1fr;
  }
}
</style>
