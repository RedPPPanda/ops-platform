<template>
  <div class="user-shell">
    <header class="user-header">
      <div class="brand">Ops Platform</div>
      <div class="user-actions">
        <span>{{ displayName }}</span>
        <el-button :icon="SwitchButton" size="small" @click="authStore.logout()">退出</el-button>
      </div>
    </header>

    <main class="user-main">
      <section class="page-header">
        <div>
          <h1 class="page-title">用户中心</h1>
          <p class="page-subtitle">账号信息与查询入口</p>
        </div>
      </section>

      <section class="user-grid">
        <div class="panel">
          <div class="panel-title">当前账号</div>
          <dl class="info-list">
            <div>
              <dt>用户名</dt>
              <dd>{{ authStore.user?.username || '-' }}</dd>
            </div>
            <div>
              <dt>角色</dt>
              <dd>{{ authStore.user?.role || '-' }}</dd>
            </div>
            <div>
              <dt>状态</dt>
              <dd>{{ authStore.user?.status || '-' }}</dd>
            </div>
          </dl>
        </div>

        <div class="panel">
          <div class="panel-title">可用查询</div>
          <div class="query-list">
            <button class="query-item" type="button" disabled>
              <span>资源查询</span>
              <span>未启用</span>
            </button>
            <button class="query-item" type="button" disabled>
              <span>作业查询</span>
              <span>未启用</span>
            </button>
          </div>
        </div>
      </section>
    </main>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { SwitchButton } from '@element-plus/icons-vue'
import { useAuthStore } from '../stores/auth'

const authStore = useAuthStore()
const displayName = computed(() => authStore.user?.nickname || authStore.user?.username || '用户')

onMounted(() => {
  authStore.fetchMe().catch(() => {
    authStore.logout()
  })
})
</script>

<style scoped>
.user-shell {
  min-height: 100vh;
  background: var(--ops-bg);
}

.user-header {
  height: 56px;
  padding: 0 24px;
  background: var(--ops-surface);
  border-bottom: 1px solid var(--ops-border);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
}

.brand {
  color: var(--ops-text);
  font-weight: 700;
}

.user-actions {
  display: flex;
  align-items: center;
  gap: 12px;
  color: var(--ops-text-muted);
  font-size: 14px;
}

.user-main {
  width: min(960px, calc(100% - 32px));
  margin: 0 auto;
  padding: 24px 0;
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.user-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 16px;
}

.panel {
  padding: 16px;
}

.panel-title {
  color: var(--ops-text);
  font-size: 15px;
  font-weight: 650;
  margin-bottom: 14px;
}

.info-list {
  margin: 0;
  display: grid;
  gap: 12px;
}

.info-list div {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
}

.info-list dt {
  color: var(--ops-text-muted);
  font-size: 13px;
}

.info-list dd {
  margin: 0;
  color: var(--ops-text);
  font-size: 14px;
  font-weight: 600;
}

.query-list {
  display: grid;
  gap: 10px;
}

.query-item {
  height: 44px;
  padding: 0 12px;
  border: 1px solid var(--ops-border);
  border-radius: 6px;
  background: var(--ops-surface-muted);
  color: var(--ops-text-muted);
  display: flex;
  align-items: center;
  justify-content: space-between;
  font: inherit;
}

@media (max-width: 720px) {
  .user-header {
    padding: 0 16px;
  }

  .user-grid {
    grid-template-columns: 1fr;
  }
}
</style>
