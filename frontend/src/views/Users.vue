<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">用户</h1>
        <p class="page-subtitle">管理员侧用户管理，用户侧仍以只读查询为主</p>
      </div>
      <el-space>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
        <el-button type="primary" @click="openCreate">新建用户</el-button>
      </el-space>
    </div>

    <div class="panel">
      <div class="table-toolbar">
        <strong>用户列表</strong>
        <span class="muted">共 {{ users.length }} 个用户</span>
      </div>
      <div class="panel-body">
        <el-table :data="users" v-loading="loading" border>
          <el-table-column prop="id" label="ID" width="80" />
          <el-table-column prop="username" label="用户名" min-width="140" />
          <el-table-column prop="nickname" label="昵称" min-width="150" />
          <el-table-column prop="role" label="角色" width="120" />
          <el-table-column label="状态" width="110">
            <template #default="{ row }">
              <el-tag :type="row.status === 'active' ? 'success' : 'info'">{{ row.status }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="created_at" label="创建时间" min-width="190" />
          <el-table-column label="操作" width="270" fixed="right">
            <template #default="{ row }">
              <el-button size="small" @click="openEdit(row)">编辑</el-button>
              <el-button size="small" @click="openReset(row)">重置密码</el-button>
              <el-button size="small" type="danger" @click="removeUser(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </div>

    <el-dialog v-model="userDialogVisible" :title="editingUser ? '编辑用户' : '新建用户'" width="460px">
      <el-form label-width="90px">
        <el-form-item label="用户名">
          <el-input v-model="userForm.username" :disabled="Boolean(editingUser)" />
        </el-form-item>
        <el-form-item v-if="!editingUser" label="密码">
          <el-input v-model="userForm.password" type="password" show-password :placeholder="passwordPolicyText" />
        </el-form-item>
        <el-form-item label="昵称">
          <el-input v-model="userForm.nickname" />
        </el-form-item>
        <el-form-item label="角色">
          <el-select v-model="userForm.role" class="full-width">
            <el-option v-for="role in roles" :key="role.name" :label="role.display_name" :value="role.name" />
          </el-select>
        </el-form-item>
        <el-form-item label="状态">
          <el-select v-model="userForm.status" class="full-width">
            <el-option label="active" value="active" />
            <el-option label="disabled" value="disabled" />
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="userDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveUser">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="passwordDialogVisible" title="重置密码" width="420px">
      <el-form label-width="90px">
        <el-form-item label="新密码">
          <el-input v-model="newPassword" type="password" show-password :placeholder="passwordPolicyText" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="passwordDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="savePassword">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { getRoles, type RoleDefinition } from '../api/access'
import {
  createUser,
  deleteUser,
  getUsers,
  resetUserPassword,
  updateUser,
  type UserItem,
} from '../api/users'
import { passwordPolicyText, validatePasswordPolicy } from '../utils/passwordPolicy'

const loading = ref(false)
const saving = ref(false)
const users = ref<UserItem[]>([])
const roles = ref<RoleDefinition[]>([])
const userDialogVisible = ref(false)
const passwordDialogVisible = ref(false)
const editingUser = ref<UserItem | null>(null)
const passwordUser = ref<UserItem | null>(null)
const newPassword = ref('')

const userForm = reactive({
  username: '',
  password: '',
  nickname: '',
  role: 'user',
  status: 'active',
})

async function loadData() {
  loading.value = true
  try {
    const [userRes, roleRes] = await Promise.all([getUsers(), getRoles()])
    users.value = userRes.items
    roles.value = roleRes.items.filter((role) => role.status === 'active')
  } catch (error) {
    ElMessage.error('无法获取用户列表')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editingUser.value = null
  Object.assign(userForm, {
    username: '',
    password: '',
    nickname: '',
    role: 'user',
    status: 'active',
  })
  userDialogVisible.value = true
}

function openEdit(user: UserItem) {
  editingUser.value = user
  Object.assign(userForm, {
    username: user.username,
    password: '',
    nickname: user.nickname || '',
    role: user.role,
    status: user.status || 'active',
  })
  userDialogVisible.value = true
}

async function saveUser() {
  if (!editingUser.value) {
    const passwordError = validatePasswordPolicy(userForm.password)
    if (passwordError) {
      ElMessage.warning(passwordError)
      return
    }
  }

  saving.value = true
  try {
    if (editingUser.value) {
      await updateUser(editingUser.value.id, {
        nickname: userForm.nickname,
        role: userForm.role,
        status: userForm.status,
      })
    } else {
      await createUser({ ...userForm })
    }
    ElMessage.success('用户已保存')
    userDialogVisible.value = false
    await loadData()
  } catch (error) {
    ElMessage.error('保存用户失败')
  } finally {
    saving.value = false
  }
}

function openReset(user: UserItem) {
  passwordUser.value = user
  newPassword.value = ''
  passwordDialogVisible.value = true
}

async function savePassword() {
  if (!passwordUser.value) return

  const passwordError = validatePasswordPolicy(newPassword.value)
  if (passwordError) {
    ElMessage.warning(passwordError)
    return
  }

  saving.value = true
  try {
    await resetUserPassword(passwordUser.value.id, newPassword.value)
    ElMessage.success('密码已重置')
    passwordDialogVisible.value = false
  } catch (error) {
    ElMessage.error('重置密码失败')
  } finally {
    saving.value = false
  }
}

async function removeUser(user: UserItem) {
  try {
    await ElMessageBox.confirm(`确认删除用户 ${user.username}？`, '删除用户', { type: 'warning' })
    await deleteUser(user.id)
    ElMessage.success('用户已删除')
    await loadData()
  } catch (error) {
    if (error !== 'cancel') {
      ElMessage.error('删除用户失败')
    }
  }
}

onMounted(loadData)
</script>

<style scoped>
.full-width {
  width: 100%;
}
</style>
