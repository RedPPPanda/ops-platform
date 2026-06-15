<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">权限与安全策略</h1>
        <p class="page-subtitle">角色权限可配置，命令执行能力仍保持禁用</p>
      </div>
      <el-space>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
        <el-button type="primary" @click="openCreate">新建角色</el-button>
      </el-space>
    </div>

    <div class="panel">
      <div class="table-toolbar">
        <strong>能力策略</strong>
        <el-tag type="warning">命令执行禁用</el-tag>
      </div>
      <div class="panel-body">
        <el-table :data="capabilities" v-loading="loading" border>
          <el-table-column prop="name" label="能力" min-width="160" />
          <el-table-column label="状态" width="120">
            <template #default="{ row }">
              <el-tag :type="row.enabled ? 'success' : 'info'">{{ row.enabled ? '启用' : '禁用' }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="reason" label="策略说明" min-width="320" />
        </el-table>
      </div>
    </div>

    <div class="panel">
      <div class="table-toolbar">
        <strong>角色权限</strong>
      </div>
      <div class="panel-body">
        <el-table :data="roles" v-loading="loading" border>
          <el-table-column prop="display_name" label="角色" width="140" />
          <el-table-column prop="name" label="标识" width="130" />
          <el-table-column label="状态" width="100">
            <template #default="{ row }">
              <el-tag :type="row.status === 'active' ? 'success' : 'info'">{{ row.status }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="description" label="说明" min-width="220" />
          <el-table-column label="权限" min-width="320">
            <template #default="{ row }">
              <el-space wrap>
                <el-tag v-for="permission in row.permissions" :key="permission" size="small">
                  {{ permission }}
                </el-tag>
              </el-space>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="160" fixed="right">
            <template #default="{ row }">
              <el-button size="small" :disabled="row.built_in" @click="openEdit(row)">编辑</el-button>
              <el-button size="small" type="danger" :disabled="row.built_in" @click="removeRole(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </div>

    <el-dialog v-model="roleDialogVisible" :title="editingRole ? '编辑角色' : '新建角色'" width="560px">
      <el-form label-width="90px">
        <el-form-item label="标识">
          <el-input v-model="roleForm.name" :disabled="Boolean(editingRole)" />
        </el-form-item>
        <el-form-item label="名称">
          <el-input v-model="roleForm.display_name" />
        </el-form-item>
        <el-form-item label="说明">
          <el-input v-model="roleForm.description" />
        </el-form-item>
        <el-form-item label="状态">
          <el-select v-model="roleForm.status" class="full-width">
            <el-option label="active" value="active" />
            <el-option label="disabled" value="disabled" />
          </el-select>
        </el-form-item>
        <el-form-item label="权限">
          <el-input
            v-model="permissionText"
            type="textarea"
            :rows="6"
            placeholder="每行一个权限，例如 user_read_*"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="roleDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveRole">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import {
  createRole,
  deleteRole,
  getRoles,
  updateRole,
  type CapabilityPolicy,
  type RoleDefinition,
} from '../api/access'

const loading = ref(false)
const saving = ref(false)
const roles = ref<RoleDefinition[]>([])
const capabilities = ref<CapabilityPolicy[]>([])
const roleDialogVisible = ref(false)
const editingRole = ref<RoleDefinition | null>(null)
const permissionText = ref('')

const roleForm = reactive({
  name: '',
  display_name: '',
  description: '',
  status: 'active',
})

async function loadData() {
  loading.value = true
  try {
    const res = await getRoles()
    roles.value = res.items
    capabilities.value = res.capabilities
  } catch (error) {
    ElMessage.error('无法获取权限策略')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editingRole.value = null
  Object.assign(roleForm, { name: '', display_name: '', description: '', status: 'active' })
  permissionText.value = ''
  roleDialogVisible.value = true
}

function openEdit(role: RoleDefinition) {
  editingRole.value = role
  Object.assign(roleForm, {
    name: role.name,
    display_name: role.display_name,
    description: role.description,
    status: role.status,
  })
  permissionText.value = role.permissions.join('\n')
  roleDialogVisible.value = true
}

async function saveRole() {
  const payload = {
    ...roleForm,
    permissions: permissionText.value
      .split('\n')
      .map((item) => item.trim())
      .filter(Boolean),
  }

  saving.value = true
  try {
    if (editingRole.value) {
      await updateRole(editingRole.value.name, payload)
    } else {
      await createRole(payload)
    }
    ElMessage.success('角色已保存')
    roleDialogVisible.value = false
    await loadData()
  } catch (error) {
    ElMessage.error('保存角色失败')
  } finally {
    saving.value = false
  }
}

async function removeRole(role: RoleDefinition) {
  try {
    await ElMessageBox.confirm(`确认删除角色 ${role.display_name}？`, '删除角色', { type: 'warning' })
    await deleteRole(role.name)
    ElMessage.success('角色已删除')
    await loadData()
  } catch (error) {
    if (error !== 'cancel') {
      ElMessage.error('删除角色失败')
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
