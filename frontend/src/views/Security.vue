<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">权限与安全策略</h1>
        <p class="page-subtitle">角色权限和高风险能力开关</p>
      </div>
      <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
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
              <el-tag :type="row.enabled ? 'success' : 'info'">
                {{ row.enabled ? '启用' : '禁用' }}
              </el-tag>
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
          <el-table-column prop="display_name" label="角色" width="150" />
          <el-table-column prop="name" label="标识" width="130" />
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
        </el-table>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { getRoles, type CapabilityPolicy, type RoleDefinition } from '../api/access'

const loading = ref(false)
const roles = ref<RoleDefinition[]>([])
const capabilities = ref<CapabilityPolicy[]>([])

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

onMounted(loadData)
</script>
