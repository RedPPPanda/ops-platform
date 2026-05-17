<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">审计日志</h1>
        <p class="page-subtitle">登录、权限查询和只读操作会写入审计记录</p>
      </div>
      <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
    </div>

    <div class="panel">
      <div class="table-toolbar">
        <strong>日志列表</strong>
        <span class="muted">共 {{ total }} 条</span>
      </div>
      <div class="panel-body">
        <el-table :data="logs" v-loading="loading" border>
          <el-table-column prop="created_at" label="时间" min-width="190" />
          <el-table-column prop="username" label="用户" width="130" />
          <el-table-column prop="action" label="动作" min-width="150" />
          <el-table-column prop="resource" label="资源" width="110" />
          <el-table-column prop="method" label="方法" width="90" />
          <el-table-column prop="path" label="路径" min-width="180" />
          <el-table-column label="状态" width="100">
            <template #default="{ row }">
              <el-tag :type="row.status < 400 ? 'success' : 'danger'">
                {{ row.status }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="client_ip" label="来源 IP" min-width="140" />
          <el-table-column prop="message" label="说明" min-width="180" />
        </el-table>

        <div class="pagination">
          <el-pagination
            background
            layout="prev, pager, next"
            :total="total"
            :page-size="pageSize"
            v-model:current-page="page"
            @current-change="loadData"
          />
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { getAuditLogs, type AuditLog } from '../api/audit'

const loading = ref(false)
const logs = ref<AuditLog[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = 20

async function loadData() {
  loading.value = true
  try {
    const res = await getAuditLogs({ page: page.value, page_size: pageSize })
    logs.value = res.items
    total.value = res.total
  } catch (error) {
    ElMessage.error('无法获取审计日志')
  } finally {
    loading.value = false
  }
}

onMounted(loadData)
</script>

<style scoped>
.pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}
</style>
