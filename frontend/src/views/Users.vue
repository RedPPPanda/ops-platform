<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">用户</h1>
        <p class="page-subtitle">当前阶段仅提供只读查看</p>
      </div>
      <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
    </div>

    <div class="panel">
      <div class="table-toolbar">
        <strong>用户列表</strong>
        <span class="muted">共 {{ users.length }} 个用户</span>
      </div>
      <div class="panel-body">
        <el-table :data="users" v-loading="loading" border>
          <el-table-column prop="id" label="ID" width="90" />
          <el-table-column prop="username" label="用户名" min-width="140" />
          <el-table-column prop="nickname" label="昵称" min-width="160" />
          <el-table-column prop="role" label="角色" width="120" />
          <el-table-column label="状态" width="120">
            <template #default="{ row }">
              <el-tag :type="row.status === 'active' ? 'success' : 'info'">
                {{ row.status }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="created_at" label="创建时间" min-width="190" />
        </el-table>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { getUsers, type UserItem } from '../api/users'

const loading = ref(false)
const users = ref<UserItem[]>([])

async function loadData() {
  loading.value = true
  try {
    const res = await getUsers()
    users.value = res.items
  } catch (error) {
    ElMessage.error('无法获取用户列表')
  } finally {
    loading.value = false
  }
}

onMounted(loadData)
</script>
