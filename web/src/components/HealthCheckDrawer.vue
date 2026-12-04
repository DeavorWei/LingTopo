<template>
  <n-drawer :show="modelValue" :width="680" placement="right" @update:show="$emit('update:modelValue', $event)">
    <n-drawer-content title="交付前设计自检报告" closable>
      <div class="hc-summary-bar">
        <div class="hc-chips">
          <n-tag :type="report?.passed ? 'success' : 'error'" :bordered="false" size="small">
            {{ report?.passed ? '自检通过' : '存在错误需处理' }}
          </n-tag>
          <span class="hc-stat err">错误 <strong>{{ report?.error_count || 0 }}</strong></span>
          <span class="hc-stat warn">警告 <strong>{{ report?.warning_count || 0 }}</strong></span>
          <span class="hc-stat info">提示 <strong>{{ report?.info_count || 0 }}</strong></span>
        </div>
        <div class="hc-actions">
          <n-button size="tiny" secondary @click="$emit('open-rules-settings')">规则开关</n-button>
          <n-button size="tiny" type="primary" secondary :loading="refreshing" @click="refresh">重新检查</n-button>
        </div>
      </div>

      <div class="hc-filter-row">
        <n-radio-group v-model:value="severityFilter" size="small">
          <n-radio-button value="all">全部 ({{ report?.issues.length || 0 }})</n-radio-button>
          <n-radio-button value="error">错误 ({{ report?.error_count || 0 }})</n-radio-button>
          <n-radio-button value="warning">警告 ({{ report?.warning_count || 0 }})</n-radio-button>
          <n-radio-button value="info">提示 ({{ report?.info_count || 0 }})</n-radio-button>
        </n-radio-group>
      </div>

      <div v-if="filteredIssues.length === 0" class="hc-empty">
        当前筛选条件下无设计问题，交付状态良好。
      </div>

      <div v-else class="hc-list">
        <div
          v-for="(item, idx) in filteredIssues"
          :key="`${item.rule_id}_${item.object_id}_${idx}`"
          class="hc-item"
          :class="`sev-${item.severity}`"
          @click="$emit('locate-issue', item)"
        >
          <div class="hc-item-top">
            <div class="hc-item-left">
              <n-tag :type="sevTagType(item.severity)" size="tiny" :bordered="false">
                {{ sevLabel(item.severity) }}
              </n-tag>
              <code class="hc-rule-id">{{ item.rule_id }}</code>
              <strong class="hc-rule-name">{{ item.rule_name }}</strong>
            </div>
            <n-button
              v-if="item.fix_action !== 'manual'"
              size="tiny"
              type="primary"
              secondary
              @click.stop="$emit('fix-issue', item)"
            >
              {{ item.fix_label || '去处理' }}
            </n-button>
          </div>
          <div class="hc-obj">对象：<code>{{ item.object_name }}</code></div>
          <div class="hc-msg">{{ item.message }}</div>
        </div>
      </div>
    </n-drawer-content>
  </n-drawer>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { NDrawer, NDrawerContent, NTag, NButton, NRadioGroup, NRadioButton } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { HealthCheckIssue } from '@/types/models'

defineProps<{
  modelValue: boolean
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'locate-issue', issue: HealthCheckIssue): void
  (e: 'fix-issue', issue: HealthCheckIssue): void
  (e: 'open-rules-settings'): void
}>()

const store = useWorkspaceStore()
const severityFilter = ref<'all' | 'error' | 'warning' | 'info'>('all')
const refreshing = ref(false)

const report = computed(() => store.healthReport)

const filteredIssues = computed(() => {
  const list = report.value?.issues || []
  if (severityFilter.value === 'all') return list
  return list.filter((i) => i.severity === severityFilter.value)
})

function sevTagType(sev: string): 'error' | 'warning' | 'info' {
  if (sev === 'error') return 'error'
  if (sev === 'warning') return 'warning'
  return 'info'
}

function sevLabel(sev: string): string {
  if (sev === 'error') return '错误'
  if (sev === 'warning') return '警告'
  return '提示'
}

async function refresh() {
  if (!store.currentProject) return
  refreshing.value = true
  try {
    store.healthReport = await api.runHealthCheck(store.currentProject.id)
  } finally {
    refreshing.value = false
  }
}
</script>

<style scoped>
.hc-summary-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  padding: 10px 12px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  margin-bottom: 12px;
  flex-wrap: wrap;
}

.hc-chips,
.hc-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.hc-stat {
  font-size: 12.5px;
  color: #475569;
}
.hc-stat.err strong { color: #dc2626; }
.hc-stat.warn strong { color: #d97706; }
.hc-stat.info strong { color: #2563eb; }

.hc-filter-row {
  margin-bottom: 12px;
}

.hc-empty {
  padding: 40px 16px;
  text-align: center;
  color: #16a34a;
  background: #f0fdf4;
  border: 1px dashed #bbf7d0;
  border-radius: 10px;
  font-size: 13.5px;
}

.hc-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.hc-item {
  border: 1px solid #e2e8f0;
  border-left: 3px solid #94a3b8;
  border-radius: 8px;
  padding: 9px 12px;
  background: #ffffff;
  cursor: pointer;
  transition: all 0.14s;
}

.hc-item:hover {
  background: #f8fafc;
  border-color: #93c5fd;
}

.hc-item.sev-error { border-left-color: #dc2626; }
.hc-item.sev-warning { border-left-color: #d97706; }
.hc-item.sev-info { border-left-color: #2563eb; }

.hc-item-top {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
}

.hc-item-left {
  display: flex;
  align-items: center;
  gap: 6px;
}

.hc-rule-id {
  font-size: 11px;
  color: #475569;
  background: #f1f5f9;
  padding: 1px 5px;
  border-radius: 4px;
}

.hc-rule-name {
  font-size: 13px;
  color: #0f172a;
}

.hc-obj {
  font-size: 12px;
  color: #475569;
  margin-top: 4px;
}

.hc-msg {
  font-size: 12.5px;
  color: #334155;
  margin-top: 3px;
  line-height: 1.45;
}
</style>
