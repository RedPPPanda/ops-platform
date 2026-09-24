<template>
  <el-dialog v-model="visible" :title="editingChannel ? '编辑通知通道' : '新建通知通道'" width="min(820px, 94vw)">
    <el-form label-width="100px" class="config-form">
      <div class="form-grid">
        <el-form-item label="名称"><el-input v-model="channelForm.name" /></el-form-item>
        <el-form-item label="标识"><el-input v-model="channelForm.key" :disabled="Boolean(editingChannel)" /></el-form-item>
        <el-form-item label="类型">
          <el-select v-model="channelForm.type" class="full-width" @change="onChannelTypeChange">
            <el-option label="Webhook" value="webhook" />
            <el-option label="邮件" value="email" />
            <el-option label="用户邮件" value="user_email" />
            <el-option label="平台内通知" value="platform" />
            <el-option label="短信 / SMS" value="sms" />
          </el-select>
        </el-form-item>
        <el-form-item label="启用"><el-switch v-model="channelForm.enabled" /></el-form-item>
        <template v-if="channelForm.type === 'webhook'">
          <el-form-item label="URL" class="wide"><el-input v-model="channelConfig.url" /></el-form-item>
          <el-form-item label="方法">
            <el-select v-model="channelConfig.method" class="full-width">
              <el-option label="POST" value="POST" />
              <el-option label="PUT" value="PUT" />
            </el-select>
          </el-form-item>
          <el-form-item label="内容类型"><el-input v-model="channelConfig.content_type" /></el-form-item>
        </template>
        <template v-else-if="channelForm.type === 'email'">
          <el-form-item label="SMTP 主机"><el-input v-model="channelConfig.smtp_host" /></el-form-item>
          <el-form-item label="SMTP 端口"><el-input-number v-model="channelConfig.smtp_port" :min="1" :max="65535" class="full-width" /></el-form-item>
          <el-form-item label="安全模式">
            <el-select v-model="channelConfig.security" class="full-width">
              <el-option label="STARTTLS" value="starttls" />
              <el-option label="TLS/SSL" value="tls" />
              <el-option label="无" value="none" />
            </el-select>
          </el-form-item>
          <el-form-item label="用户名"><el-input v-model="channelConfig.username" /></el-form-item>
          <el-form-item label="密码"><el-input v-model="channelConfig.password" type="password" show-password /></el-form-item>
          <el-form-item label="发件人"><el-input v-model="channelConfig.from" /></el-form-item>
          <el-form-item label="收件人" class="wide"><el-input v-model="channelToText" placeholder="多个邮箱用英文逗号分隔" /></el-form-item>
          <el-form-item label="抄送" class="wide"><el-input v-model="channelCcText" placeholder="可选，多个邮箱用英文逗号分隔" /></el-form-item>
          <el-form-item label="邮件主题" class="wide"><el-input v-model="channelConfig.subject" /></el-form-item>
        </template>
        <template v-else-if="channelForm.type === 'user_email'">
          <el-form-item label="SMTP 通道"><el-input v-model="channelConfig.smtp_channel_key" placeholder="例如 ops-email" /></el-form-item>
          <el-form-item label="缺失邮箱">
            <el-select v-model="channelConfig.missing_recipient_action" class="full-width">
              <el-option label="跳过" value="skip" />
              <el-option label="失败" value="fail" />
            </el-select>
          </el-form-item>
          <el-form-item label="兜底通道"><el-input v-model="channelConfig.fallback_channel_key" placeholder="可选，例如 ops-email" /></el-form-item>
          <el-form-item label="遵守偏好"><el-switch v-model="channelConfig.respect_user_preferences" /></el-form-item>
          <el-form-item label="用户字段" class="wide"><el-input v-model="channelUserLabelKeysText" placeholder="例如 user, job_user, owner" /></el-form-item>
          <el-form-item label="重试次数"><el-input-number v-model="channelConfig.retry_attempts" :min="1" :max="5" class="full-width" /></el-form-item>
          <el-form-item label="重试间隔"><el-input-number v-model="channelConfig.retry_delay_seconds" :min="0" :max="60" class="full-width" /></el-form-item>
          <el-form-item label="邮件主题" class="wide"><el-input v-model="channelConfig.subject" /></el-form-item>
        </template>
        <template v-else-if="channelForm.type === 'platform'">
          <el-form-item label="接收对象">
            <el-select v-model="channelConfig.target_type" class="full-width">
              <el-option label="事件所属用户" value="event_user" />
              <el-option label="事件用户 + 固定对象" value="event_and_fixed" />
              <el-option label="固定对象" value="fixed" />
            </el-select>
          </el-form-item>
          <el-form-item label="消息类型"><el-input v-model="channelConfig.category" /></el-form-item>
          <el-form-item label="固定用户" class="wide"><el-input v-model="channelUsernamesText" placeholder="多个用户名用英文逗号分隔" /></el-form-item>
          <el-form-item label="角色" class="wide"><el-input v-model="channelRolesText" placeholder="例如 admin, operator；多个角色用英文逗号分隔" /></el-form-item>
          <el-form-item label="用户标签" class="wide"><el-input v-model="channelUserLabelKeysText" placeholder="从告警 labels 取用户的字段，例如 user, job_user, owner" /></el-form-item>
          <el-form-item label="跳转路径" class="wide"><el-input v-model="channelConfig.action_url" placeholder="/alert-events 或 /jobs/history" /></el-form-item>
        </template>
        <template v-else-if="channelForm.type === 'sms'">
          <el-form-item label="Provider"><el-input v-model="channelConfig.provider" placeholder="短信服务提供方" /></el-form-item>
          <el-form-item label="Endpoint"><el-input v-model="channelConfig.endpoint" placeholder="短信服务接口地址" /></el-form-item>
          <el-form-item label="Access Key"><el-input v-model="channelConfig.access_key" /></el-form-item>
          <el-form-item label="Secret"><el-input v-model="channelConfig.secret" type="password" show-password /></el-form-item>
          <el-form-item label="Template ID"><el-input v-model="channelConfig.template_id" /></el-form-item>
          <el-form-item label="Sign Name"><el-input v-model="channelConfig.sign_name" /></el-form-item>
          <el-form-item label="Recipients" class="wide"><el-input v-model="channelConfig.recipients" placeholder="多个号码用英文逗号分隔" /></el-form-item>
          <el-form-item label="状态" class="wide">
            <el-alert title="短信服务提供方尚未配置，当前状态为“未配置”。" type="info" :closable="false" show-icon />
          </el-form-item>
        </template>
        <el-form-item v-if="channelForm.type !== 'platform'" label="超时秒数"><el-input-number v-model="channelConfig.timeout_seconds" :min="1" :max="60" class="full-width" /></el-form-item>
        <el-form-item v-if="channelForm.type === 'webhook'" label="Headers" class="wide">
          <el-input v-model="channelHeadersText" type="textarea" :rows="4" placeholder='{"Authorization":"Bearer xxx"}' />
        </el-form-item>
      </div>
      <el-form-item label="模板"><el-input v-model="channelConfig.template" type="textarea" :rows="3" /></el-form-item>
      <el-form-item label="上下文">
        <el-input
          v-model="channelContextText"
          type="textarea"
          :rows="5"
          placeholder='{"job_id":"event.labels.job_id","user":"event.labels.user"}'
        />
      </el-form-item>
      <el-form-item label="说明"><el-input v-model="channelForm.description" /></el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="visible = false">取消</el-button>
      <el-button type="primary" :loading="saving" @click="saveChannel">保存</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import type {
  AlertNotificationChannelItem,
  AlertNotificationChannelPayload,
} from '../../api/alertNotifications'
import type { AlertNotificationChannelConfigForm } from '../../modules/alertNotifications/useAlertNotificationChannelEditor'

const visible = defineModel<boolean>('visible', { required: true })
const channelCcText = defineModel<string>('channelCcText', { required: true })
const channelContextText = defineModel<string>('channelContextText', { required: true })
const channelHeadersText = defineModel<string>('channelHeadersText', { required: true })
const channelRolesText = defineModel<string>('channelRolesText', { required: true })
const channelToText = defineModel<string>('channelToText', { required: true })
const channelUserLabelKeysText = defineModel<string>('channelUserLabelKeysText', { required: true })
const channelUsernamesText = defineModel<string>('channelUsernamesText', { required: true })

defineProps<{
  channelConfig: AlertNotificationChannelConfigForm
  channelForm: AlertNotificationChannelPayload
  editingChannel: AlertNotificationChannelItem | null
  onChannelTypeChange: () => void
  saveChannel: () => void
  saving: boolean
}>()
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

@media (max-width: 760px) {
  .form-grid {
    grid-template-columns: 1fr;
  }
}
</style>
