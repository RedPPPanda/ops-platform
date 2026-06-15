import { computed, ref, watch } from 'vue'
import { getAlertRules, type AlertRuleItem } from '../../api/alertRules'
import {
  getAlertNotificationChannels,
  getAlertNotificationDeliveries,
  getAlertNotificationPolicies,
  type AlertNotificationChannelItem,
  type AlertNotificationDeliveryItem,
  type AlertNotificationPolicyItem,
} from '../../api/alertNotifications'

export function useAlertNotificationData() {
  const loading = ref(false)
  const deliveriesLoading = ref(false)
  const channels = ref<AlertNotificationChannelItem[]>([])
  const policies = ref<AlertNotificationPolicyItem[]>([])
  const deliveries = ref<AlertNotificationDeliveryItem[]>([])
  const alertRules = ref<AlertRuleItem[]>([])
  const channelKeyword = ref('')
  const policyKeyword = ref('')
  const deliveryStatus = ref('')
  const deliveryEventStatus = ref('')
  const deliveryPolicyKey = ref('')
  const deliveryChannelKey = ref('')
  const deliveryPage = ref(1)
  const deliveryPageSize = 20
  const deliveryTotal = ref(0)

  const filteredChannels = computed(() => {
    const keyword = channelKeyword.value.trim().toLowerCase()
    if (!keyword) return channels.value
    return channels.value.filter((item) => `${item.name} ${item.key}`.toLowerCase().includes(keyword))
  })

  const filteredPolicies = computed(() => {
    const keyword = policyKeyword.value.trim().toLowerCase()
    if (!keyword) return policies.value
    return policies.value.filter((item) => `${item.name} ${item.key}`.toLowerCase().includes(keyword))
  })

  async function loadAll() {
    loading.value = true
    try {
      const [channelRes, policyRes, ruleRes] = await Promise.all([
        getAlertNotificationChannels(),
        getAlertNotificationPolicies(),
        getAlertRules({ page: 1, page_size: 100 }),
      ])
      channels.value = channelRes.items || []
      policies.value = policyRes.items || []
      alertRules.value = ruleRes.items || []
    } finally {
      loading.value = false
    }
    await loadDeliveries()
  }

  async function loadDeliveries() {
    deliveriesLoading.value = true
    try {
      const res = await getAlertNotificationDeliveries({
        page: deliveryPage.value,
        page_size: deliveryPageSize,
        status: deliveryStatus.value || undefined,
        event_status: deliveryEventStatus.value || undefined,
        policy_key: deliveryPolicyKey.value || undefined,
        channel_key: deliveryChannelKey.value || undefined,
      })
      deliveries.value = res.items || []
      deliveryTotal.value = res.total || 0
    } finally {
      deliveriesLoading.value = false
    }
  }

  watch([deliveryStatus, deliveryEventStatus, deliveryPolicyKey, deliveryChannelKey], () => {
    deliveryPage.value = 1
    loadDeliveries()
  })

  return {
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
  }
}
