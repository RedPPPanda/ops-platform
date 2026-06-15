<template>
  <div class="login-page">
    <el-card class="login-card">
      <h2>Ops Platform</h2>
      <p class="subtitle">请先修改初始密码</p>

      <el-form :model="form" @keyup.enter="handleSubmit">
        <el-form-item>
          <el-input
            v-model="form.password"
            :placeholder="passwordPolicyText"
            type="password"
            size="large"
            show-password
            clearable
          />
        </el-form-item>

        <el-form-item>
          <el-input
            v-model="form.confirmPassword"
            placeholder="确认新密码"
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
          @click="handleSubmit"
        >
          保存
        </el-button>
      </el-form>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { changePassword } from '../api/auth'
import { passwordPolicyText, validatePasswordPolicy } from '../utils/passwordPolicy'

const router = useRouter()
const loading = ref(false)
const form = reactive({
  password: '',
  confirmPassword: '',
})

async function handleSubmit() {
  if (!form.password || !form.confirmPassword) {
    ElMessage.warning('请输入新密码并确认')
    return
  }
  if (form.password !== form.confirmPassword) {
    ElMessage.warning('两次密码不一致')
    return
  }
  const passwordError = validatePasswordPolicy(form.password)
  if (passwordError) {
    ElMessage.warning(passwordError)
    return
  }
  loading.value = true
  try {
    await changePassword({ password: form.password })
    localStorage.setItem('must_change_password', 'false')
    ElMessage.success('密码已更新')
    const portal = localStorage.getItem('portal') === 'admin' ? 'admin' : 'user'
    router.push(portal === 'admin' ? '/monitoring' : '/user')
  } catch (error) {
    const value = error as { response?: { data?: { error?: string } } }
    ElMessage.error(value.response?.data?.error || '修改密码失败')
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
