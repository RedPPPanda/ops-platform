<template>
  <el-container class="layout">
    <el-aside width="220px" class="aside">
      <div class="logo">Ops Platform</div>

      <el-menu
        :default-active="route.path"
        router
        background-color="#1f2937"
        text-color="#d1d5db"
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
        <el-menu-item index="/datasources">
          <el-icon><Connection /></el-icon>
          <span>数据源</span>
        </el-menu-item>
        <el-menu-item index="/metric-profiles">
          <el-icon><Operation /></el-icon>
          <span>指标配置</span>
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
      </el-menu>
    </el-aside>

    <el-container>
      <el-header class="header">
        <div>运维管理平台</div>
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
import { Coin, Connection, Lock, Monitor, Operation, SwitchButton, Tickets, User } from '@element-plus/icons-vue'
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
}

.logo {
  height: 56px;
  line-height: 56px;
  color: #ffffff;
  text-align: center;
  font-weight: bold;
  border-bottom: 1px solid #374151;
}

.header {
  background: var(--ops-surface);
  border-bottom: 1px solid var(--ops-border);
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.user-area {
  display: flex;
  align-items: center;
  gap: 12px;
}

.main {
  background: var(--ops-bg);
  padding: 20px;
}
</style>
