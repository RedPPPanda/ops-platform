<template>
  <div class="not-found-page">
    <el-result icon="warning" title="页面不存在" sub-title="当前公开版未提供此页面或功能">
      <template #extra>
        <el-button type="primary" @click="goHome">返回首页</el-button>
      </template>
    </el-result>
  </div>
</template>

<script setup lang="ts">
import { useRouter } from 'vue-router'

const router = useRouter()

function goHome() {
  router.push('/monitoring')
}
</script>

<style scoped>
.not-found-page {
  min-height: 100vh;
  display: grid;
  place-items: center;
  padding: 32px;
  background: #f2f3f5;
}
</style>
