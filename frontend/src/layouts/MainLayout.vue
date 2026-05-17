<template>
  <el-container class="layout">
    <el-aside width="220px" class="aside">
      <div class="logo">Ops Platform</div>

      <el-menu
        default-active="/dashboard"
        router
        background-color="#1f2937"
        text-color="#d1d5db"
        active-text-color="#ffffff"
      >
        <el-menu-item index="/dashboard">
          <span>仪表盘</span>
        </el-menu-item>
      </el-menu>
    </el-aside>

    <el-container>
      <el-header class="header">
        <div>运维管理平台</div>
        <div class="user-area">
          <span>{{ authStore.user?.username || 'admin' }}</span>
          <el-button size="small" @click="authStore.logout()">退出</el-button>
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
import { useAuthStore } from '../stores/auth'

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
  background: #1f2937;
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
  background: #ffffff;
  border-bottom: 1px solid #e5e7eb;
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
  background: #f3f4f6;
}
</style>
