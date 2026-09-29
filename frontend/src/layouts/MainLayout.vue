<template>
  <el-container class="layout">
    <el-aside width="220px" class="aside">
      <div class="logo">
        <span class="logo-mark">OP</span>
        <span>Ops Platform</span>
      </div>

      <el-menu
        ref="menuRef"
        :default-active="route.path"
        :default-openeds="defaultOpeneds"
        router
        background-color="#111827"
        text-color="#cbd5e1"
        active-text-color="#ffffff"
      >
        <template v-for="item in navigationItems" :key="item.key">
          <el-sub-menu v-if="item.children?.length" :index="item.key">
            <template #title>
              <el-icon><component :is="navigationIcon(item.icon)" /></el-icon>
              <span>{{ item.title }}</span>
            </template>
            <template v-for="child in item.children" :key="child.key">
              <el-sub-menu v-if="child.children?.length" :index="child.key">
                <template #title>
                  <el-icon><component :is="navigationIcon(child.icon)" /></el-icon>
                  <span>{{ child.title }}</span>
                </template>
                <el-menu-item
                  v-for="grandchild in child.children"
                  :key="grandchild.key"
                  :index="grandchild.path || grandchild.key"
                  :disabled="!grandchild.path"
                >
                  <el-icon><component :is="navigationIcon(grandchild.icon)" /></el-icon>
                  <span>{{ grandchild.title }}</span>
                </el-menu-item>
              </el-sub-menu>
              <el-menu-item v-else :index="child.path || child.key" :disabled="!child.path">
                <el-icon><component :is="navigationIcon(child.icon)" /></el-icon>
                <span>{{ child.title }}</span>
              </el-menu-item>
            </template>
          </el-sub-menu>
          <el-menu-item v-else :index="item.path || item.key" :disabled="!item.path">
            <el-icon><component :is="navigationIcon(item.icon)" /></el-icon>
            <span>{{ item.title }}</span>
          </el-menu-item>
        </template>
      </el-menu>
      <div class="sidebar-version" :title="buildInfoTitle">{{ runtimeVersion }}</div>
    </el-aside>

    <el-container class="content-shell">
      <el-header class="header">
        <div class="header-title">运维管理平台</div>
        <div class="user-area">
          <el-badge :value="unreadMessages" :hidden="unreadMessages <= 0" class="message-badge">
            <el-button :icon="Message" size="small" @click="router.push('/messages')">消息</el-button>
          </el-badge>
          <span>{{ authStore.user?.username || 'admin' }}</span>
          <el-button :icon="SwitchButton" size="small" @click="authStore.logout()">退出</el-button>
        </div>
      </el-header>

      <el-main class="main">
        <router-view v-slot="{ Component, route: viewRoute }">
          <keep-alive :max="maxCachedRoutes">
            <component
              :is="Component"
              v-if="isRouteCacheable(viewRoute)"
              :key="routeCacheKey(viewRoute)"
            />
          </keep-alive>
          <component
            :is="Component"
            v-if="!isRouteCacheable(viewRoute)"
            :key="viewRoute.fullPath"
          />
        </router-view>
      </el-main>
    </el-container>
  </el-container>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter, type RouteLocationNormalizedLoaded } from 'vue-router'
import { Bell, Coin, Connection, DataAnalysis, FolderOpened, List, Lock, Message, Monitor, Operation, Share, SwitchButton, Tickets, Timer, TrendCharts, User, Warning } from '@element-plus/icons-vue'
import { getNavigation, type NavigationItem } from '../api/navigation'
import { useAuthStore } from '../stores/auth'
import { getMyMessageSummary } from '../api/messages'
import { getHealth } from '../api/system'

const routeCacheTtlMs = 3 * 60 * 1000
const maxCachedRoutes = 24
const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()
const navigationItems = ref<NavigationItem[]>([])
const unreadMessages = ref(0)
const runtimeVersion = ref('Version unavailable')
const buildInfoTitle = ref('')
const menuRef = ref()
const routeCacheVersions = ref<Record<string, number>>({})
const routeInactiveAt = new Map<string, number>()

const navigationIconMap = {
  Bell,
  Coin,
  Connection,
  DataAnalysis,
  FolderOpened,
  List,
  Lock,
  Message,
  Monitor,
  Operation,
  Share,
  Tickets,
  Timer,
  TrendCharts,
  User,
  Warning,
}

onMounted(() => {
  Promise.all([authStore.fetchMe(), authStore.fetchPermissions()]).then(() => {
    loadNavigation()
    loadMessageSummary()
    loadBuildInfo()
  }).catch(() => {
    authStore.logout()
  })
})

async function loadBuildInfo() {
  try {
    const health = await getHealth()
    if (health.version) runtimeVersion.value = health.version
    const details = [health.git_commit, health.build_time].filter(Boolean)
    if (details.length) buildInfoTitle.value = details.join(' · ')
  } catch {
    runtimeVersion.value = 'Version unavailable'
  }
}

async function loadNavigation() {
  try {
    const response = await getNavigation('admin')
    navigationItems.value = response.items || []
    await nextTick()
    openActiveMenu()
  } catch {
    navigationItems.value = []
  }
}

async function loadMessageSummary() {
  if (!authStore.hasPermission('message_read_self')) return
  try {
    const response = await getMyMessageSummary()
    unreadMessages.value = Number(response.unread || 0)
  } catch {
    unreadMessages.value = 0
  }
}

function navigationIcon(icon?: string) {
  return navigationIconMap[icon as keyof typeof navigationIconMap] || Operation
}

const defaultOpeneds = computed(() => activeMenuParents(route.path, navigationItems.value))

watch(() => route.fullPath, (next, previous) => {
  const now = Date.now()
  if (previous) routeInactiveAt.set(previous, now)
  const inactiveAt = routeInactiveAt.get(next)
  if (inactiveAt && now - inactiveAt > routeCacheTtlMs) {
    routeCacheVersions.value = {
      ...routeCacheVersions.value,
      [next]: (routeCacheVersions.value[next] || 0) + 1,
    }
  }
  nextTick(openActiveMenu)
})

function isRouteCacheable(target: RouteLocationNormalizedLoaded) {
  return target.meta.keepAlive !== false
}

function routeCacheKey(target: RouteLocationNormalizedLoaded) {
  return `${target.fullPath}:${routeCacheVersions.value[target.fullPath] || 0}`
}

function openActiveMenu() {
  for (const key of defaultOpeneds.value) {
    menuRef.value?.open?.(key)
  }
}

function activeMenuParents(path: string, items: NavigationItem[], parents: string[] = []): string[] {
  for (const item of items) {
    const currentParents = item.children?.length ? [...parents, item.key] : parents
    if (item.path === path) return parents
    const matched = item.children?.length ? activeMenuParents(path, item.children, currentParents) : []
    if (matched.length) return matched
  }
  return []
}
</script>

<style scoped>
.layout {
  height: 100vh;
  width: 100%;
  overflow: hidden;
}

.aside {
  height: 100vh;
  flex: 0 0 220px;
  background: var(--ops-sidebar);
  border-right: 1px solid #1f2937;
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.content-shell {
  min-width: 0;
  height: 100vh;
  overflow: hidden;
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
  flex: 0 0 60px;
  background: var(--ops-surface);
  border-bottom: 1px solid var(--ops-border);
  display: flex;
  align-items: center;
  justify-content: space-between;
  height: 60px;
  padding: 0 22px;
}

.header-title {
  min-width: 0;
  color: var(--ops-text);
  font-weight: 700;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.user-area {
  display: flex;
  align-items: center;
  flex: 0 0 auto;
  gap: 12px;
}

.message-badge {
  line-height: 1;
}

.main {
  height: calc(100vh - 60px);
  min-width: 0;
  overflow: auto;
  background: var(--ops-bg);
  padding: 22px;
}

:deep(.el-menu) {
  flex: 1 1 auto;
  min-height: 0;
  height: auto;
  box-sizing: border-box;
  overflow-y: auto;
  overflow-x: hidden;
  border-right: 0;
  padding: 10px;
  scrollbar-width: none;
}

.sidebar-version {
  flex: 0 0 auto;
  padding: 10px 16px 14px;
  color: #64748b;
  font-size: 11px;
  line-height: 16px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  border-top: 1px solid #273244;
}

:deep(.el-menu::-webkit-scrollbar) {
  width: 0;
  height: 0;
}

:deep(.el-menu-item) {
  height: 42px;
  line-height: 42px;
  margin: 4px 0;
  border-radius: 7px;
}

:deep(.el-sub-menu__title) {
  height: 42px;
  line-height: 42px;
  margin: 4px 0;
  border-radius: 7px;
}

:deep(.el-sub-menu .el-menu) {
  height: auto;
  padding: 0;
  overflow: visible;
}

:deep(.el-menu-item span),
:deep(.el-sub-menu__title span) {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

:deep(.el-menu-item.is-active) {
  background: var(--ops-sidebar-active);
}

@media (max-width: 760px) {
  .aside {
    flex-basis: 190px;
    width: 190px !important;
  }

  .header {
    padding: 0 14px;
  }

  .main {
    padding: 14px;
  }

  .user-area > span {
    display: none;
  }
}
</style>
