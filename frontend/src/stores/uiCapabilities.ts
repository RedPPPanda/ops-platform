import { defineStore } from 'pinia'
import { getNavigation, type NavigationResponse } from '../api/navigation'

export const UI_FEATURES = {
  loginNodeGovernance: 'monitoring.login_node_governance',
} as const

const defaultFeatures: Record<string, boolean> = {
  [UI_FEATURES.loginNodeGovernance]: false,
}

let navigationPromise: Promise<NavigationResponse> | undefined

export const useUiCapabilitiesStore = defineStore('uiCapabilities', {
  state: () => ({
    features: { ...defaultFeatures },
    navigation: null as NavigationResponse | null,
  }),

  getters: {
    isFeatureEnabled: (state) => (key: string) => state.features[key] === true,
  },

  actions: {
    async ensureLoaded() {
      if (this.navigation) return this.navigation
      if (!navigationPromise) {
        navigationPromise = getNavigation('admin')
          .then((response) => {
            this.navigation = response
            this.features = { ...defaultFeatures, ...(response.features || {}) }
            return response
          })
          .finally(() => {
            navigationPromise = undefined
          })
      }
      return navigationPromise
    },
  },
})
