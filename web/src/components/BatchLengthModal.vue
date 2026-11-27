<template>
  <n-modal
    :show="modelValue"
    preset="card"
    title="批量调整线缆长度"
    style="width: min(1060px, 92vw)"
    :mask-closable="false"
    @update:show="$emit('update:modelValue', $event)"
  >
    <n-form :model="filter" label-placement="top" @submit.prevent>
      <n-form-item label="批量筛选维度">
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

      <!-- Region Pair -->
      <n-grid v-if="filter.dimension === 'region_pair'" :cols="5" :x-gap="14" align-items="center">
        <n-form-item-gi :span="2" label="本端区域">
          <n-select
            v-model:value="filter.endpoint_a"
            :options="regionOptions"
            filterable
            tag
            @update:value="runPreview"
          />
        </n-form-item-gi>
        <n-form-item-gi :span="2" label="对端区域">
          <n-select
            v-model:value="filter.endpoint_b"
            :options="regionOptions"
            filterable
            tag
            @update:value="runPreview"
          />
        </n-form-item-gi>
        <n-form-item-gi :span="1" label=" ">
          <n-checkbox v-model:checked="filter.bidirectional" @update:checked="runPreview">双向匹配</n-checkbox>
        </n-form-item-gi>
      </n-grid>

      <!-- Room Pair -->
      <n-grid v-if="filter.dimension === 'room_pair'" :cols="5" :x-gap="14" align-items="center">
        <n-form-item-gi :span="2" label="本端机房">
          <n-select
            v-model:value="filter.endpoint_a"
            :options="roomOptions"
            filterable
            tag
            @update:value="runPreview"
          />
        </n-form-item-gi>
        <n-form-item-gi :span="2" label="对端机房">
          <n-select
            v-model:value="filter.endpoint_b"
            :options="roomOptions"
            filterable
            tag
            @update:value="runPreview"
          />
        </n-form-item-gi>
        <n-form-item-gi :span="1" label=" ">
          <n-checkbox v-model:checked="filter.bidirectional" @update:checked="runPreview">双向匹配</n-checkbox>
        </n-form-item-gi>
      </n-grid>

      <!-- Cabinet Pair -->
      <n-grid v-if="filter.dimension === 'cabinet_pair'" :cols="3" :x-gap="14">
        <n-form-item-gi label="限定机房">
          <n-select
            v-model:value="filter.room_scope"
            :options="roomOptions"
            clearable
            placeholder="全部机房"
            @update:value="runPreview"
          />
        </n-form-item-gi>
        <n-form-item-gi label="机柜 A">
          <n-select
            v-model:value="filter.endpoint_a"
            :options="cabinetOptions"
            filterable
            tag
            @update:value="runPreview"
          />
        </n-form-item-gi>
        <n-form-item-gi label="机柜 B">
          <n-select
            v-model:value="filter.endpoint_b"
            :options="cabinetOptions"
            filterable
            tag
            @update:value="runPreview"
          />
        </n-form-item-gi>
      </n-grid>

      <!-- Space Type -->
      <n-grid v-if="filter.dimension === 'space_type'" :cols="2" :x-gap="14">
        <n-form-item-gi label="空间场景">
          <n-select v-model:value="filter.space_type" :options="spaceTypeOptions" @update:value="runPreview" />
        </n-form-item-gi>
        <n-form-item-gi label="限定机房 (可选)">
          <n-select
            v-model:value="filter.room_scope"
            :options="roomOptions"
            clearable
            placeholder="不限机房"
            @update:value="runPreview"
          />
        </n-form-item-gi>
      </n-grid>

      <n-grid :cols="3" :x-gap="14">
        <n-form-item-gi label="过滤线缆类型">
          <n-select
            v-model:value="filter.fiber_type"
            :options="fiberTypeOptions"
            clearable
            placeholder="全部线缆类型"
            @update:value="runPreview"
          />
        </n-form-item-gi>
        <n-form-item-gi label="仅填空白记录">
          <div style="display: flex; align-items: center; height: 34px">
            <n-switch v-model:value="filter.only_empty" @update:value="runPreview" />
            <span style="margin-left: 8px; font-size: 12.5px; color: #64748b">跳过已有长度的连线</span>
          </div>
        </n-form-item-gi>
        <n-form-item-gi label="统一设为 (米)" required>
          <n-input v-model:value="targetLenStr" placeholder="输入米数，如 15 或 120" clearable />
        </n-form-item-gi>
      </n-grid>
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
      :max-height="300"
    />

    <template #footer>
      <div class="modal-footer-end">
        <n-button @click="$emit('update:modelValue', false)">取消</n-button>
        <n-button type="warning" secondary :disabled="previewLinks.length === 0" @click="applyLength(true)">
          清空命中连线长度
        </n-button>
        <n-button type="primary" :loading="applying" :disabled="previewLinks.length === 0" @click="applyLength(false)">
          一键修改 {{ previewLinks.length }} 条连线长度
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
  type DataTableColumns
} from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { BatchLengthFilter, ProjectLink } from '@/types/models'

const props = defineProps<{
  modelValue: boolean
  preselectedIds?: string[]
}>()

const emit = defineEmits<{ (e: 'update:modelValue', v: boolean): void }>()

const store = useWorkspaceStore()
const message = useMessage()

const applying = ref(false)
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
  only_empty: false,
  link_ids: [],
  target_length: null
})

const regionOptions = computed(() => store.uniqueRegions.map((r) => ({ label: r, value: r })))
const roomOptions = computed(() => store.uniqueRooms.map((r) => ({ label: r, value: r })))
const cabinetOptions = computed(() => store.uniqueCabinets.map((c) => ({ label: c, value: c })))

const spaceTypeOptions = [
  { label: '同机柜内互联 (intra_cabinet)', value: 'intra_cabinet' },
  { label: '同机房跨机柜互联 (cross_cabinet)', value: 'cross_cabinet' },
  { label: '跨机房主干互联 (cross_room)', value: 'cross_room' }
]

const uniqueFiberTypes = computed(() => {
  const s = new Set<string>()
  for (const l of store.links) {
    if (l.fiber_type) s.add(l.fiber_type)
  }
  return Array.from(s)
})

const fiberTypeOptions = computed(() => uniqueFiberTypes.value.map((ft) => ({ label: ft, value: ft })))

const previewColumns: DataTableColumns<ProjectLink> = [
  {
    title: '源位置 / 设备 / 端口',
    key: 'src',
    minWidth: 220,
    render: (row) =>
      h('span', [
        `${row.src_room}-${row.src_cabinet} · `,
        h('strong', row.src_hostname),
        ` (${row.src_port_name})`
      ])
  },
  {
    title: '目的位置 / 设备 / 端口',
    key: 'dst',
    minWidth: 220,
    render: (row) =>
      h('span', [
        `${row.dst_room}-${row.dst_cabinet} · `,
        h('strong', row.dst_hostname),
        ` (${row.dst_port_name})`
      ])
  },
  { title: '线缆类型', key: 'fiber_type', minWidth: 165, ellipsis: { tooltip: true } },
  {
    title: '当前长度(m)',
    key: 'cable_length',
    width: 105,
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
  try {
    const res = await api.previewBatchLength(store.currentProject.id, filter)
    previewLinks.value = res.links || []
  } catch {
    previewLinks.value = []
  }
}

async function applyLength(clearToNull: boolean) {
  if (!store.currentProject) return
  let target: number | null = null
  if (!clearToNull) {
    const n = Number(targetLenStr.value.trim())
    if (!targetLenStr.value.trim() || Number.isNaN(n) || n <= 0) {
      message.warning('请输入大于 0 的目标线缆米数')
      return
    }
    target = n
  }
  applying.value = true
  try {
    const payload: BatchLengthFilter = {
      ...filter,
      target_length: target
    }
    const res = await api.applyBatchLength(store.currentProject.id, payload)
    await store.reloadProjectAll()
    message.success(
      clearToNull
        ? `已清空 ${res.affected_count} 条连线的长度`
        : `已将 ${res.affected_count} 条连线的长度统一更新为 ${target}m`
    )
    emit('update:modelValue', false)
  } catch (e: any) {
    message.error(e.message)
  } finally {
    applying.value = false
  }
}
</script>

<style scoped>
.preview-title {
  font-size: 13px;
  margin-bottom: 8px;
  color: #334155;
}
</style>
