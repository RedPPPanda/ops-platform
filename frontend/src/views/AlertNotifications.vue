<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">告警通知配置</h1>
        <p class="page-subtitle">配置告警事件如何匹配通知策略、路由到外部通道，并查看每次投递结果</p>
      </div>
      <el-space>
        <el-button :icon="Refresh" :loading="loading" @click="loadAll">刷新</el-button>
        <el-button type="primary" :icon="Position" :loading="dispatching" @click="dispatchNow">手动分发</el-button>
      </el-space>
    </div>

    <section class="panel">
      <el-tabs v-model="activeTab" class="notification-tabs">
        <el-tab-pane label="通知通道" name="channels">
          <AlertNotificationChannelList
            v-model:channel-keyword="channelKeyword"
            :channel-target-text="channelTargetText"
            :filtered-channels="filteredChannels"
            :loading="loading"
            :open-create-channel="openCreateChannel"
            :open-edit-channel="openEditChannel"
            :remove-channel="removeChannel"
            :test-channel="testChannel"
            :testing-channel-id="testingChannelId"
          />
        </el-tab-pane>

        <el-tab-pane label="通知策略" name="policies">
          <AlertNotificationPolicyList
            v-model:policy-keyword="policyKeyword"
            :filtered-policies="filteredPolicies"
            :loading="loading"
            :open-create-policy="openCreatePolicy"
            :open-edit-policy="openEditPolicy"
            :policy-match-summary="policyMatchSummary"
            :remove-policy="removePolicy"
            :route-summary="routeSummary"
          />
        </el-tab-pane>

        <el-tab-pane label="用户邮箱" name="user-emails">
          <UserEmailMappingList />
        </el-tab-pane>

        <el-tab-pane label="自动化流程" name="automation">
          <AutomationWorkflowPanel :channels="channels" />
        </el-tab-pane>

        <el-tab-pane label="投递记录" name="deliveries">
          <AlertNotificationDeliveryList
            v-model:delivery-channel-key="deliveryChannelKey"
            v-model:delivery-event-status="deliveryEventStatus"
            v-model:delivery-page="deliveryPage"
            v-model:delivery-policy-key="deliveryPolicyKey"
            v-model:delivery-status="deliveryStatus"
            :channels="channels"
            :deliveries="deliveries"
            :deliveries-loading="deliveriesLoading"
            :delivery-page-size="deliveryPageSize"
            :delivery-status-text="deliveryStatusText"
            :delivery-status-type="deliveryStatusType"
            :delivery-total="deliveryTotal"
            :load-deliveries="loadDeliveries"
            :policies="policies"
            :time-text="timeText"
          />
        </el-tab-pane>
      </el-tabs>
    </section>

    <AlertNotificationChannelDialog
      v-model:visible="channelDialogVisible"
      v-model:channel-cc-text="channelCcText"
      v-model:channel-context-text="channelContextText"
      v-model:channel-headers-text="channelHeadersText"
      v-model:channel-roles-text="channelRolesText"
      v-model:channel-to-text="channelToText"
      v-model:channel-user-label-keys-text="channelUserLabelKeysText"
      v-model:channel-usernames-text="channelUsernamesText"
      :channel-config="channelConfig"
      :channel-form="channelForm"
      :editing-channel="editingChannel"
      :on-channel-type-change="onChannelTypeChange"
      :save-channel="saveChannel"
      :saving="savingChannel"
    />

    <AlertNotificationPolicyDialog
      v-model:visible="policyDialogVisible"
      v-model:policy-cluster-codes-text="policyClusterCodesText"
      v-model:policy-hostnames-text="policyHostnamesText"
      :add-policy-route="addPolicyRoute"
      :alert-rules="alertRules"
      :channels="channels"
      :editing-policy="editingPolicy"
      :event-status-options="eventStatusOptions"
      :policy-form="policyForm"
      :policy-match-form="policyMatchForm"
      :policy-routes="policyRoutes"
      :remove-policy-route="removePolicyRoute"
      :rule-label="ruleLabel"
      :save-policy="savePolicy"
      :saving="savingPolicy"
      :severity-options="severityOptions"
    />
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { Position, Refresh } from '@element-plus/icons-vue'
import AlertNotificationChannelDialog from '../components/alertNotifications/AlertNotificationChannelDialog.vue'
import AlertNotificationChannelList from '../components/alertNotifications/AlertNotificationChannelList.vue'
import AlertNotificationDeliveryList from '../components/alertNotifications/AlertNotificationDeliveryList.vue'
import AlertNotificationPolicyDialog from '../components/alertNotifications/AlertNotificationPolicyDialog.vue'
import AlertNotificationPolicyList from '../components/alertNotifications/AlertNotificationPolicyList.vue'
import UserEmailMappingList from '../components/alertNotifications/UserEmailMappingList.vue'
import AutomationWorkflowPanel from '../components/alertNotifications/AutomationWorkflowPanel.vue'
import {
  deliveryStatusText,
  deliveryStatusType,
  timeText,
} from '../modules/alertNotifications/display'
import { useAlertNotificationChannelEditor } from '../modules/alertNotifications/useAlertNotificationChannelEditor'
import { useAlertNotificationData } from '../modules/alertNotifications/useAlertNotificationData'
import { useAlertNotificationDispatch } from '../modules/alertNotifications/useAlertNotificationDispatch'
import { useAlertNotificationPolicyEditor } from '../modules/alertNotifications/useAlertNotificationPolicyEditor'

const activeTab = ref('channels')
const {
  alertRules,
  channelKeyword,
  channels,
  deliveries,
  deliveriesLoading,
  deliveryChannelKey,
  deliveryEventStatus,
  deliveryPage,
  deliveryPageSize,
  deliveryPolicyKey,
  deliveryStatus,
  deliveryTotal,
  filteredChannels,
  filteredPolicies,
  loadAll,
  loadDeliveries,
  loading,
  policies,
  policyKeyword,
} = useAlertNotificationData()

const {
  channelCcText,
  channelConfig,
  channelContextText,
  channelDialogVisible,
  channelForm,
  channelHeadersText,
  channelRolesText,
  channelTargetText,
  channelToText,
  channelUserLabelKeysText,
  channelUsernamesText,
  editingChannel,
  onChannelTypeChange,
  openCreateChannel,
  openEditChannel,
  removeChannel,
  saveChannel,
  savingChannel,
  testChannel,
  testingChannelId,
} = useAlertNotificationChannelEditor({ deliveryPage, loadAll, loadDeliveries })

const {
  addPolicyRoute,
  editingPolicy,
  eventStatusOptions,
  openCreatePolicy,
  openEditPolicy,
  policyClusterCodesText,
  policyDialogVisible,
  policyForm,
  policyHostnamesText,
  policyMatchForm,
  policyMatchSummary,
  policyRoutes,
  removePolicy,
  removePolicyRoute,
  routeSummary,
  ruleLabel,
  savePolicy,
  savingPolicy,
  severityOptions,
} = useAlertNotificationPolicyEditor({ alertRules, channels, loadAll })

const { dispatching, dispatchNow } = useAlertNotificationDispatch({ loadDeliveries })

onMounted(loadAll)
</script>

<style scoped>
.notification-tabs {
  padding: 0 16px 16px;
}
</style>
