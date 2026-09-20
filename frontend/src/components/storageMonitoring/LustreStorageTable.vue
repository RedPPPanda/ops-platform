<template>
  <section class="lustre-table-section">
    <div class="table-heading">
      <div>
        <h3>{{ title }}</h3>
        <p>{{ description }}</p>
      </div>
      <el-tag type="info">数据源未接入</el-tag>
    </div>

    <el-table
      :data="[]"
      border
      size="small"
      height="230"
      empty-text="暂无监控数据"
      class="lustre-table"
    >
      <el-table-column
        v-for="column in columns"
        :key="column.key"
        :prop="column.key"
        :label="column.label"
        :min-width="column.minWidth || 120"
        show-overflow-tooltip
      />
    </el-table>
  </section>
</template>

<script setup lang="ts">
export interface LustreStorageTableColumn {
  key: string
  label: string
  minWidth?: number
}

defineProps<{
  title: string
  description: string
  columns: LustreStorageTableColumn[]
}>()
</script>

<style scoped>
.lustre-table-section {
  margin-top: 18px;
}

.table-heading {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 10px;
}

.table-heading h3 {
  margin: 0;
  color: var(--ops-text);
  font-size: 14px;
}

.table-heading p {
  margin: 5px 0 0;
  color: var(--ops-text-muted);
  font-size: 12px;
  line-height: 1.6;
}

.lustre-table {
  width: 100%;
}

@media (max-width: 720px) {
  .table-heading {
    flex-direction: column;
  }
}
</style>
