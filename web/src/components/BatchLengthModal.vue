<template>
  <n-modal
    :show="modelValue && !!batchSession"
    preset="card"
    title="批量修改连线属性与线缆长度"
    style="width: min(1080px, 94vw)"
    :mask-closable="false"
    @update:show="$emit('update:modelValue', $event)"
  >
    <n-form :disabled="applying" :model="filter" label-placement="top" size="small" @submit.prevent>
      <n-form-item label="1. 批量筛选范围">
        <n-radio-group v-model:value="filter.dimension" @update:value="runPreview">
          <n-radio-button value="room_pair">按机房对</n-radio-button>
          <n-radio-button value="region_pair">按区域对</n-radio-button>
          <n-radio-button value="cabinet_pair">按机柜对</n-radio-button>
          <n-radio-button value="space_type">按空间分类</n-radio-button>
          <n-radio-button v-if="preselectedIds && preselectedIds.length > 0" value="link_ids">
            已勾选连线 ({{ preselectedIds.length }} 条)
          </n-radio-button>
        </n-radio-group>
      </n-form-item>

      <n-grid v-if="filter.dimension === 'region_pair'" :cols="5" :x-gap="14" align-items="center">
        <n-form-item-gi :span="2" label="本端区域">
          <n-select v-model:value="filter.endpoint_a" :options="regionOptions" filterable tag @update:value="runPreview" />
        </n-form-item-gi>
        <n-form-item-gi :span="2" label="对端区域">
          <n-select v-model:value="filter.endpoint_b" :options="regionOptions" filterable tag @update:value="runPreview" />
        </n-form-item-gi>
        <n-form-item-gi :span="1" label=" ">
          <n-checkbox v-model:checked="filter.bidirectional" @update:checked="runPreview">双向匹配</n-checkbox>
        </n-form-item-gi>
      </n-grid>

      <n-grid v-if="filter.dimension === 'room_pair'" :cols="5" :x-gap="14" align-items="center">
        <n-form-item-gi :span="2" label="本端机房">
          <n-select v-model:value="filter.endpoint_a" :options="roomOptions" filterable tag @update:value="runPreview" />
        </n-form-item-gi>
        <n-form-item-gi :span="2" label="对端机房">
          <n-select v-model:value="filter.endpoint_b" :options="roomOptions" filterable tag @update:value="runPreview" />
        </n-form-item-gi>
        <n-form-item-gi :span="1" label=" ">
          <n-checkbox v-model:checked="filter.bidirectional" @update:checked="runPreview">双向匹配</n-checkbox>
        </n-form-item-gi>
      </n-grid>

      <n-grid v-if="filter.dimension === 'cabinet_pair'" :cols="3" :x-gap="14">
        <n-form-item-gi label="限定机房">
          <n-select v-model:value="filter.room_scope" :options="roomOptions" clearable placeholder="全部机房" @update:value="runPreview" />
        </n-form-item-gi>
        <n-form-item-gi label="机柜 A">
          <n-select v-model:value="filter.endpoint_a" :options="cabinetOptions" filterable tag @update:value="runPreview" />
        </n-form-item-gi>
        <n-form-item-gi label="机柜 B">
          <n-select v-model:value="filter.endpoint_b" :options="cabinetOptions" filterable tag @update:value="runPreview" />
        </n-form-item-gi>
      </n-grid>

      <n-grid v-if="filter.dimension === 'space_type'" :cols="2" :x-gap="14">
        <n-form-item-gi label="空间场景">
          <n-select v-model:value="filter.space_type" :options="spaceTypeOptions" @update:value="runPreview" />
        </n-form-item-gi>
        <n-form-item-gi label="限定机房 (可选)">
          <n-select v-model:value="filter.room_scope" :options="roomOptions" clearable placeholder="不限机房" @update:value="runPreview" />
        </n-form-item-gi>
      </n-grid>

      <n-grid :cols="3" :x-gap="14">
        <n-form-item-gi label="过滤现有线缆类型">
          <n-select v-model:value="filter.fiber_type" :options="fiberTypeOptions" clearable placeholder="全部线缆类型" @update:value="runPreview" />
        </n-form-item-gi>
        <n-form-item-gi label="过滤现有链路用途">
          <n-select v-model:value="filter.usage_filter" :options="usageOptions" clearable placeholder="全部用途" @update:value="runPreview" />
        </n-form-item-gi>
        <n-form-item-gi label="仅筛选未填长度连线">
          <div style="display: flex; align-items: center; height: 28px">
            <n-switch v-model:value="filter.only_empty" @update:value="runPreview" />
            <span style="margin-left: 8px; font-size: 12px; color: #64748b">跳过已有长度</span>
          </div>
        </n-form-item-gi>
      </n-grid>

      <!-- Batch Edit Patch Section -->
      <div class="patch-card">
        <div class="patch-title">2. 勾选要批量修改的连线属性（可组合修改）</div>
        <n-grid :cols="3" :x-gap="14">
          <n-form-item-gi>
            <template #label>
              <n-checkbox v-model:checked="patch.update_length">批量修改线缆长度 (米)</n-checkbox>
            </template>
            <n-input
              v-model:value="targetLenStr"
              :disabled="!patch.update_length"
              placeholder="输入米数如 15，留空则清空长度"
              clearable
            />
          </n-form-item-gi>
          <n-form-item-gi>
            <template #label>
              <n-checkbox v-model:checked="patch.update_usage">批量修改链路用途</n-checkbox>
            </template>
            <n-select v-model:value="patch.target_usage" :disabled="!patch.update_usage" :options="usageOptions" />
          </n-form-item-gi>
          <n-form-item-gi>
            <template #label>
              <n-checkbox v-model:checked="patch.update_group">批量修改逻辑组 / 聚合号</n-checkbox>
            </template>
            <n-input v-model:value="patch.target_group" :disabled="!patch.update_group" placeholder="如 Eth-Trunk10（留空清空）" clearable />
          </n-form-item-gi>
        </n-grid>

        <div class="media-patch-row">
          <div class="tag-patch-row">
            <n-checkbox v-model:checked="patch.update_tags">批量修改链路标签</n-checkbox>
            <n-select v-model:value="patch.tag_op" :disabled="!patch.update_tags" :options="tagOpOptions" size="small" style="width: 142px" />
            <n-select v-model:value="patch.tags" :disabled="!patch.update_tags" multiple filterable tag clearable :options="linkTagOptions" placeholder="选择或输入链路标签" size="small" style="flex: 1; min-width: 220px" />
            <span class="tag-patch-hint">替换时留空会清空所选链路的标签</span>
          </div>
        </div>

        <div class="media-patch-row">
          <n-checkbox v-model:checked="patch.update_media">
            <strong>批量替换部件与光模块 / 光纤介质</strong>（如将跨机房多模批量换成单模，保存时自动执行介质一致性校验）
          </n-checkbox>
        </div>
        <n-grid v-if="patch.update_media" :cols="4" :x-gap="12" style="margin-top: 8px">
          <n-form-item-gi label="目标部件方案">
            <n-select v-model:value="patch.target_part_category" :options="partCategoryOptions" />
          </n-form-item-gi>
          <n-form-item-gi label="源端模块型号">
            <n-select
              v-model:value="patch.target_src_optic"
              :disabled="!needsOptic"
              :options="opticOptions"
              filterable
              :tag="!store.projectOpticScopeRestricted"
              clearable
            />
          </n-form-item-gi>
          <n-form-item-gi label="目的端模块型号">
            <n-select
              v-model:value="patch.target_dst_optic"
              :disabled="!needsOptic"
              :options="opticOptions"
              filterable
              :tag="!store.projectOpticScopeRestricted"
              clearable
            />
          </n-form-item-gi>
          <n-form-item-gi label="目标光纤/线缆类型">
            <n-select
              v-model:value="patch.target_fiber_type"
              :options="fiberDictOptions"
              filterable
              :tag="!isFiberRestricted"
            />
          </n-form-item-gi>
        </n-grid>
      </div>
    </n-form>

    <div class="preview-title">
      命中预览：共 <strong class="tabular-nums">{{ previewLinks.length }}</strong> 条物理连线
      <n-button size="tiny" :loading="previewing" :disabled="applying" @click="runPreview">重新预览</n-button>
      <span v-if="previewStale" role="status" style="margin-left: 8px; color: #b45309">筛选或连线内容已变化，请重新预览并确认后应用。</span>
    </div>
    <n-data-table
      :columns="previewColumns"
      :data="previewLinks"
      :row-key="(r: ProjectLink) => r.id"
      size="small"
      striped
      :bordered="true"
      :max-height="230"
    />

    <template #footer>
      <div class="modal-footer-end">
        <n-button @click="$emit('update:modelValue', false)">取消</n-button>
        <n-button
          type="primary"
          :loading="applying"
          :disabled="previewing || !previewToken || previewStale || previewLinks.length === 0 || !hasAnyPatch"
          @click="applyBatchChanges(false)"
        >
          应用批量修改 ({{ previewLinks.length }} 条)
        </n-button>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, shallowRef, reactive, computed, watch, h } from 'vue'
import {
  NModal,
  NForm,
  NFormItem,
  NFormItemGi,
  NGrid,
  NRadioGroup,
  NRadioButton,
  NSelect,
  NCheckbox,
  NSwitch,
  NInput,
  NButton,
  NDataTable,
  NTag,
  useMessage,
  useDialog,
  useNotification,
  type DataTableColumns
} from 'naive-ui'
import { useWorkspaceStore, type WorkspaceProjectContext } from '@/stores/workspace'
import { api } from '@/api/client'
import type { BatchLengthFilter, ProjectLink } from '@/types/models'

const props = defineProps<{
  modelValue: boolean
  preselectedIds?: string[]
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'applied'): void
}>()

const store = useWorkspaceStore()
const message = useMessage()
const dialog = useDialog()
const notification = useNotification()

const applying = ref(false)
const batchSession = shallowRef<WorkspaceProjectContext | null>(null)
const previewing = ref(false)
const previewToken = ref('')
const previewStale = ref(false)
let previewFilterSignature = ''
let previewSeq = 0
const ownsSession = (session: WorkspaceProjectContext) => batchSession.value === session && store.isProjectContextCurrent(session)
function invalidatePreview() {
  ++previewSeq
  previewToken.value = ''
  previewFilterSignature = ''
  previewLinks.value = []
  previewing.value = false
}
function closeSession() {
  batchSession.value = null
  applying.value = false
  invalidatePreview()
  emit('update:modelValue', false)
}
const targetLenStr = ref('')
const previewLinks = ref<ProjectLink[]>([])

const filter = reactive<BatchLengthFilter>({
  dimension: 'room_pair',
  endpoint_a: '',
  endpoint_b: '',
  bidirectional: true,
  room_scope: '',
  space_type: '',
  fiber_type: '',
  usage_filter: undefined,
  only_empty: false,
  link_ids: [],
  target_length: null
})

const patch = reactive({
  update_length: true,
  update_usage: false,
  target_usage: 'normal',
  update_group: false,
  target_group: '',
  update_media: false,
  target_part_category: 'optic_fiber',
  target_src_optic: '10G-SFP+-LR (单模10km)',
  target_dst_optic: '10G-SFP+-LR (单模10km)',
  target_fiber_type: 'LC-LC OS2单模双芯光纤',
  update_tags: false,
  tag_op: 'append' as 'append' | 'remove' | 'replace',
  tags: [] as string[]
})

const tagOpOptions = [
  { label: '追加标签', value: 'append' },
  { label: '移除标签', value: 'remove' },
  { label: '替换为所选标签', value: 'replace' }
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
  return [...seen.values()].sort((a, b) => a.localeCompare(b, 'zh-CN')).map((tag) => ({ label: tag, value: tag }))
})

const hasAnyPatch = computed(
  () => patch.update_length || patch.update_usage || patch.update_group || patch.update_media || patch.update_tags
)
const needsOptic = computed(
  () => patch.target_part_category === 'optic_fiber' || patch.target_part_category === 'copper_module'
)

const regionOptions = computed(() => store.uniqueRegions.map((r) => ({ label: r, value: r })))
const roomOptions = computed(() => store.uniqueRooms.map((r) => ({ label: r, value: r })))
const cabinetOptions = computed(() => store.uniqueCabinets.map((c) => ({ label: c, value: c })))

const spaceTypeOptions = [
  { label: '同机柜内互联 (intra_cabinet)', value: 'intra_cabinet' },
  { label: '同机房跨机柜互联 (cross_cabinet)', value: 'cross_cabinet' },
  { label: '跨机房主干互联 (cross_room)', value: 'cross_room' }
]
const usageOptions = [
  { label: '常规业务互联 (normal)', value: 'normal' },
  { label: 'peer-link', value: 'peer-link' },
  { label: 'dad', value: 'dad' },
  { label: 'stack-link', value: 'stack-link' },
  { label: '带外管理 (mgmt)', value: 'mgmt' },
  { label: 'Console (console)', value: 'console' }
]
const partCategoryOptions = [
  { label: '光模块 + 光纤跳线', value: 'optic_fiber' },
  { label: '光电模块 + 网线', value: 'copper_module' },
  { label: 'DAC 高速直连铜缆', value: 'dac' },
  { label: 'AOC 有源光缆', value: 'aoc' },
  { label: '专用堆叠电缆', value: 'stack_cable' },
  { label: '内置电口网线', value: 'rj45_cable' }
]

const isFiberRestricted = computed(
  () => store.projectOpticScopeRestricted && patch.target_part_category === 'optic_fiber'
)
const opticOptions = computed(() => store.projectOpticModules.map((m) => ({ label: m.model, value: m.model })))
const fiberDictOptions = computed(() => {
  if (!isFiberRestricted.value) {
    return store.fiberTypes.map((f) => ({ label: f.name, value: f.name }))
  }
  return store.fiberTypes
    .filter((f) => (f.fiber_mode === 'MM' || f.fiber_mode === 'SM') && store.isOpticalFiberAllowedInProject(f.name, patch.target_src_optic || undefined))
    .map((f) => ({ label: f.name, value: f.name }))
})

function syncRestrictedBatchMediaDefaults() {
  if (!store.projectOpticScopeRestricted) return
  if (patch.target_part_category === 'optic_fiber' || patch.target_part_category === 'copper_module') {
    const allowedOptics = store.projectOpticModules.map((m) => m.model)
    if (patch.target_src_optic && !store.isOpticModelAllowedInProject(patch.target_src_optic)) {
      patch.target_src_optic = allowedOptics[0] || ''
    }
    if (patch.target_dst_optic && !store.isOpticModelAllowedInProject(patch.target_dst_optic)) {
      patch.target_dst_optic = allowedOptics[0] || ''
    }
  }
  if (patch.target_part_category === 'optic_fiber') {
    const allowedFibers = fiberDictOptions.value.map((o) => o.value)
    if (!allowedFibers.includes(patch.target_fiber_type)) {
      patch.target_fiber_type = allowedFibers[0] || ''
    }
  }
}

watch(
  [() => patch.target_part_category, () => patch.target_src_optic, () => store.projectOpticScopeRestricted],
  () => syncRestrictedBatchMediaDefaults()
)

const uniqueFiberTypes = computed(() => {
  const s = new Set<string>()
  for (const l of store.links) if (l.fiber_type) s.add(l.fiber_type)
  return Array.from(s)
})
const fiberTypeOptions = computed(() => uniqueFiberTypes.value.map((ft) => ({ label: ft, value: ft })))

const previewColumns: DataTableColumns<ProjectLink> = [
  {
    title: '源设备 (端口)',
    key: 'src',
    minWidth: 185,
    render: (row) => h('span', [h('strong', row.src_hostname), ` (${row.src_port_name})`])
  },
  {
    title: '目的设备 (端口)',
    key: 'dst',
    minWidth: 185,
    render: (row) => h('span', [h('strong', row.dst_hostname), ` (${row.dst_port_name})`])
  },
  { title: '用途', key: 'link_usage', width: 90, align: 'center' },
  { title: '逻辑组', key: 'link_group', width: 100, ellipsis: { tooltip: true } },
  { title: '源/目模块', key: 'optics', minWidth: 150, ellipsis: { tooltip: true }, render: (r) => r.src_optic_type || '-' },
  { title: '线缆类型', key: 'fiber_type', minWidth: 155, ellipsis: { tooltip: true } },
  {
    title: '长度(m)',
    key: 'cable_length',
    width: 85,
    align: 'center',
    render: (row) =>
      row.cable_length === null
        ? h(NTag, { type: 'warning', size: 'small', bordered: false }, { default: () => '未填' })
        : h('span', { class: 'tabular-nums' }, `${row.cable_length}m`)
  }
]

watch(filter, () => {
  invalidatePreview()
  previewStale.value = true
}, { deep: true, flush: 'sync' })

watch([() => store.projectEpoch, () => store.currentProject?.id, () => store.loadingProject], () => {
  const session = batchSession.value
  if (session && !store.isProjectContextCurrent(session)) closeSession()
}, { flush: 'sync' })

watch(
  () => props.modelValue,
  (visible) => {
    if (!visible) { batchSession.value = null; invalidatePreview(); applying.value = false; return }
    const session = store.captureProjectContext()
    if (!session) { closeSession(); return }
    batchSession.value = session
    invalidatePreview()
    targetLenStr.value = ''
    patch.update_length = true
    patch.update_usage = false
    patch.update_group = false
    patch.update_media = false
    patch.update_tags = false
    patch.tag_op = 'append'
    patch.tags = []
    syncRestrictedBatchMediaDefaults()
    if (props.preselectedIds && props.preselectedIds.length > 0) {
      filter.dimension = 'link_ids'
      filter.link_ids = [...props.preselectedIds]
    } else {
      filter.dimension = 'room_pair'
      filter.endpoint_a = store.uniqueRooms[0] || ''
      filter.endpoint_b = store.uniqueRooms[1] || store.uniqueRooms[0] || ''
      filter.space_type = ''
    }
    void runPreview()
  },
  { immediate: true, flush: 'sync' }
)

function currentFilter() {
  return { ...filter, link_ids: [...(filter.link_ids || [])], usage_filter: filter.usage_filter || '' }
}

async function runPreview() {
  const session = batchSession.value
  if (!session || !ownsSession(session) || applying.value) return
  if (filter.dimension !== 'space_type') {
    filter.space_type = ''
  } else if (!filter.space_type) {
    filter.space_type = 'intra_cabinet'
  }
  invalidatePreview()
  const seq = previewSeq
  const request = currentFilter()
  const signature = JSON.stringify(request)
  previewing.value = true
  try {
    const res = await api.previewBatchLinkUpdate(session.projectId, request)
    if (seq !== previewSeq || !ownsSession(session) || signature !== JSON.stringify(currentFilter())) return
    previewLinks.value = res.links || []
    previewToken.value = res.preview_token || ''
    previewFilterSignature = signature
    previewStale.value = !previewToken.value
  } catch (e: any) {
    if (seq !== previewSeq || !ownsSession(session)) return
    previewStale.value = true
    message.error(e?.message || '预览筛选连线失败')
  } finally {
    if (seq === previewSeq && ownsSession(session)) previewing.value = false
  }
}

async function applyBatchChanges(forceOverride: boolean) {
  const session = batchSession.value
  if (!session || !ownsSession(session) || applying.value) return
  const token = previewToken.value
  if (!token || previewStale.value || previewing.value || previewFilterSignature !== JSON.stringify(currentFilter())) {
    message.warning('请先重新预览并确认筛选结果')
    return
  }
  let targetLen: number | null = null
  if (patch.update_length && targetLenStr.value.trim() !== '') {
    const n = Number(targetLenStr.value.trim())
    if (Number.isNaN(n) || n <= 0) {
      message.warning('线缆长度请输入大于 0 的数值，或留空表示清空长度')
      return
    }
    targetLen = n
  }

  if (patch.update_tags && patch.tag_op !== 'replace' && patch.tags.length === 0) {
    message.warning(patch.tag_op === 'append' ? '请选择要追加的链路标签' : '请选择要移除的链路标签')
    return
  }

  applying.value = true
  try {
    const res = await api.applyBatchLinkUpdate(session.projectId, {
      ...currentFilter(),
      preview_token: token,
      target_length: targetLen,
      update_length: patch.update_length,
      update_usage: patch.update_usage,
      target_usage: patch.target_usage,
      update_group: patch.update_group,
      target_group: patch.target_group,
      update_media: patch.update_media,
      target_part_category: patch.target_part_category,
      target_src_optic: patch.target_src_optic || '',
      target_dst_optic: patch.target_dst_optic || '',
      target_fiber_type: patch.target_fiber_type || '',
      update_tags: patch.update_tags,
      tag_op: patch.tag_op,
      tags: [...patch.tags],
      force_override: forceOverride
    })
    if (!ownsSession(session)) return
    await store.reloadProjectAll(session.projectId)
    if (!ownsSession(session)) return
    message.success(`成功批量修改 ${res.affected_count} 条连线`)
    emit('applied')
    if (res.media_warnings?.length) {
      notification.warning({
        title: '批量介质核查提醒',
        content: res.media_warnings.join('；'),
        duration: 8000
      })
    }
    closeSession()
  } catch (e: any) {
    if (!ownsSession(session)) return
    if (e?.status === 409 || e?.response?.status === 409) {
      invalidatePreview()
      previewStale.value = true
      message.warning('连线内容已变化，请重新预览并确认后再应用')
      return
    }
    const errText = e?.message || '批量修改失败'
    if (errText.includes('未在当前项目允许') || errText.includes('受项目选型限制')) {
      message.error(errText)
    } else if (!forceOverride && errText.includes('介质校验不通过')) {
      dialog.warning({
        title: '批量介质一致性校验拦截',
        content: `${errText}\n\n若确认全部按此特殊组合下发，可点击「强制应用并备注」。`,
        positiveText: '强制应用并备注',
        negativeText: '返回调整',
        onPositiveClick: () => {
          if (ownsSession(session) && previewToken.value === token) void applyBatchChanges(true)
        }
      })
    } else {
      message.error(errText)
    }
  } finally {
    if (batchSession.value === session) applying.value = false
  }
}
</script>

<style scoped>
.patch-card {
  background: #f8fafc;
  border: 1px solid #cbd5e1;
  border-radius: 8px;
  padding: 10px 12px;
  margin-bottom: 10px;
}
.patch-title {
  font-size: 12.5px;
  font-weight: 700;
  color: #0f172a;
  margin-bottom: 8px;
}
.media-patch-row {
  padding-top: 4px;
  border-top: 1px dashed #cbd5e1;
}
.tag-patch-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.tag-patch-hint {
  color: #64748b;
  font-size: 11px;
}
.preview-title {
  font-size: 13px;
  margin-bottom: 8px;
  color: #334155;
}
</style>
