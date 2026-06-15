import type { Router } from 'vue-router'
import { useAuthStore } from '../stores/auth'
import { adminPathPrefixes, adminRoutePermissions } from './routes'

const adminHomePath = '/monitoring'

export function installRouterGuards(router: Router) {
  router.beforeEach(async (to) => {
    const token = localStorage.getItem('token')
    const portal = localStorage.getItem('portal') === 'admin' ? 'admin' : 'user'
    const mustChangePassword = localStorage.getItem('must_change_password') === 'true'
    const isLoginPage = to.path === '/login' || to.path === '/admin/login'
    const isChangePasswordPage = to.path === '/change-password'
    const isAdminPage = adminPathPrefixes.some((path) => to.path === path || to.path.startsWith(`${path}/`))
    const isUserPage = to.path === '/user'

    if (!isLoginPage && !token) {
      return isAdminPage ? '/admin/login' : '/login'
    }

    if (isLoginPage && token) {
      if (mustChangePassword && !isChangePasswordPage) {
        return '/change-password'
      }
      return portal === 'admin' ? adminHomePath : '/user'
    }

    if (token && mustChangePassword && !isChangePasswordPage) {
      return '/change-password'
    }

    if (token && portal === 'user' && isAdminPage) {
      return '/user'
    }

    if (token && portal === 'admin' && isUserPage) {
      return adminHomePath
    }

    if (token && portal === 'admin' && isAdminPage && !isChangePasswordPage) {
      const authStore = useAuthStore()
      try {
        if (!authStore.user) {
          await authStore.fetchMe()
        }
        if (authStore.permissions.length === 0) {
          await authStore.fetchPermissions()
        }
      } catch {
        authStore.logout()
        return false
      }

      const permissions = to.meta.permissions as string[] | undefined
      if (permissions?.length && !authStore.hasAnyPermission(permissions)) {
        const fallback = firstAllowedAdminPath(authStore)
        return fallback || '/admin/login'
      }
    }

    if (token && isChangePasswordPage && !mustChangePassword) {
      return portal === 'admin' ? adminHomePath : '/user'
    }

    return true
  })
}

function firstAllowedAdminPath(authStore: ReturnType<typeof useAuthStore>) {
  const route = adminRoutePermissions.find((item) => authStore.hasAnyPermission(item.permissions))
  return route?.path || ''
}
