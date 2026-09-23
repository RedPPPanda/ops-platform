import type { RouteRecordRaw } from 'vue-router'

export interface AdminRoutePermission {
  path: string
  permissions: string[]
}

const adminChildRoutes: RouteRecordRaw[] = [
  {
    path: '/asset-management',
    component: () => import('../views/Assets.vue'),
    meta: { permissions: ['asset_read_cluster', 'asset_read_node'] },
  },
  {
    path: '/asset-management/clusters/:id',
    component: () => import('../views/ClusterDetail.vue'),
    meta: { permissions: ['asset_read_cluster'] },
  },
  {
    path: '/asset-management/nodes/:id',
    component: () => import('../views/NodeDetail.vue'),
    meta: { permissions: ['asset_read_node'] },
  },
  {
    path: '/monitoring',
    component: () => import('../views/Monitoring.vue'),
    meta: { permissions: ['asset_read_cluster', 'monitoring_read_query'] },
  },
  {
    path: '/storage-monitoring',
    name: 'StorageMonitoring',
    component: () => import('../views/StorageMonitoring.vue'),
    meta: { permissions: ['asset_read_cluster', 'monitoring_read_query'], keepAlive: true },
  },
  {
    path: '/login-node-governance',
	redirect: { path: '/monitoring', query: { view: 'login-node-governance' } },
  },
  {
    path: '/analysis',
    component: () => import('../views/Analysis.vue'),
    meta: { permissions: ['analysis_read_dashboard', 'analysis_read_template'] },
  },
  {
    path: '/jobs',
    component: () => import('../views/Jobs.vue'),
    meta: { permissions: ['job_read_metrics'] },
  },
  {
    path: '/jobs/history',
    component: () => import('../views/JobHistory.vue'),
    meta: { permissions: ['job_read_archive_current', 'job_read_archive_history'] },
  },
  {
    path: '/datasources',
    component: () => import('../views/DataSources.vue'),
    meta: { permissions: ['datasource_read_list'] },
  },
  {
    path: '/metric-templates',
    component: () => import('../views/MetricTemplates.vue'),
    meta: { permissions: ['metric_profile_read_list'] },
  },
  {
    path: '/platform-variables',
    component: () => import('../views/PlatformVariables.vue'),
    meta: { permissions: ['platform_variable_read_list'] },
  },
  {
    path: '/monitor-definitions',
    component: () => import('../views/MonitorDefinitions.vue'),
    meta: { permissions: ['platform_variable_read_list'] },
  },
  {
    path: '/alert-rules',
    component: () => import('../views/AlertRules.vue'),
    meta: { permissions: ['alert_rule_read_list'] },
  },
  {
    path: '/alert-events',
    component: () => import('../views/AlertEvents.vue'),
    meta: { permissions: ['alert_event_read_list'] },
  },
  {
    path: '/alert-notifications',
    component: () => import('../views/AlertNotifications.vue'),
    meta: {
      permissions: [
        'alert_notification_read_channel',
        'alert_notification_read_policy',
        'alert_notification_read_delivery',
      ],
    },
  },
  {
    path: '/messages',
    component: () => import('../views/MessageCenter.vue'),
    meta: { permissions: ['message_read_self'] },
  },
  {
    path: '/user-login-audit',
    component: () => import('../views/UserLoginAudit.vue'),
    meta: { permissions: ['user_login_audit_read'] },
  },
  {
    path: '/security',
    component: () => import('../views/Security.vue'),
    meta: { permissions: ['role_read_list'] },
  },
  {
    path: '/users',
    component: () => import('../views/Users.vue'),
    meta: { permissions: ['user_read_list'] },
  },
  {
    path: '/audit',
    component: () => import('../views/AuditLogs.vue'),
    meta: { permissions: ['audit_read_log'] },
  },
  {
    path: '/cache',
    component: () => import('../views/CacheMonitor.vue'),
    meta: { permissions: ['system_read_cache'] },
  },
  {
    path: '/config-projections',
    component: () => import('../views/ConfigProjections.vue'),
    meta: { permissions: ['system_config_read_diagnostics'] },
  },
  {
    path: '/scheduled-tasks',
    component: () => import('../views/ScheduledTasks.vue'),
    meta: { permissions: ['system_task_read'] },
  },
  {
    path: '/extensions',
    component: () => import('../views/Extensions.vue'),
    meta: { permissions: ['system_task_read'] },
  },
  {
    path: '/extensions/:extensionKey',
    component: () => import('../views/ExtensionDetail.vue'),
    meta: { permissions: ['system_task_read'] },
  },
  {
    path: '/data-storage',
    component: () => import('../views/DataStorage.vue'),
    meta: { permissions: ['system_read_cache'] },
  },
]

export const adminPathPrefixes = [
  '/admin',
  ...new Set(adminChildRoutes.map((route) => `/${route.path.split('/').filter(Boolean)[0]}`)),
]

export const routes: RouteRecordRaw[] = [
  {
    path: '/login',
    component: () => import('../views/Login.vue'),
  },
  {
    path: '/admin/login',
    component: () => import('../views/Login.vue'),
  },
  {
    path: '/user',
    component: () => import('../views/UserHome.vue'),
  },
  {
    path: '/change-password',
    component: () => import('../views/ChangePassword.vue'),
  },
  {
    path: '/',
    redirect: '/user',
  },
  {
    path: '/admin',
    component: () => import('../layouts/MainLayout.vue'),
    redirect: '/monitoring',
    children: adminChildRoutes,
  },
]

export const adminRoutePermissions: AdminRoutePermission[] = adminChildRoutes
  .filter((route) => !route.path.includes(':') && Array.isArray(route.meta?.permissions))
  .map((route) => ({
    path: route.path,
    permissions: route.meta?.permissions as string[],
  }))
