import { createRouter, createWebHistory } from 'vue-router'

const routes = [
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
    path: '/',
    redirect: '/user',
  },
  {
    path: '/admin',
    component: () => import('../layouts/MainLayout.vue'),
    redirect: '/dashboard',
    children: [
      {
        path: '/dashboard',
        component: () => import('../views/Dashboard.vue'),
      },
      {
        path: '/assets',
        component: () => import('../views/Assets.vue'),
      },
      {
        path: '/assets/clusters/:id',
        component: () => import('../views/ClusterDetail.vue'),
      },
      {
        path: '/assets/nodes/:id',
        component: () => import('../views/NodeDetail.vue'),
      },
      {
        path: '/monitoring',
        component: () => import('../views/Monitoring.vue'),
      },
      {
        path: '/jobs',
        component: () => import('../views/Jobs.vue'),
      },
      {
        path: '/datasources',
        component: () => import('../views/DataSources.vue'),
      },
      {
        path: '/metric-templates',
        component: () => import('../views/MetricTemplates.vue'),
      },
      {
        path: '/platform-variables',
        component: () => import('../views/PlatformVariables.vue'),
      },
      {
        path: '/alert-rules',
        component: () => import('../views/AlertRules.vue'),
      },
      {
        path: '/alert-events',
        component: () => import('../views/AlertEvents.vue'),
      },
      {
        path: '/security',
        component: () => import('../views/Security.vue'),
      },
      {
        path: '/users',
        component: () => import('../views/Users.vue'),
      },
      {
        path: '/audit',
        component: () => import('../views/AuditLogs.vue'),
      },
      {
        path: '/cache',
        component: () => import('../views/CacheMonitor.vue'),
      },
      {
        path: '/scheduled-tasks',
        component: () => import('../views/ScheduledTasks.vue'),
      },
    ],
  },
]

const router = createRouter({
  history: createWebHistory(),
  routes,
})

const adminPathPrefixes = ['/admin', '/dashboard', '/assets', '/monitoring', '/jobs', '/datasources', '/metric-templates', '/platform-variables', '/alert-rules', '/alert-events', '/security', '/users', '/audit', '/cache', '/scheduled-tasks']

router.beforeEach((to) => {
  const token = localStorage.getItem('token')
  const portal = localStorage.getItem('portal') === 'admin' ? 'admin' : 'user'
  const isLoginPage = to.path === '/login' || to.path === '/admin/login'
  const isAdminPage = adminPathPrefixes.some((path) => to.path === path || to.path.startsWith(`${path}/`))
  const isUserPage = to.path === '/user'

  if (!isLoginPage && !token) {
    return isAdminPage ? '/admin/login' : '/login'
  }

  if (isLoginPage && token) {
    return portal === 'admin' ? '/dashboard' : '/user'
  }

  if (token && portal === 'user' && isAdminPage) {
    return '/user'
  }

  if (token && portal === 'admin' && isUserPage) {
    return '/dashboard'
  }

  return true
})

export default router
