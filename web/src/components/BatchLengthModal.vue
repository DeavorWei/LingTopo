<template>
  <n-modal
    :show="modelValue"
    preset="card"
    title="批量修改连线属性与线缆长度 (C3)"
    style="width: min(1080px, 94vw)"
    :mask-closable="false"
    @update:show="$emit('update:modelValue', $event)"
  >
    <n-form :model="filter" label-placement="top" size="small" @submit.prevent>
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
          <n-checkbox v-model:checked="patch.update_media">
            <strong>批量替换部件与光模块 / 光纤介质</strong>（如将跨机房多模批量换成单模，保存时执行 B1 校验）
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
              tag
              clearable
            />
          </n-form-item-gi>
          <n-form-item-gi label="目的端模块型号">
            <n-select
              v-model:value="patch.target_dst_optic"
              :disabled="!needsOptic"
              :options="opticOptions"
              filterable
              tag
              clearable
            />
          </n-form-item-gi>
          <n-form-item-gi label="目标光纤/线缆类型">
            <n-select v-model:value="patch.target_fiber_type" :options="fiberDictOptions" filterable tag />
          </n-form-item-gi>
        </n-grid>
      </div>
    </n-form>

    <div class="preview-title">
      命中预览：共 <strong class="tabular-nums">{{ previewLinks.length }}</strong> 条物理连线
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
          :disabled="previewLinks.length === 0 || !hasAnyPatch"
          @click="applyBatchChanges(false)"
        >
          应用批量修改 ({{ previewLinks.length }} 条)
        </n-button>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch, h } from 'vue'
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
import { useWorkspaceStore } from '@/stores/workspace'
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
let previewSeq = 0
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
  target_fiber_type: 'LC-LC OS2单模双芯光纤'
})

const hasAnyPatch = computed(
  () => patch.update_length || patch.update_usage || patch.update_group || patch.update_media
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

const opticOptions = computed(() => store.opticModules.map((m) => ({ label: m.model, value: m.model })))
const fiberDictOptions = computed(() => store.fiberTypes.map((f) => ({ label: f.name, value: f.name })))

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

watch(
  () => props.modelValue,
  (visible) => {
    if (!visible) return
    targetLenStr.value = ''
    patch.update_length = true
    patch.update_usage = false
    patch.update_group = false
    patch.update_media = false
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
  }
)

async function runPreview() {
  if (!store.currentProject) return
  if (filter.dimension !== 'space_type') {
    filter.space_type = ''
  } else if (!filter.space_type) {
    filter.space_type = 'intra_cabinet'
  }
  const seq = ++previewSeq
  try {
    const res = await api.previewBatchLinkUpdate(store.currentProject.id, {
      ...filter,
      usage_filter: filter.usage_filter || ''
    })
    if (seq !== previewSeq) return
    previewLinks.value = res.links || []
  } catch (e: any) {
    if (seq !== previewSeq) return
    previewLinks.value = []
    message.error(e?.message || '预览筛选连线失败')
  }
}

async function applyBatchChanges(forceOverride: boolean) {
  if (!store.currentProject) return
  let targetLen: number | null = null
  if (patch.update_length && targetLenStr.value.trim() !== '') {
    const n = Number(targetLenStr.value.trim())
    if (Number.isNaN(n) || n <= 0) {
      message.warning('线缆长度请输入大于 0 的数值，或留空表示清空长度')
      return
    }
    targetLen = n
  }

  applying.value = true
  try {
    const res = await api.applyBatchLinkUpdate(store.currentProject.id, {
      ...filter,
      usage_filter: filter.usage_filter || '',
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
      force_override: forceOverride
    })
    await store.reloadProjectAll()
    message.success(`成功批量修改 ${res.affected_count} 条连线`)
    emit('applied')
    if (res.media_warnings?.length) {
      notification.warning({
        title: '批量介质核查提醒',
        content: res.media_warnings.join('；'),
        duration: 8000
      })
    }
    emit('update:modelValue', false)
  } catch (e: any) {
    const errText = e?.message || '批量修改失败'
    if (!forceOverride && errText.includes('介质校验不通过')) {
      dialog.warning({
        title: '批量介质一致性校验拦截',
        content: `${errText}\n\n若确认全部按此特殊组合下发，可点击「强制应用并备注」。`,
        positiveText: '强制应用并备注',
        negativeText: '返回调整',
        onPositiveClick: () => {
          void applyBatchChanges(true)
        }
      })
    } else {
      message.error(errText)
    }
  } finally {
    applying.value = false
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
.preview-title {
  font-size: 13px;
  margin-bottom: 8px;
  color: #334155;
}
</style>
