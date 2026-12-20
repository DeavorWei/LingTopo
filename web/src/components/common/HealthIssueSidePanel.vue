<template>
  <aside
    v-if="store.healthPanelOpen"
    class="health-side-panel"
    aria-label="设计合规自检侧栏"
  >
    <header class="hp-header">
      <div class="hp-title-wrap">
        <ShieldCheck v-if="report?.passed" :size="16" class="text-ok" />
        <ShieldAlert v-else :size="16" class="text-warn" />
        <strong class="hp-title">设计合规自检</strong>
        <n-tag v-if="report" :type="report.passed ? 'success' : 'error'" size="tiny" :bordered="false">
          {{ report.passed ? '已通过' : `${(report.issues || []).length} 项` }}
        </n-tag>
      </div>
      <div class="hp-head-actions">
        <n-button size="tiny" quaternary title="自检规则设置" @click="$emit('open-rules-settings')">规则</n-button>
        <n-button size="tiny" quaternary :loading="refreshing" @click="runRecheck">复检</n-button>
        <n-button quaternary circle size="tiny" title="收起侧栏 (Alt+H)" @click="store.closeHealthPanel()">
          <template #icon><X :size="15" /></template>
        </n-button>
      </div>
    </header>

    <div class="hp-filter-bar">
      <div class="sev-pills">
        <button
          v-for="pill in severityPills"
          :key="pill.key"
          class="sev-pill"
          :class="{ active: severityFilter === pill.key }"
          @click="severityFilter = pill.key"
        >
          <span>{{ pill.label }}</span>
          <span class="sev-cnt tabular-nums">{{ pill.count }}</span>
        </button>
      </div>
      <n-input
        v-model:value="keyword"
        size="tiny"
        clearable
        placeholder="筛选规则或对象..."
        class="hp-filter-input"
      />
    </div>

    <div class="hp-body-scroll">
      <div v-if="filteredIssues.length === 0" class="hp-empty">
        <CheckCircle2 :size="30" class="text-ok" />
        <div class="empty-title">{{ allIssues.length === 0 ? '设计合规检查全部通过' : '当前筛选无匹配问题' }}</div>
        <div class="empty-sub">支持跨视图常驻停留与连续“保存并下一条”修复</div>
      </div>

      <div v-else class="issue-stack">
        <div
          v-for="(issue, idx) in filteredIssues"
          :key="`${issue.rule_id}_${issue.object_id}_${idx}`"
          class="issue-card"
          :class="`sev-${issue.severity}`"
        >
          <div class="ic-top">
            <n-tag
              :type="issue.severity === 'error' ? 'error' : issue.severity === 'warning' ? 'warning' : 'info'"
              size="tiny"
              :bordered="false"
            >
              {{ issue.severity === 'error' ? '严重' : issue.severity === 'warning' ? '警告' : '提示' }}
            </n-tag>
            <span class="ic-rule">{{ issue.rule_id }} · {{ issue.rule_name }}</span>
          </div>

          <div class="ic-obj mono">{{ issue.object_name }}</div>
          <div class="ic-msg">{{ issue.message }}</div>

          <div class="ic-actions">
            <n-button size="tiny" quaternary @click="$emit('locate-issue', issue)">定位</n-button>
            <n-button
              size="tiny"
              type="primary"
              secondary
              @click="$emit('fix-issue', issue, filteredIssues, idx)"
            >
              {{ resolveFixButtonLabel(issue) }}
            </n-button>
          </div>
        </div>
      </div>
    </div>
  </aside>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { NButton, NTag, NInput, useMessage } from 'naive-ui'
import { ShieldCheck, ShieldAlert, CheckCircle2, X } from 'lucide-vue-next'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { HealthCheckIssue } from '@/types/models'

const emit = defineEmits<{
  (e: 'locate-issue', issue: HealthCheckIssue): void
  (e: 'fix-issue', issue: HealthCheckIssue, list: HealthCheckIssue[], index: number): void
  (e: 'open-rules-settings'): void
}>()

const store = useWorkspaceStore()
const message = useMessage()

const refreshing = ref(false)
const severityFilter = ref<'all' | 'error' | 'warning' | 'info'>('all')
const keyword = ref('')

const report = computed(() => store.healthReport)
const allIssues = computed<HealthCheckIssue[]>(() => report.value?.issues || [])

const severityPills = computed(() => [
  { key: 'all' as const, label: '全部', count: allIssues.value.length },
  { key: 'error' as const, label: '严重', count: report.value?.error_count || 0 },
  { key: 'warning' as const, label: '警告', count: report.value?.warning_count || 0 },
  { key: 'info' as const, label: '提示', count: report.value?.info_count || 0 }
])

const filteredIssues = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  return allIssues.value.filter((it) => {
    if (severityFilter.value !== 'all' && it.severity !== severityFilter.value) return false
    if (!kw) return true
    return (
      it.rule_id.toLowerCase().includes(kw) ||
      it.rule_name.toLowerCase().includes(kw) ||
      it.object_name.toLowerCase().includes(kw) ||
      it.message.toLowerCase().includes(kw)
    )
  })
})

function resolveFixButtonLabel(issue: HealthCheckIssue): string {
  if (issue.fix_action === 'manual') return issue.fix_label || '定位查看'
  if (issue.fix_label) return issue.fix_label
  switch (issue.fix_action) {
    case 'open_racks':
      return '查看机柜'
    case 'config_chassis':
      return '配置板卡'
    case 'edit_device':
      return '编辑设备'
    case 'project_settings':
      return '项目设置'
    case 'place_canvas':
      return '定位入图'
    case 'filter_missing_length':
      return '查看缺线长'
    case 'edit_link':
      return issue.object_type === 'device' ? '核对端口/连线' : '编辑连线'
    default:
      return '定位查看'
  }
}

async function runRecheck() {
  if (!store.currentProject) return
  refreshing.value = true
  try {
    store.healthReport = await api.runHealthCheck(store.currentProject.id)
    message.success(store.healthReport.passed ? '自检全部通过' : `自检完成，共发现 ${store.healthReport.issues.length} 条待处理项`)
  } catch (e: any) {
    message.error(e?.message || '自检执行失败')
  } finally {
    refreshing.value = false
  }
}
</script>

<style scoped>
.health-side-panel {
  width: 360px;
  min-width: 360px;
  height: 100%;
  background: #ffffff;
  border-left: 1px solid #cbd5e1;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.hp-header {
  height: 44px;
  min-height: 44px;
  padding: 0 10px 0 12px;
  border-bottom: 1px solid #e2e8f0;
  background: #f8fafc;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}
.hp-title-wrap {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}
.hp-title {
  font-size: 13px;
  color: #0f172a;
}
.hp-head-actions {
  display: flex;
  align-items: center;
  gap: 2px;
}
.hp-filter-bar {
  min-height: 38px;
  padding: 6px 10px;
  border-bottom: 1px solid #e2e8f0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 6px;
}
.hp-filter-input {
  flex: 1 1 108px;
  min-width: 100px;
}
.sev-pills {
  display: flex;
  align-items: center;
  gap: 4px;
}
.sev-pill {
  border: 1px solid #e2e8f0;
  background: #ffffff;
  color: #475569;
  font-size: 11px;
  padding: 2px 6px;
  border-radius: 5px;
  display: inline-flex;
  align-items: center;
  gap: 3px;
  cursor: pointer;
}
.sev-pill.active {
  background: #eff6ff;
  border-color: #3b82f6;
  color: #1d4ed8;
  font-weight: 600;
}
.sev-cnt {
  font-size: 10.5px;
  opacity: 0.85;
}
.hp-body-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 10px;
  background: #f8fafc;
}
.hp-empty {
  margin-top: 48px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  text-align: center;
  color: #64748b;
}
.empty-title {
  font-size: 13px;
  font-weight: 600;
  color: #334155;
}
.empty-sub {
  font-size: 11.5px;
}
.issue-stack {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.issue-card {
  background: #ffffff;
  border: 1px solid #e2e8f0;
  border-left: 3px solid #94a3b8;
  border-radius: 6px;
  padding: 8px 10px;
}
.issue-card.sev-error {
  border-left-color: #dc2626;
}
.issue-card.sev-warning {
  border-left-color: #d97706;
}
.issue-card.sev-info {
  border-left-color: #2563eb;
}
.ic-top {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-bottom: 4px;
}
.ic-rule {
  font-size: 11.5px;
  font-weight: 600;
  color: #334155;
}
.ic-obj {
  font-size: 12px;
  font-weight: 700;
  color: #0f172a;
  margin-bottom: 2px;
}
.ic-msg {
  font-size: 11.5px;
  color: #475569;
  line-height: 1.45;
}
.ic-actions {
  display: flex;
  justify-content: flex-end;
  gap: 6px;
  margin-top: 6px;
}
.text-ok {
  color: #16a34a;
}
.text-warn {
  color: #d97706;
}
</style>
