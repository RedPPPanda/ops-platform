<template>
  <div class="node-monitor-toolbar">
    <el-input v-model="keywordModel" placeholder="搜索节点" clearable class="search-input" @input="emitKeywordFilterChange" />
    <el-select v-model="statusModel" placeholder="状态" clearable class="filter-select" @change="emit('filters-change')">
      <el-option label="在线" value="online" />
      <el-option label="离线" value="offline" />
      <el-option label="疑似异常" value="stale" />
      <el-option label="未知" value="unknown" />
    </el-select>
    <el-select v-model="slurmStateModel" placeholder="Slurm 状态" clearable class="filter-select" @change="emit('filters-change')">
      <el-option label="Slurm 正常" value="normal" />
      <el-option label="Slurm 异常" value="issue" />
      <el-option label="idle" value="idle" />
      <el-option label="mixed" value="mixed" />
      <el-option label="allocated" value="allocated" />
      <el-option label="draining（排空中）" value="draining" />
      <el-option label="drained（已排空）" value="drained" />
      <el-option label="down" value="down" />
      <el-option label="unknown" value="unknown" />
      <el-option label="无 Slurm 数据" value="none" />
    </el-select>
    <el-select v-model="sortByModel" placeholder="排序" class="filter-select" @change="emit('filters-change')">
	  <el-option label="异常优先" value="health" />
      <el-option label="按主机名" value="hostname" />
      <el-option label="按 Slurm 状态" value="slurm_state" />
    </el-select>
    <el-select v-model="sortOrderModel" placeholder="顺序" class="sort-order-select" @change="emit('filters-change')">
      <el-option label="升序" value="asc" />
      <el-option label="降序" value="desc" />
    </el-select>
  </div>
  <div class="node-type-filter">
    <button
      v-for="role in roles"
      :key="role.value"
      class="node-type-chip"
      :class="{ active: activeRole === role.value }"
      type="button"
      @click="emit('select-role', role.value)"
    >
      <span>{{ role.label }}</span>
      <strong>{{ role.count }}</strong>
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useDebouncedCallback } from '../../composables/useDebouncedCallback'

export interface NodeRoleTabView {
  label: string
  value: string
  count: number
}

const props = defineProps<{
  keyword: string
  status: string
  slurmState: string
  sortBy: string
  sortOrder: string
  roles: NodeRoleTabView[]
  activeRole: string
}>()

const emit = defineEmits<{
  (event: 'update:keyword', value: string): void
  (event: 'update:status', value: string): void
  (event: 'update:slurmState', value: string): void
  (event: 'update:sortBy', value: string): void
  (event: 'update:sortOrder', value: string): void
  (event: 'filters-change'): void
  (event: 'select-role', value: string): void
}>()

const keywordModel = computed({
  get: () => props.keyword,
  set: (value: string) => emit('update:keyword', value),
})
const statusModel = computed({
  get: () => props.status,
  set: (value: string) => emit('update:status', value),
})
const slurmStateModel = computed({
  get: () => props.slurmState,
  set: (value: string) => emit('update:slurmState', value),
})
const sortByModel = computed({
  get: () => props.sortBy,
  set: (value: string) => emit('update:sortBy', value),
})
const sortOrderModel = computed({
  get: () => props.sortOrder,
  set: (value: string) => emit('update:sortOrder', value),
})

const emitKeywordFilterChange = useDebouncedCallback(() => emit('filters-change'))
</script>

<style scoped>
.node-monitor-toolbar {
  display: flex;
  align-items: center;
  justify-content: flex-start;
  flex-wrap: wrap;
  gap: 12px;
  margin-top: 14px;
}

.node-type-filter {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 12px;
}

.node-type-chip {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  min-height: 30px;
  border: 1px solid #d8e0ec;
  border-radius: 6px;
  background: #fff;
  color: #475569;
  cursor: pointer;
  font: inherit;
  font-size: 13px;
  padding: 4px 10px;
}

.node-type-chip:hover {
  border-color: #9db8e8;
  color: #1d4ed8;
}

.node-type-chip.active {
  border-color: #409eff;
  background: #ecf5ff;
  color: #1d4ed8;
}

.node-type-chip strong {
  color: inherit;
  font-size: 12px;
  font-weight: 650;
}

.search-input {
  max-width: 260px;
}

.filter-select {
  width: 150px;
}

.sort-order-select {
  width: 96px;
}
</style>
