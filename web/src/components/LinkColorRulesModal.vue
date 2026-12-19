<template>
  <n-modal
    :show="show"
    preset="card"
    title="链路染色规则"
    style="width: min(980px, 96vw)"
    :mask-closable="!saving"
    @update:show="onUpdateShow"
  >
    <div class="lcr-hint">
      规则按列表从上到下匹配，<strong>首条满足全部条件的规则生效</strong>。未命中任何规则的链路使用主题默认颜色；颜色不写回链路，链路属性变化后自动重算。
    </div>
    <div class="lcr-toolbar">
      <label class="lcr-switch-line">
        <n-switch v-model:value="draft.legend.only_matched" size="small" />
        <span>图例仅显示当前视图命中的条目</span>
      </label>
      <n-button size="small" type="primary" secondary @click="addRule">＋ 新增规则</n-button>
    </div>
    <n-empty v-if="draft.rules.length === 0" description="还没有染色规则，所有连线使用默认颜色" style="padding: 28px 0" />
    <div v-else class="lcr-rule-list">
      <div v-for="(rule, rIdx) in draft.rules" :key="rule.id" class="lcr-rule-card" :data-rule-id="rule.id">
        <div class="lcr-rule-head">
          <span class="lcr-order">{{ rIdx + 1 }}</span>
          <n-switch v-model:value="rule.enabled" size="small" aria-label="启用规则" />
          <n-input v-model:value="rule.name" size="small" placeholder="规则名称（仅用于管理列表）" style="max-width: 210px" maxlength="60" />
          <span class="lcr-count">条件命中 {{ rulePreview[rule.id]?.count ?? 0 }} 条</span>
          <div class="lcr-rule-actions">
            <n-button text size="tiny" :disabled="rIdx === 0" @click="moveRule(rIdx, -1)">上移</n-button>
            <n-button text size="tiny" :disabled="rIdx === draft.rules.length - 1" @click="moveRule(rIdx, 1)">下移</n-button>
            <n-button text size="tiny" @click="duplicateRule(rIdx)">复制</n-button>
            <n-button text size="tiny" @click="togglePreview(rule.id)">{{ previewRuleId === rule.id ? '收起预览' : '预览' }}</n-button>
            <n-button text size="tiny" type="error" @click="removeRule(rIdx)">删除</n-button>
          </div>
        </div>
        <div class="lcr-rule-body">
          <div class="lcr-row">
            <label class="lcr-label">颜色</label>
            <div class="lcr-color-group">
              <n-color-picker to="body" v-model:value="rule.color" :show-alpha="false" :modes="['hex']" :swatches="LINK_COLOR_PRESETS" size="small" style="width: 96px" />
              <button
                v-for="c in LINK_COLOR_PRESETS"
                :key="c"
                type="button"
                class="lcr-swatch"
                :class="{ active: rule.color.toLowerCase() === c }"
                :style="{ background: c }"
                :aria-label="'使用颜色 ' + c"
                :title="c"
                @click="rule.color = c"
              ></button>
            </div>
          </div>
          <div class="lcr-row">
            <label class="lcr-label">图例名称</label>
            <n-input v-model:value="rule.legend_label" size="small" placeholder="例如 MGMT；留空则只染色、不进图例" maxlength="32" style="max-width: 300px" />
          </div>
          <div class="lcr-row lcr-row-top">
            <label class="lcr-label">条件（全部满足）</label>
            <div class="lcr-conditions">
              <div v-for="(cond, cIdx) in rule.conditions" :key="cIdx" class="lcr-condition-row" :data-condition-type="cond.type">
                <n-select to="body"
                  :value="cond.type"
                  size="small"
                  :options="conditionTypeOptions(rule, cIdx)"
                  style="width: 118px; flex: 0 0 118px"
                  @update:value="changeConditionType(rule, cIdx, $event)"
                />
                <template v-if="cond.type === 'link_tag'">
                  <n-select to="body" v-model:value="cond.mode" size="small" :options="linkTagModeOptions" style="width: 108px; flex: 0 0 108px" />
                  <n-select to="body" v-model:value="cond.tags" multiple filterable tag clearable size="small" :options="linkTagOptions" placeholder="选择或输入链路标签" style="min-width: 180px; flex: 1" />
                </template>
                <template v-else-if="cond.type === 'device_tag'">
                  <n-select to="body" v-model:value="cond.tags" multiple filterable tag clearable size="small" :options="deviceTagOptions" placeholder="选择设备标签" style="min-width: 160px; flex: 1" />
                  <n-select to="body" v-model:value="cond.tag_mode" size="small" :options="deviceTagModeOptions" style="width: 136px; flex: 0 0 136px" />
                  <n-select to="body" v-model:value="cond.endpoint" size="small" :options="endpointOptions" title="任一端命中 = 该设备所有关联线缆；两端都命中 = 这些设备之间互联的链路" style="width: 172px; flex: 0 0 172px" />
                </template>
                <template v-else-if="cond.type === 'device'">
                  <n-select to="body" v-model:value="cond.device_ids" multiple filterable clearable size="small" :options="deviceOptions" placeholder="选择设备" style="min-width: 190px; flex: 1" />
                  <n-select to="body" v-model:value="cond.endpoint" size="small" :options="endpointOptions" title="任一端命中 = 该设备所有关联线缆；两端都命中 = 这些设备之间互联的链路" style="width: 172px; flex: 0 0 172px" />
                </template>
                <template v-else-if="cond.type === 'link_usage'">
                  <n-select to="body" v-model:value="cond.values" multiple clearable size="small" :options="linkUsageOptions" placeholder="选择链路用途" style="min-width: 200px; flex: 1" />
                </template>
                <template v-else-if="cond.type === 'cross_room'">
                  <n-select to="body" v-model:value="cond.value" size="small" :options="LINK_CROSS_ROOM_OPTIONS" style="width: 172px" />
                </template>
                <template v-else-if="cond.type === 'bandwidth'">
                  <n-select to="body" v-model:value="cond.values" multiple filterable tag clearable size="small" :options="bandwidthOptions" placeholder="选择或输入链路带宽，如 10G" style="min-width: 200px; flex: 1" />
                </template>
                <template v-else-if="cond.type === 'link_type'">
                  <n-select to="body" v-model:value="cond.values" multiple clearable size="small" :options="LINK_MEDIA_CLASS_OPTIONS" placeholder="选择链路类型" style="min-width: 200px; flex: 1" />
                </template>
                <n-button text size="tiny" type="error" @click="rule.conditions.splice(cIdx, 1)">删除</n-button>
              </div>
              <n-select to="body"
                :value="null"
                size="small"
                placeholder="＋ 添加条件"
                :options="addableConditionOptions(rule)"
                :disabled="addableConditionOptions(rule).length === 0"
                style="width: 150px"
                @update:value="addCondition(rule, $event)"
              />
            </div>
          </div>
          <div v-if="previewRuleId === rule.id" class="lcr-preview">
            <div class="lcr-preview-title">条件命中预览（按条件独立统计，前 30 条）</div>
            <div v-if="!(rulePreview[rule.id]?.links.length)" class="lcr-preview-empty">当前条件下没有命中链路</div>
            <div v-else class="lcr-preview-table-wrap">
              <table class="lcr-preview-table">
                <thead><tr><th>源设备 / 端口</th><th>目的设备 / 端口</th><th>用途</th><th>带宽</th><th>类型</th><th>标签</th></tr></thead>
                <tbody>
                  <tr v-for="lnk in rulePreview[rule.id].links.slice(0, 30)" :key="lnk.id">
                    <td>{{ lnk.src_hostname }} : {{ lnk.src_port_name }}</td>
                    <td>{{ lnk.dst_hostname }} : {{ lnk.dst_port_name }}</td>
                    <td>{{ lnk.link_usage }}</td>
                    <td>{{ lnk.src_port_rate || '-' }}</td>
                    <td>{{ lnk.fiber_type || '-' }}</td>
                    <td>{{ (lnk.tags || []).join('、') || '-' }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </div>
      </div>
    </div>
    <template #footer>
      <div class="lcr-footer">
        <span v-if="legendWarning" class="lcr-warning">{{ legendWarning }}</span>
        <div class="lcr-footer-actions">
          <n-button :disabled="saving" @click="close">取消</n-button>
          <n-button type="primary" :loading="saving" @click="save">保存规则</n-button>
        </div>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { NModal, NButton, NInput, NSwitch, NSelect, NColorPicker, NEmpty, useMessage } from 'naive-ui'
import { api } from '@/api/client'
import { useWorkspaceStore } from '@/stores/workspace'
import {
  LINK_COLOR_PRESETS,
  LINK_CROSS_ROOM_OPTIONS,
  LINK_MEDIA_CLASS_OPTIONS,
  LINK_USAGE_OPTIONS,
  LINK_UNTAGGED_TAG,
  linkMatchesColorRule,
  linkMediaClasses,
  makeLinkColorEvalContext,
  normalizeLinkColorRulesConfig,
} from '@/utils/link_color'
import { projectTagOptions } from '@/utils/device_tags'
import type { LinkColorCondition, LinkColorRule, LinkColorRulesConfig, ProjectLink } from '@/types/models'

const props = defineProps<{ show: boolean }>()
const emit = defineEmits<{ (e: 'update:show', value: boolean): void }>()
const store = useWorkspaceStore()
const message = useMessage()

// Deliberately loose during editing: Naive UI binds fields that only exist on one
// discriminated-union member, and the server does the final validation.
const draft = ref<any>({ schema_version: 1, rules: [], legend: { only_matched: true } })
const saving = ref(false)
const previewRuleId = ref<string>('')
let sequence = 0
const session = shallowRef<{ sequence: number; context: NonNullable<ReturnType<typeof store.captureProjectContext>> } | null>(null)

const linkUsageOptions = LINK_USAGE_OPTIONS.map((item) => ({ ...item }))
const linkTagModeOptions = [
  { label: '包含任一 (OR)', value: 'any' },
  { label: '包含全部 (AND)', value: 'all' },
  { label: '不包含', value: 'none' }
]
const deviceTagModeOptions = [
  { label: '任一标签 (OR)', value: 'any' },
  { label: '全部标签 (AND)', value: 'all' }
]
const endpointOptions = [
  { label: '任一端命中 (OR)', value: 'any' },
  { label: '两端都命中 (AND)', value: 'both' }
]
const conditionTypeCatalog = [
  { label: '设备标签', value: 'device_tag' },
  { label: '链路标签', value: 'link_tag' },
  { label: '链路用途', value: 'link_usage' },
  { label: '是否跨机房', value: 'cross_room' },
  { label: '链路带宽', value: 'bandwidth' },
  { label: '链路类型', value: 'link_type' },
  { label: '指定设备', value: 'device' }
]

const linkTagOptions = computed(() => {
  const seen = new Map<string, string>()
  for (const link of store.links) {
    for (const raw of link.tags || []) {
      const tag = raw.trim()
      if (!tag) continue
      const key = tag.toLowerCase()
      if (!seen.has(key)) seen.set(key, tag)
    }
  }
  return [
    { label: '未打标签（链路无任何标签）', value: LINK_UNTAGGED_TAG },
    ...[...seen.values()].sort((a, b) => a.localeCompare(b, 'zh-CN')).map((tag) => ({ label: tag, value: tag }))
  ]
})
const deviceTagOptions = computed(() => projectTagOptions(store.devices).map((item) => ({ label: item.label + ' (' + item.count + ')', value: item.value })))
const deviceOptions = computed(() => store.devices.map((device) => ({ label: device.hostname + (device.room ? ' · ' + device.room : ''), value: device.id })))
const bandwidthOptions = computed(() => {
  const values = new Set<string>(['1G', '2.5G', '10G', '25G', '40G', '100G', '200G', '400G', '800G'])
  for (const link of store.links) {
    const value = (link.src_port_rate || '').trim()
    if (value) values.add(value)
  }
  return [...values].sort((a, b) => rateRank(a) - rateRank(b) || a.localeCompare(b)).map((value) => ({ label: value, value }))
})

function rateRank(value: string): number {
  const match = value.trim().toUpperCase().match(/^([0-9]+(?:\.[0-9]+)?)\s*G/)
  return match ? Number(match[1]) : Number.MAX_SAFE_INTEGER
}

function newRuleId(): string {
  const body = typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
    ? crypto.randomUUID().replace(/-/g, '').slice(0, 12)
    : Math.random().toString(16).slice(2, 14).padEnd(12, '0')
  return 'lcr_' + body
}

function defaultCondition(type: string): any {
  switch (type) {
    case 'link_tag': return { type: 'link_tag', mode: 'any', tags: [] }
    case 'device_tag': return { type: 'device_tag', tags: [], tag_mode: 'any', endpoint: 'any' }
    case 'device': return { type: 'device', device_ids: [], endpoint: 'any' }
    case 'link_usage': return { type: 'link_usage', values: [] }
    case 'cross_room': return { type: 'cross_room', value: 'yes' }
    case 'bandwidth': return { type: 'bandwidth', values: [] }
    case 'link_type': return { type: 'link_type', values: [] }
    default: return { type }
  }
}

function conditionTypeOptions(rule: any, currentIndex: number) {
  const used = new Set(rule.conditions.map((cond: any, index: number) => index === currentIndex ? '' : cond.type))
  return conditionTypeCatalog.filter((item) => item.value === rule.conditions[currentIndex]?.type || !used.has(item.value))
}
function addableConditionOptions(rule: any) {
  const used = new Set(rule.conditions.map((cond: any) => cond.type))
  return conditionTypeCatalog.filter((item) => !used.has(item.value))
}
function addCondition(rule: any, type: string | null) {
  if (!type) return
  rule.conditions.push(defaultCondition(String(type)))
}
function changeConditionType(rule: any, index: number, type: string) {
  if (!type || rule.conditions[index]?.type === type) return
  rule.conditions.splice(index, 1, defaultCondition(String(type)))
}

function resetDraft() {
  const normalized = normalizeLinkColorRulesConfig(store.projectSettings.link_color_rules)
  draft.value = { schema_version: 1, rules: JSON.parse(JSON.stringify(normalized.rules || [])), legend: { ...normalized.legend } }
  previewRuleId.value = ''
}

// Use a primitive key. Watching [show, currentProject.id, loadingProject] as an
// array would also fire when reloadByScopes replaces currentProject with a new object
// of the same id, resetting the session/draft in the middle of save (leaving the
// modal open and empty). Only meaningful state changes may re-initialise the dialog.
watch(
  () => `${props.show ? 1 : 0}|${store.currentProject?.id || ''}|${store.loadingProject ? 1 : 0}`,
  () => {
    const context = props.show ? store.captureProjectContext() : null
    session.value = context ? { sequence: ++sequence, context } : null
    saving.value = false
    if (props.show) resetDraft()
  },
  { immediate: true, flush: 'sync' }
)

onBeforeUnmount(() => { session.value = null })

const rulePreview = computed<Record<string, { count: number; links: ProjectLink[] }>>(() => {
  const out: Record<string, { count: number; links: ProjectLink[] }> = {}
  const ctx = makeLinkColorEvalContext(store.devices, store.fiberTypes)
  const mediaCache = new Map<string, any[]>()
  for (const rule of draft.value.rules as LinkColorRule[]) {
    const preview = { count: 0, links: [] as ProjectLink[] }
    for (const link of store.links) {
      const classes = linkMediaClasses(link.fiber_type, ctx, mediaCache)
      if (linkMatchesColorRule(rule, link, ctx, classes)) {
        preview.count++
        if (preview.links.length < 30) preview.links.push(link)
      }
    }
    out[rule.id] = preview
  }
  return out
})

const legendWarning = computed(() => {
  const byLabel = new Map<string, Set<string>>()
  for (const rule of draft.value.rules as LinkColorRule[]) {
    const label = (rule.legend_label || '').trim()
    if (!label) continue
    const key = label.toLowerCase()
    const set = byLabel.get(key) || new Set<string>()
    set.add((rule.color || '').toLowerCase())
    byLabel.set(key, set)
  }
  for (const [key, colors] of byLabel) {
    if (colors.size > 1) return '图例名称「' + key + '」对应了多种颜色，图例中会显示为多项；建议同名同色。'
  }
  return ''
})

function addRule() {
  draft.value.rules.push({
    id: newRuleId(),
    name: '新染色规则 ' + (draft.value.rules.length + 1),
    enabled: true,
    color: LINK_COLOR_PRESETS[draft.value.rules.length % LINK_COLOR_PRESETS.length],
    legend_label: '',
    conditions: [defaultCondition('device_tag')]
  })
}
function removeRule(index: number) {
  const [removed] = draft.value.rules.splice(index, 1)
  if (removed && previewRuleId.value === removed.id) previewRuleId.value = ''
}
function moveRule(index: number, delta: number) {
  const next = index + delta
  if (next < 0 || next >= draft.value.rules.length) return
  const [rule] = draft.value.rules.splice(index, 1)
  draft.value.rules.splice(next, 0, rule)
}
function duplicateRule(index: number) {
  const copy = JSON.parse(JSON.stringify(draft.value.rules[index])) as LinkColorRule
  copy.id = newRuleId()
  copy.name = copy.name + ' (副本)'
  draft.value.rules.splice(index + 1, 0, copy)
}
function togglePreview(ruleId: string) {
  previewRuleId.value = previewRuleId.value === ruleId ? '' : ruleId
}

function validateDraft(): string {
  const rules = draft.value.rules as LinkColorRule[]
  if (rules.length > 200) return '染色规则不能超过 200 条'
  for (let i = 0; i < rules.length; i++) {
    const rule = rules[i]
    if (!rule.name || !rule.name.trim()) return '第 ' + (i + 1) + ' 条规则缺少规则名称'
    if (!/^#[0-9a-fA-F]{6}$/.test(rule.color || '')) return '规则「' + rule.name + '」的颜色必须为 #rrggbb 格式'
    if (Array.from(rule.legend_label || '').length > 32) return '规则「' + rule.name + '」的图例名称不能超过 32 个字符'
    if (!rule.conditions.length) return '规则「' + rule.name + '」至少需要一个条件'
    for (const cond of rule.conditions) {
      const c = cond as any
      if (c.type === 'cross_room') { if (!c.value) return '规则「' + rule.name + '」的是否跨机房条件未选择' ; continue }
      if (c.type === 'device') { if (!(c.device_ids || []).length) return '规则「' + rule.name + '」的指定设备条件未选择设备'; continue }
      if (c.type === 'link_tag' || c.type === 'device_tag') { if (!(c.tags || []).length) return '规则「' + rule.name + '」的标签条件未选择标签'; continue }
      if (!(c.values || []).length) return '规则「' + rule.name + '」存在未填写的条件取值'
    }
  }
  return ''
}

function onUpdateShow(value: boolean) {
  if (!saving.value) emit('update:show', value)
}
function close() {
  if (!saving.value) emit('update:show', false)
}

async function save() {
  const owner = session.value
  if (!owner || saving.value) return
  const isCurrent = () => Boolean(owner && session.value === owner && store.isProjectContextCurrent(owner.context))
  const invalid = validateDraft()
  if (invalid) { message.warning(invalid); return }
  saving.value = true
  try {
    const payload = JSON.parse(JSON.stringify(draft.value)) as LinkColorRulesConfig
    await api.updateProjectSettings(owner.context.projectId, { link_color_rules: payload })
    if (!isCurrent()) return
    await store.reloadByScopes(owner.context.projectId, ['project'])
    if (!isCurrent()) return
    message.success('链路染色规则已保存')
    emit('update:show', false)
  } catch (cause) {
    if (isCurrent()) message.error(cause instanceof Error ? cause.message : '保存染色规则失败')
  } finally {
    if (isCurrent()) saving.value = false
  }
}
</script>

<style scoped>
.lcr-hint { color: #64748b; font-size: 12px; line-height: 1.7; margin-bottom: 10px; }
.lcr-toolbar { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin-bottom: 10px; }
.lcr-switch-line { display: inline-flex; align-items: center; gap: 8px; font-size: 12px; color: #334155; }
.lcr-rule-list { display: flex; flex-direction: column; gap: 10px; max-height: 62vh; overflow: auto; padding-right: 4px; }
.lcr-rule-card { border: 1px solid #e2e8f0; border-radius: 10px; padding: 10px 12px; background: #fff; }
.lcr-rule-head { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.lcr-order { display: inline-flex; align-items: center; justify-content: center; min-width: 22px; height: 22px; border-radius: 6px; background: #f1f5f9; color: #475569; font-size: 12px; font-weight: 700; }
.lcr-count { margin-left: auto; color: #475569; font-size: 12px; white-space: nowrap; }
.lcr-rule-actions { display: inline-flex; align-items: center; gap: 4px; flex-wrap: wrap; padding-left: 6px; border-left: 1px solid #e2e8f0; }
.lcr-rule-body { display: flex; flex-direction: column; gap: 8px; margin-top: 8px; padding-top: 8px; border-top: 1px dashed #e2e8f0; }
.lcr-row { display: flex; align-items: center; gap: 10px; }
.lcr-row-top { align-items: flex-start; }
.lcr-label { flex: 0 0 98px; color: #64748b; font-size: 12px; }
.lcr-color-group { display: flex; align-items: center; gap: 4px; flex-wrap: wrap; }
.lcr-swatch { width: 18px; height: 18px; border-radius: 50%; border: 2px solid transparent; cursor: pointer; padding: 0; }
.lcr-swatch.active { border-color: #0f172a; box-shadow: 0 0 0 2px #fff inset; }
.lcr-conditions { display: flex; flex-direction: column; gap: 6px; flex: 1; min-width: 0; }
.lcr-condition-row { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.lcr-condition-inputs { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; flex: 1; min-width: 0; }
.lcr-preview { border-radius: 8px; background: #f8fafc; border: 1px solid #e2e8f0; padding: 8px 10px; }
.lcr-preview-title { font-size: 12px; font-weight: 700; color: #334155; margin-bottom: 4px; }
.lcr-preview-empty { font-size: 12px; color: #64748b; }
.lcr-preview-table-wrap { overflow: auto; max-height: 220px; }
.lcr-preview-table { width: 100%; border-collapse: collapse; font-size: 11px; }
.lcr-preview-table th, .lcr-preview-table td { padding: 3px 6px; text-align: left; border-bottom: 1px solid #e2e8f0; white-space: nowrap; }
.lcr-preview-table th { color: #64748b; font-weight: 600; }
.lcr-footer { display: flex; align-items: center; justify-content: space-between; gap: 10px; flex-wrap: wrap; }
.lcr-warning { color: #b45309; font-size: 12px; }
.lcr-footer-actions { display: flex; gap: 8px; margin-left: auto; }
</style>
