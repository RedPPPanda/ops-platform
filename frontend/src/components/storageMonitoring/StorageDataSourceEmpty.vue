<template>
  <div class="data-source-empty">
    <div class="empty-title">{{ title }}</div>
    <el-empty :description="description" :image-size="84">
      <p v-if="detail" class="empty-detail">{{ detail }}</p>
    </el-empty>
  </div>
</template>

<script setup lang="ts">
defineProps<{
  title: string
  description: string
  detail?: string
}>()
</script>

<style scoped>
.data-source-empty {
  min-height: 230px;
  padding: 18px 12px 8px;
  border: 1px solid var(--ops-border);
  border-radius: 8px;
  background: var(--ops-surface);
}

.empty-title {
  color: var(--ops-text);
  font-size: 15px;
  font-weight: 650;
}

.empty-detail {
  max-width: 620px;
  margin: 0 auto;
  color: var(--ops-text-muted);
  font-size: 13px;
  line-height: 1.7;
}
</style>
