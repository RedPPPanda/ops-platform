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
    path: '/',
    component: () => import('../layouts/MainLayout.vue'),
    redirect: '/dashboard',
    children: [
      {
        path: 'dashboard',
        component: () => import('../views/Dashboard.vue'),
      },
      {
        path: 'assets',
        component: () => import('../views/Assets.vue'),
      },
      {
        path: 'security',
        component: () => import('../views/Security.vue'),
      },
      {
        path: 'users',
        component: () => import('../views/Users.vue'),
      },
      {
        path: 'audit',
        component: () => import('../views/AuditLogs.vue'),
      },
    ],
  },
]

const router = createRouter({
  history: createWebHistory(),
  routes,
})

router.beforeEach((to) => {
  const token = localStorage.getItem('token')

  if (!to.path.endsWith('/login') && !token) {
    return '/login'
  }

  if (to.path.endsWith('/login') && token) {
    return '/dashboard'
  }

  return true
})

export default router
