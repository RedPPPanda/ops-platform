<template>
  <el-container class="layout">
    <el-aside width="220px" class="aside">
      <div class="logo">
        <span class="logo-mark">OP</span>
        <span>Ops Platform</span>
      </div>

      <el-menu
        :default-active="route.path"
        router
        background-color="#111827"
        text-color="#cbd5e1"
        active-text-color="#ffffff"
      >
        <el-menu-item index="/dashboard">
          <el-icon><Monitor /></el-icon>
          <span>仪表盘</span>
        </el-menu-item>
        <el-menu-item index="/assets">
          <el-icon><Monitor /></el-icon>
          <span>资产管理</span>
        </el-menu-item>
        <el-menu-item index="/monitoring">
          <el-icon><DataAnalysis /></el-icon>
          <span>监控</span>
        </el-menu-item>
        <el-menu-item index="/jobs">
          <el-icon><List /></el-icon>
          <span>作业监控</span>
        </el-menu-item>
        <el-menu-item index="/datasources">
          <el-icon><Connection /></el-icon>
          <span>数据源</span>
        </el-menu-item>
        <el-menu-item index="/metric-templates">
          <el-icon><Operation /></el-icon>
          <span>监控模板</span>
        </el-menu-item>
        <el-menu-item index="/platform-variables">
          <el-icon><Share /></el-icon>
          <span>平台变量</span>
        </el-menu-item>
        <el-menu-item index="/alert-rules">
          <el-icon><Bell /></el-icon>
          <span>告警规则</span>
        </el-menu-item>
        <el-menu-item index="/alert-events">
          <el-icon><Warning /></el-icon>
          <span>告警事件</span>
        </el-menu-item>
        <el-menu-item index="/security">
          <el-icon><Lock /></el-icon>
          <span>权限与安全</span>
        </el-menu-item>
        <el-menu-item index="/users">
          <el-icon><User /></el-icon>
          <span>用户</span>
        </el-menu-item>
        <el-menu-item index="/audit">
          <el-icon><Tickets /></el-icon>
          <span>审计日志</span>
        </el-menu-item>
        <el-menu-item index="/cache">
          <el-icon><Coin /></el-icon>
          <span>缓存观测</span>
        </el-menu-item>
        <el-menu-item index="/scheduled-tasks">
          <el-icon><Timer /></el-icon>
          <span>调度任务</span>
        </el-menu-item>
      </el-menu>
    </el-aside>

    <el-container>
      <el-header class="header">
        <div class="header-title">运维管理平台</div>
        <div class="user-area">
          <span>{{ authStore.user?.username || 'admin' }}</span>
          <el-button :icon="SwitchButton" size="small" @click="authStore.logout()">退出</el-button>
        </div>
      </el-header>

      <el-main class="main">
        <router-view />
      </el-main>
    </el-container>
  </el-container>
</template>

<script setup lang="ts">
import { onMounted } from 'vue'
import { useRoute } from 'vue-router'
import { Bell, Coin, Connection, DataAnalysis, List, Lock, Monitor, Operation, Share, SwitchButton, Tickets, Timer, User, Warning } from '@element-plus/icons-vue'
import { useAuthStore } from '../stores/auth'

const route = useRoute()
const authStore = useAuthStore()

onMounted(() => {
  authStore.fetchMe().catch(() => {
    authStore.logout()
  })
})
</script>

<style scoped>
.layout {
  min-height: 100vh;
}

.aside {
  background: var(--ops-sidebar);
  border-right: 1px solid #1f2937;
}

.logo {
  height: 60px;
  padding: 0 16px;
  color: #ffffff;
  display: flex;
  align-items: center;
  gap: 10px;
  font-weight: 700;
  border-bottom: 1px solid #273244;
}

.logo-mark {
  width: 30px;
  height: 30px;
  border-radius: 7px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: #1f6feb;
  color: #ffffff;
  font-size: 12px;
  font-weight: 800;
}

.header {
  background: var(--ops-surface);
  border-bottom: 1px solid var(--ops-border);
  display: flex;
  align-items: center;
  justify-content: space-between;
  height: 60px;
  padding: 0 22px;
}

.header-title {
  color: var(--ops-text);
  font-weight: 700;
}

.user-area {
  display: flex;
  align-items: center;
  gap: 12px;
}

.main {
  background: var(--ops-bg);
  padding: 22px;
}

:deep(.el-menu) {
  border-right: 0;
  padding: 10px;
}

:deep(.el-menu-item) {
  height: 42px;
  margin: 4px 0;
  border-radius: 7px;
}

:deep(.el-menu-item.is-active) {
  background: var(--ops-sidebar-active);
}
</style>
