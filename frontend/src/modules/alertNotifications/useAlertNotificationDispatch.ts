import { ref } from 'vue'
import { ElMessage } from 'element-plus'
import { dispatchAlertNotifications } from '../../api/alertNotifications'

interface AlertNotificationDispatchOptions {
  loadDeliveries: () => Promise<void>
}

export function useAlertNotificationDispatch(options: AlertNotificationDispatchOptions) {
  const dispatching = ref(false)

  async function dispatchNow() {
    dispatching.value = true
    try {
      const result = await dispatchAlertNotifications()
      ElMessage.success(`分发完成：事件 ${result.events}，匹配 ${result.matched}，发送 ${result.sent}，跳过 ${result.skipped}，失败 ${result.failed}`)
      await options.loadDeliveries()
    } finally {
      dispatching.value = false
    }
  }

  return {
    dispatching,
    dispatchNow,
  }
}
