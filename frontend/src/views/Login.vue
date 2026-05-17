<template>
  <div class="login-page">
    <el-card class="login-card">
      <h2>Ops Platform</h2>
      <p class="subtitle">运维管理平台登录</p>

      <el-form :model="form" @keyup.enter="handleLogin">
        <el-form-item>
          <el-input
            v-model="form.username"
            placeholder="用户名"
            size="large"
            clearable
          />
        </el-form-item>

        <el-form-item>
          <el-input
            v-model="form.password"
            placeholder="密码"
            type="password"
            size="large"
            show-password
            clearable
          />
        </el-form-item>

        <el-button
          type="primary"
          size="large"
          class="login-button"
          :loading="loading"
          @click="handleLogin"
        >
          登录
        </el-button>
      </el-form>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { useAuthStore } from '../stores/auth'

const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()

const loading = ref(false)
const portal = computed<'admin' | 'user'>(() => (route.path.startsWith('/admin') ? 'admin' : 'user'))

const form = reactive({
  username: '',
  password: '',
})

async function handleLogin() {
  if (!form.username || !form.password) {
    ElMessage.warning('请输入用户名和密码')
    return
  }

  loading.value = true

  try {
    await authStore.loginAction(form.username, form.password, portal.value)
    ElMessage.success('登录成功')
    router.push(portal.value === 'admin' ? '/dashboard' : '/user')
  } catch (error) {
    ElMessage.error(portal.value === 'admin' ? '账号无管理员入口权限或密码错误' : '账号无用户入口权限或密码错误')
  } finally {
    loading.value = false
  }
}
</script>

<style scoped>
.login-page {
  min-height: 100vh;
  background: #f2f3f5;
  display: flex;
  align-items: center;
  justify-content: center;
}

.login-card {
  width: 380px;
}

.login-card h2 {
  margin: 0;
  text-align: center;
}

.subtitle {
  text-align: center;
  color: #909399;
  margin: 8px 0 24px;
}

.login-button {
  width: 100%;
}
</style>
