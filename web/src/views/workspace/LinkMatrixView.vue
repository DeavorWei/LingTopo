<template>
  <div class="lm-shell">
    <!-- Toolbar Row 1 (44px): Subview Switcher Pills + Primary Actions -->
    <div class="lm-row1">
      <div class="subview-pills">
        <button
          class="sub-pill"
          :class="{ active: activeSubTab === 'links' }"
          @click="activeSubTab = 'links'"
        >
          <Cable :size="13" />
          <span>物理连线台账</span>
          <span class="sub-count tabular-nums">{{ store.links.length }}</span>
          <span v-if="store.bom.missing_length_count > 0" class="sub-warn tabular-nums">
            缺线长 {{ store.bom.missing_length_count }}
          </span>
        </button>

        <button
          class="sub-pill"
          :class="{ active: activeSubTab === 'ports' }"
          @click="activeSubTab = 'ports'"
        >
          <Cpu :size="13" />
          <span>全量端口矩阵</span>
          <span class="sub-count tabular-nums">{{ totalPortSummary }}</span>
        </button>

        <button
          class="sub-pill"
          :class="{ active: activeSubTab === 'oob' }"
          @click="activeSubTab = 'oob'"
        >
          <ShieldAlert :size="13" />
          <span>OOB 管理矩阵</span>
          <span class="sub-count tabular-nums">{{ oobCoveredCount }}/{{ store.devices.length }}</span>
        </button>
      </div>

      <div class="row1-actions">
        <n-button size="small" type="primary" @click="$emit('create-link')">
          <template #icon><Plus :size="14" /></template>
          新增连线
        </n-button>
        <n-button size="small" secondary @click="$emit('batch-length-selected', selectedLinkIds)">
          批量改连线
        </n-button>
        <n-button size="small" secondary @click="$emit('restore-topology')">
          <template #icon><Network :size="14" /></template>
          连线表还原
        </n-button>
        <n-button
          size="small"
          secondary
          :loading="exportingTab"
          @click="exportCurrentTabXLSX"
        >
          <template #icon><Download :size="13" /></template>
          导出 .xlsx
        </n-button>
      </div>
    </div>

    <!-- Toolbar Row 2 (40px): Filters OR In-Place Batch Action Bar -->
    <div v-if="activeSubTab === 'links' && selectedLinkIds.length > 0" class="lm-row2 batch-active">
      <div class="batch-left">
        <strong class="batch-count tabular-nums">已选 {{ selectedLinkIds.length }} 条连线</strong>
        <n-button
          v-if="selectedLinkIds.length < filteredLinks.length"
          size="tiny"
          quaternary
          type="primary"
          @click="selectedLinkIds = filteredLinks.map((l) => l.id)"
        >
          全选当前筛选 ({{ filteredLinks.length }})
        </n-button>
        <n-button size="tiny" quaternary @click="selectedLinkIds = []">取消选择</n-button>
      </div>
      <div class="batch-right">
        <n-button
          size="tiny"
          secondary
          type="primary"
          @click="$emit('batch-length-selected', selectedLinkIds)"
        >
          批量改连线 / 线长
        </n-button>
        <n-button
          size="tiny"
          secondary
          type="error"
          :loading="batchDeletingLinks"
          @click="confirmBatchDeleteLinks"
        >
          批量删除
        </n-button>
      </div>
    </div>

    <!-- Links Filters -->
    <div v-else-if="activeSubTab === 'links'" class="lm-row2">
      <div class="filter-controls">
        <n-input
          v-model:value="linkFilters.keyword"
          size="small"
          clearable
          placeholder="搜索设备 / 端口 / 机房 / 光模块 / 逻辑组..."
          style="width: 245px"
        >
          <template #prefix><Search :size="13" class="text-muted" /></template>
        </n-input>
        <n-select
          v-model:value="linkFilters.usage"
          :options="linkUsageFilterOptions"
          size="small"
          clearable
          placeholder="链路用途"
          style="width: 128px"
        />
        <n-select
          v-model:value="linkFilters.spaceType"
          :options="spaceTypeOptions"
          size="small"
          clearable
          placeholder="空间场景"
          style="width: 118px"
        />
        <DeviceTagFilter v-model="linkFilters.tags" v-model:mode="linkFilters.tagMode" :options="tagOptions" style="width: 200px" />
        <n-select v-model:value="linkFilters.tagScope" :options="linkTagScopeOptions" size="small" style="width: 126px" />
        <n-checkbox v-model:checked="linkFilters.onlyMissingLength" size="small">仅缺线长</n-checkbox>
        <n-checkbox v-model:checked="linkFilters.onlyMediaWarning" size="small">仅媒体告警</n-checkbox>
        <n-button v-if="hasLinkFilters" size="small" quaternary @click="resetLinkFilters">重置</n-button>
      </div>
      <div class="row2-stat tabular-nums">
        匹配 {{ filteredLinks.length }} / {{ store.links.length }} 条
      </div>
    </div>

    <!-- Ports Filters (Server-side Paginated 15k Matrix) -->
    <div v-else-if="activeSubTab === 'ports'" class="lm-row2">
      <div class="filter-controls">
        <n-input
          v-model:value="portKeywordInput"
          size="small"
          clearable
          placeholder="服务端检索：主机 / 端口 / 型号 / 速率 / 对端..."
          style="width: 245px"
        >
          <template #prefix><Search :size="13" class="text-muted" /></template>
        </n-input>
        <n-select
          v-model:value="portFilters.device_id"
          :options="deviceSelectOptions"
          size="small"
          clearable
          filterable
          placeholder="设备筛选"
          style="width: 140px"
        />
        <n-select
          v-model:value="portFilters.room"
          :options="roomOptions"
          size="small"
          clearable
          placeholder="机房"
          style="width: 112px"
        />
        <n-select
          v-model:value="portFilters.port_rate"
          :options="portRateOptions"
          size="small"
          clearable
          placeholder="速率"
          style="width: 96px"
        />
        <n-select
          v-model:value="portFilters.connector"
          :options="portConnectorOptions"
          size="small"
          clearable
          placeholder="封装"
          style="width: 102px"
        />
        <n-select
          v-model:value="portFilters.occupied"
          :options="occupiedOptions"
          size="small"
          clearable
          placeholder="占用状态"
          style="width: 100px"
        />
        <DeviceTagFilter v-model="portFilters.tags" v-model:mode="portFilters.tagMode" :options="tagOptions" style="width: 200px" />
        <n-button v-if="hasPortFilters" size="small" quaternary @click="resetPortFilters">重置</n-button>
      </div>
      <div class="row2-stat tabular-nums">
        匹配 {{ portPage.total }} · 空闲 {{ portPage.free_count }}
      </div>
    </div>

    <!-- OOB Filters -->
    <div v-else class="lm-row2">
      <div class="filter-controls">
        <n-input
          v-model:value="oobKeyword"
          size="small"
          clearable
          placeholder="搜索设备主机名 / 管理 IP / 机房..."
          style="width: 250px"
        >
          <template #prefix><Search :size="13" class="text-muted" /></template>
        </n-input>
        <DeviceTagFilter v-model="oobTags" v-model:mode="oobTagMode" :options="tagOptions" style="width: 200px" />
        <n-checkbox v-model:checked="oobOnlyMissing" size="small">仅显示未接入带外</n-checkbox>
        <n-checkbox v-model:checked="oobOnlyMissingIP" size="small">仅缺管理 IP</n-checkbox>
        <n-button v-if="hasOOBFilters" size="small" quaternary @click="resetOOBFilters">重置</n-button>
      </div>
      <div class="row2-stat tabular-nums">
        匹配 {{ filteredOOBRows.length }} / {{ store.devices.length }} 台 · 已覆盖 {{ oobCoveredCount }} 台
      </div>
    </div>

    <!-- Main Full-Viewport Data Table -->
    <div class="lm-table-wrap">
      <n-data-table
        v-if="activeSubTab === 'links'"
        v-model:checked-row-keys="selectedLinkIds"
        :columns="linkColumns"
        :data="pagedLinks"
        :row-key="(r: ProjectLink) => r.id"
        size="small"
        striped
        :bordered="false"
        :scroll-x="1840"
        flex-height
        class="lm-table"
      />

      <n-data-table
        v-else-if="activeSubTab === 'ports'"
        :columns="portColumns"
        :data="portPage.items"
        :loading="loadingPorts"
        :row-key="(r: ProjectInterfaceRow) => r.id"
        size="small"
        striped
        :bordered="false"
        :scroll-x="1320"
        flex-height
        class="lm-table"
      />

      <n-data-table
        v-else
        :columns="oobColumns"
        :data="pagedOOBRows"
        :row-key="(r: OOBRow) => r.device.id"
        size="small"
        striped
        :bordered="false"
        :scroll-x="980"
        flex-height
        class="lm-table"
      />
    </div>

    <!-- Compact 32px Pagination Footer -->
    <div class="lm-footer">
      <template v-if="activeSubTab === 'links'">
        <div class="footer-info tabular-nums">
          显示 {{ pagedLinks.length }} 条 · 缺线长 {{ store.bom.missing_length_count }} 条 · 媒体告警 {{ store.bom.media_warning_count }} 条
        </div>
        <n-pagination
          v-model:page="linkPagination.page"
          v-model:page-size="linkPagination.pageSize"
          :item-count="filteredLinks.length"
          :page-sizes="[25, 50, 100]"
          size="small"
          show-size-picker
        />
      </template>

      <template v-else-if="activeSubTab === 'ports'">
        <div class="footer-info tabular-nums">
          全工程服务端分页 · 当前第 {{ portPage.page }} 页（共 {{ portPage.total }} 个端口，空闲 {{ portPage.free_count }} 个）
        </div>
        <n-pagination
          :page="portFilters.page"
          :page-size="portFilters.page_size"
          :item-count="portPage.total"
          :page-sizes="[50, 100, 200]"
          size="small"
          show-size-picker
          @update:page="onPortPageChange"
          @update:page-size="onPortPageSizeChange"
        />
      </template>

      <template v-else>
        <div class="footer-info tabular-nums">
          显示 {{ pagedOOBRows.length }} / {{ filteredOOBRows.length }} 台设备
        </div>
        <n-pagination
          v-model:page="oobPagination.page"
          v-model:page-size="oobPagination.pageSize"
          :item-count="filteredOOBRows.length"
          :page-sizes="[25, 50, 100]"
          size="small"
          show-size-picker
        />
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch, onMounted, onBeforeUnmount, h } from 'vue'
import {
  NButton,
  NInput,
  NSelect,
  NCheckbox,
  NDataTable,
  NTag,
  NPagination,
  NDropdown,
  useMessage,
  useDialog,
  useNotification,
  type DataTableColumns
} from 'naive-ui'
import { Cable, Cpu, ShieldAlert, Search, Plus, Network, Download } from 'lucide-vue-next'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import { matchesDeviceTags, projectTagOptions } from '@/utils/device_tags'
import DeviceTagFilter from '@/components/common/DeviceTagFilter.vue'
import type {
  ProjectDevice,
  ProjectInterfaceRow,
  ProjectInterfacesPage,
  TagFilterMode,
  TableExportQuery,
  ProjectLink
} from '@/types/models'

const emit = defineEmits<{
  (e: 'create-link'): void
  (e: 'create-mgmt-link', devId: string): void
  (e: 'create-link-from-port', payload: { deviceId: string; interfaceId: string }): void
  (e: 'edit-link', link: ProjectLink): void
  (e: 'batch-length-selected', ids: string[]): void
  (e: 'restore-topology'): void
}>()

const store = useWorkspaceStore()
const message = useMessage()
const dialog = useDialog()
const notification = useNotification()

const activeSubTab = ref<'links' | 'ports' | 'oob'>('links')
const exportingTab = ref(false)
const tagOptions = computed(() => projectTagOptions(store.devices))
const devicesById = computed(() => new Map(store.devices.map((device) => [device.id, device])))
const linkTagScopeOptions = [
  { label: '任一端匹配', value: 'either' },
  { label: '双端均匹配', value: 'both' }
]

// ===================== Subview 1: Links Ledger =====================
const selectedLinkIds = ref<string[]>([])
const batchDeletingLinks = ref(false)
const linkFilters = reactive<{
  keyword: string
  usage: string | null
  spaceType: string | null
  onlyMissingLength: boolean
  onlyMediaWarning: boolean
  tags: string[]
  tagMode: TagFilterMode
  tagScope: 'either' | 'both'
}>({
  keyword: '',
  usage: null,
  spaceType: null,
  onlyMissingLength: false,
  onlyMediaWarning: false,
  tags: [],
  tagMode: 'any',
  tagScope: 'either'
})
const linkPagination = reactive({ page: 1, pageSize: 50 })

const linkUsageFilterOptions = [
  { label: 'normal (业务)', value: 'normal' },
  { label: 'mgmt (带外管理)', value: 'mgmt' },
  { label: 'console (串口)', value: 'console' },
  { label: 'peer-link', value: 'peer-link' },
  { label: 'dad', value: 'dad' },
  { label: 'stack-link', value: 'stack-link' }
]
const spaceTypeOptions = [
  { label: '同机柜', value: 'intra_cabinet' },
  { label: '跨机柜', value: 'cross_cabinet' },
  { label: '跨机房', value: 'cross_room' }
]

const hasLinkFilters = computed(
  () =>
    Boolean(
      linkFilters.keyword.trim() ||
        linkFilters.usage ||
        linkFilters.spaceType ||
        linkFilters.onlyMissingLength ||
        linkFilters.onlyMediaWarning ||
        linkFilters.tags.length ||
        linkFilters.tagScope !== 'either'
    )
)

function resetLinkFilters() {
  linkFilters.keyword = ''
  linkFilters.usage = null
  linkFilters.spaceType = null
  linkFilters.onlyMissingLength = false
  linkFilters.onlyMediaWarning = false
  linkFilters.tags = []
  linkFilters.tagMode = 'any'
  linkFilters.tagScope = 'either'
}

const filteredLinks = computed(() => {
  const kw = linkFilters.keyword.trim().toLowerCase()
  return store.links.filter((l) => {
    if (linkFilters.usage && l.link_usage !== linkFilters.usage) return false
    if (linkFilters.spaceType && l.space_type !== linkFilters.spaceType) return false
    if (linkFilters.onlyMissingLength && l.cable_length !== null) return false
    if (linkFilters.onlyMediaWarning && !l.media_warning) return false
    if (linkFilters.tags.length) {
      const srcMatches = matchesDeviceTags(devicesById.value.get(l.src_device_id)?.tags, linkFilters.tags, linkFilters.tagMode)
      const dstMatches = matchesDeviceTags(devicesById.value.get(l.dst_device_id)?.tags, linkFilters.tags, linkFilters.tagMode)
      if (linkFilters.tagScope === 'both' ? !(srcMatches && dstMatches) : !(srcMatches || dstMatches)) return false
    }
    if (!kw) return true
    return (
      l.src_hostname.toLowerCase().includes(kw) ||
      l.dst_hostname.toLowerCase().includes(kw) ||
      l.src_port_name.toLowerCase().includes(kw) ||
      l.dst_port_name.toLowerCase().includes(kw) ||
      l.src_room.toLowerCase().includes(kw) ||
      l.dst_room.toLowerCase().includes(kw) ||
      l.src_optic_type.toLowerCase().includes(kw) ||
      l.dst_optic_type.toLowerCase().includes(kw) ||
      l.link_usage.toLowerCase().includes(kw) ||
      l.link_group.toLowerCase().includes(kw)
    )
  })
})

const pagedLinks = computed(() => {
  const start = (linkPagination.page - 1) * linkPagination.pageSize
  return filteredLinks.value.slice(start, start + linkPagination.pageSize)
})

watch(
  () => [filteredLinks.value.length, linkPagination.pageSize],
  () => {
    const maxPage = Math.max(1, Math.ceil(filteredLinks.value.length / linkPagination.pageSize))
    if (linkPagination.page > maxPage) linkPagination.page = maxPage
  }
)

watch(
  () => store.links,
  (list) => {
    const idSet = new Set(list.map((l) => l.id))
    selectedLinkIds.value = selectedLinkIds.value.filter((id) => idSet.has(id))
  }
)

function usageTagType(u: string): 'error' | 'warning' | 'success' | 'default' {
  if (u === 'peer-link') return 'error'
  if (u === 'dad') return 'warning'
  if (u === 'stack-link') return 'success'
  return 'default'
}

const linkColumns = computed<DataTableColumns<ProjectLink>>(() => [
  { type: 'selection', width: 40 },
  {
    title: '#',
    key: 'seq',
    width: 44,
    align: 'center',
    render: (_row, index) => (linkPagination.page - 1) * linkPagination.pageSize + index + 1
  },
  {
    title: '源机房/机柜/U位',
    key: 'src_loc',
    width: 145,
    ellipsis: { tooltip: true },
    render: (row) => `${row.src_room || '-'} / ${row.src_cabinet || '-'} ${row.src_u_text || ''}`
  },
  {
    title: '源设备',
    key: 'src_hostname',
    width: 138,
    sorter: 'default',
    ellipsis: { tooltip: true },
    render: (row) =>
      h(
        'button',
        {
          class: 'host-link mono',
          onClick: () => void store.openInspector(row.src_device_id, 'info')
        },
        row.src_hostname
      )
  },
  { title: '源接口', key: 'src_port_name', width: 112, className: 'mono' },
  {
    title: '源模块',
    key: 'src_optic_type',
    width: 138,
    ellipsis: { tooltip: true },
    render: (row) => row.src_optic_type || '-'
  },
  {
    title: '目机房/机柜/U位',
    key: 'dst_loc',
    width: 145,
    ellipsis: { tooltip: true },
    render: (row) => `${row.dst_room || '-'} / ${row.dst_cabinet || '-'} ${row.dst_u_text || ''}`
  },
  {
    title: '目的设备',
    key: 'dst_hostname',
    width: 138,
    sorter: 'default',
    ellipsis: { tooltip: true },
    render: (row) =>
      h(
        'button',
        {
          class: 'host-link mono',
          onClick: () => void store.openInspector(row.dst_device_id, 'info')
        },
        row.dst_hostname
      )
  },
  { title: '目的接口', key: 'dst_port_name', width: 112, className: 'mono' },
  {
    title: '目模块',
    key: 'dst_optic_type',
    width: 138,
    ellipsis: { tooltip: true },
    render: (row) => row.dst_optic_type || '-'
  },
  { title: '逻辑组', key: 'link_group', width: 105, sorter: 'default', ellipsis: { tooltip: true } },
  {
    title: '用途',
    key: 'link_usage',
    width: 96,
    align: 'center',
    sorter: 'default',
    render: (row) =>
      h(NTag, { type: usageTagType(row.link_usage), size: 'small', bordered: false }, { default: () => row.link_usage })
  },
  { title: '光纤/线缆类型', key: 'fiber_type', minWidth: 148, sorter: 'default', ellipsis: { tooltip: true } },
  {
    title: '长度(m)',
    key: 'cable_length',
    width: 96,
    align: 'center',
    sorter: (a, b) => (a.cable_length ?? -1) - (b.cable_length ?? -1),
    render: (row) =>
      h('input', {
        class: ['inline-len-input', { empty: row.cable_length === null }],
        value: row.cable_length ?? '',
        placeholder: '手填米数',
        onChange: (e: Event) => quickSaveLength(row, (e.target as HTMLInputElement).value)
      })
  },
  {
    title: '跨机柜',
    key: 'is_cross_cabinet',
    width: 68,
    align: 'center',
    render: (row) => h('span', { class: { 'yes-cab': row.is_cross_cabinet === '是' } }, row.is_cross_cabinet)
  },
  {
    title: '跨机房',
    key: 'is_cross_room',
    width: 68,
    align: 'center',
    render: (row) => h('span', { class: { 'yes-room': row.is_cross_room === '是' } }, row.is_cross_room)
  },
  {
    title: '操作',
    key: 'actions',
    width: 104,
    align: 'center',
    fixed: 'right',
    render: (row) =>
      h('div', { style: 'display: flex; gap: 10px; justify-content: center;' }, [
        h(
          NButton,
          { text: true, type: 'primary', size: 'small', onClick: () => emit('edit-link', row) },
          { default: () => '编辑' }
        ),
        h(
          NButton,
          { text: true, type: 'error', size: 'small', onClick: () => softDeleteSingleLink(row.id) },
          { default: () => '删除' }
        )
      ])
  }
])

async function quickSaveLength(row: ProjectLink, rawVal: string) {
  if (!store.currentProject) return
  const trimmed = rawVal.trim()
  let lenVal: number | null = null
  if (trimmed !== '') {
    const n = Number(trimmed)
    if (Number.isNaN(n) || n <= 0) {
      message.warning('线缆长度须为大于 0 的数值')
      await store.reloadProjectAll()
      return
    }
    lenVal = n
  }
  try {
    await api.updateLink(store.currentProject.id, row.id, {
      src_device_id: row.src_device_id,
      src_interface_id: row.src_interface_id,
      dst_device_id: row.dst_device_id,
      dst_interface_id: row.dst_interface_id,
      part_category: row.part_category,
      src_optic_type: row.src_optic_type,
      dst_optic_type: row.dst_optic_type,
      fiber_type: row.fiber_type,
      cable_length: lenVal,
      link_group: row.link_group,
      link_usage: row.link_usage,
      remark: row.remark
    })
    await store.reloadProjectAll()
    message.success('线缆长度已更新并同步 BOM')
  } catch (e: any) {
    message.error(e.message)
  }
}

// L2-Single: direct soft delete without confirmation modal, backed by 6s undo notification
async function softDeleteSingleLink(linkID: string) {
  const pid = store.currentProject?.id
  if (!pid) return
  try {
    const res = await api.deleteLink(pid, linkID)
    await Promise.all([store.reloadProjectAll(), activeSubTab.value === 'ports' ? fetchProjectPorts() : Promise.resolve()])
    if (res.recycle_id) {
      const nRef = notification.info({
        title: '连线已软删除',
        content: `${res.summary || '物理连线'} 已移入回收站，两端端口已释放。`,
        duration: 6000,
        keepAliveOnHover: true,
        action: () =>
          h(
            NButton,
            {
              text: true,
              type: 'primary',
              size: 'small',
              onClick: async () => {
                nRef.destroy()
                try {
                  const restored = await api.restoreRecycleBinItem(pid, res.recycle_id)
                  await Promise.all([
                    store.reloadProjectAll(),
                    activeSubTab.value === 'ports' ? fetchProjectPorts() : Promise.resolve()
                  ])
                  message.success(restored.message)
                } catch (err2: any) {
                  message.error(err2?.message || '撤销删除失败')
                }
              }
            },
            { default: () => '撤销删除' }
          )
      })
    } else {
      message.success('连线已删除，两端端口已释放')
    }
  } catch (e: any) {
    message.error(e?.message || '删除连线失败')
  }
}

async function confirmBatchDeleteLinks() {
  if (!store.currentProject || selectedLinkIds.value.length === 0 || batchDeletingLinks.value) return
  const pid = store.currentProject.id
  const ids = [...selectedLinkIds.value]
  batchDeletingLinks.value = true
  try {
    const prev = await api.previewBatchDeleteLinks(pid, ids)
    if (prev.link_count === 0) {
      selectedLinkIds.value = []
      return
    }
    dialog.warning({
      title: '批量删除物理连线确认',
      content: `即将删除选中的 ${prev.link_count} 条物理连线，涉及 ${prev.affected_device_count} 台设备并释放 ${prev.freed_port_count} 个端口。删除后将作为同一批次存入回收站，支持一键整批恢复。`,
      positiveText: `确认删除 (${prev.link_count} 条)`,
      negativeText: '取消',
      onPositiveClick: async () => {
        try {
          const res = await api.batchDeleteLinks(pid, ids)
          selectedLinkIds.value = []
          await store.reloadProjectAll()
          const nRef = notification.info({
            title: '连线批量删除完成',
            content: `${res.summary}，已暂存至回收站。`,
            duration: 6000,
            keepAliveOnHover: true,
            action: () =>
              h(
                NButton,
                {
                  text: true,
                  type: 'primary',
                  size: 'small',
                  onClick: async () => {
                    nRef.destroy()
                    try {
                      const restored = await api.restoreRecycleBatch(pid, res.batch_id)
                      await store.reloadProjectAll()
                      message.success(restored.message)
                    } catch (err2: any) {
                      message.error(err2?.message || '撤销恢复失败')
                    }
                  }
                },
                { default: () => '立即撤销整批' }
              )
          })
        } catch (err: any) {
          message.error(err?.message || '批量删除连线失败')
        }
      }
    })
  } catch (e: any) {
    message.error(e?.message || '获取批量删除连线预览失败')
  } finally {
    batchDeletingLinks.value = false
  }
}

// ===================== Subview 2: Server-Side 15k Port Matrix =====================
const portKeywordInput = ref('')
const portFilters = reactive<{
  keyword: string
  device_id: string | null
  room: string | null
  port_rate: string | null
  connector: string | null
  occupied: '' | 'free' | 'used' | null
  tags: string[]
  tagMode: TagFilterMode
  page: number
  page_size: number
}>({
  keyword: '',
  device_id: null,
  room: null,
  port_rate: null,
  connector: null,
  occupied: null,
  tags: [],
  tagMode: 'any',
  page: 1,
  page_size: 50
})

const loadingPorts = ref(false)
const portPage = ref<ProjectInterfacesPage>({
  items: [],
  total: 0,
  free_count: 0,
  page: 1,
  page_size: 50,
  available_rates: [],
  available_connectors: []
})

const totalPortSummary = computed(() => {
  if (portPage.value.total > 0 && !hasPortFilters.value) return portPage.value.total
  return store.devices.reduce((sum, d) => sum + (d.total_ports || 0), 0)
})

const deviceSelectOptions = computed(() =>
  store.devices.map((d) => ({
    label: `${d.hostname} (${d.room || '未设机房'})`,
    value: d.id
  }))
)
const roomOptions = computed(() => store.uniqueRooms.map((r) => ({ label: r, value: r })))
const portRateOptions = computed(() => portPage.value.available_rates.map((r) => ({ label: r, value: r })))
const portConnectorOptions = computed(() => portPage.value.available_connectors.map((c) => ({ label: c, value: c })))
const occupiedOptions = [
  { label: '仅空闲端口', value: 'free' },
  { label: '仅已占用端口', value: 'used' }
]

const hasPortFilters = computed(
  () =>
    Boolean(
      portFilters.keyword.trim() ||
        portFilters.device_id ||
        portFilters.room ||
        portFilters.port_rate ||
        portFilters.connector ||
        portFilters.occupied ||
        portFilters.tags.length
    )
)

function resetPortFilters() {
  portKeywordInput.value = ''
  portFilters.keyword = ''
  portFilters.device_id = null
  portFilters.room = null
  portFilters.port_rate = null
  portFilters.connector = null
  portFilters.occupied = null
  portFilters.tags = []
  portFilters.tagMode = 'any'
  portFilters.page = 1
}

let portSearchTimer: ReturnType<typeof setTimeout> | null = null
watch(portKeywordInput, (val) => {
  if (portSearchTimer) clearTimeout(portSearchTimer)
  portSearchTimer = setTimeout(() => {
    portFilters.keyword = val.trim()
    portFilters.page = 1
    if (activeSubTab.value === 'ports') void fetchProjectPorts()
  }, 200)
})

watch(
  () => [
    portFilters.device_id,
    portFilters.room,
    portFilters.port_rate,
    portFilters.connector,
    portFilters.occupied,
    portFilters.tags.slice(),
    portFilters.tagMode
  ],
  () => {
    portFilters.page = 1
    if (activeSubTab.value === 'ports') void fetchProjectPorts()
  }
)

watch(
  () => activeSubTab.value,
  (tab) => {
    if (tab === 'ports') void fetchProjectPorts()
  }
)

watch(
  () => [store.devices, store.links, store.loadingProject],
  () => {
    if (activeSubTab.value === 'ports') void fetchProjectPorts()
  }
)

let portRequest = 0
onBeforeUnmount(() => {
  ++portRequest
  if (portSearchTimer) clearTimeout(portSearchTimer)
})

async function fetchProjectPorts() {
  const context = store.captureProjectContext()
  if (!context) return
  const request = ++portRequest
  loadingPorts.value = true
  try {
    const result = await api.listProjectInterfaces(context.projectId, {
      keyword: portFilters.keyword || undefined,
      device_id: portFilters.device_id || undefined,
      room: portFilters.room || undefined,
      port_rate: portFilters.port_rate || undefined,
      connector: portFilters.connector || undefined,
      occupied: (portFilters.occupied || undefined) as '' | 'free' | 'used' | undefined,
      tags: portFilters.tags.length ? [...portFilters.tags] : undefined,
      tag_mode: portFilters.tags.length ? portFilters.tagMode : undefined,
      page: portFilters.page,
      page_size: portFilters.page_size
    })
    if (request !== portRequest || !store.isProjectContextCurrent(context)) return
    portPage.value = result
  } catch (e: any) {
    if (request === portRequest && store.isProjectContextCurrent(context)) message.error(e?.message || '加载端口矩阵失败')
  } finally {
    if (request === portRequest) loadingPorts.value = false
  }
}

function onPortPageChange(p: number) {
  portFilters.page = p
  void fetchProjectPorts()
}

function onPortPageSizeChange(ps: number) {
  portFilters.page_size = ps
  portFilters.page = 1
  void fetchProjectPorts()
}

async function handlePortRowSwitchRate(row: ProjectInterfaceRow, rate: string) {
  const pid = store.currentProject?.id
  if (!pid || rate === row.port_rate) return
  const runSwitch = async (confirmLinked: boolean) => {
    const res = await api.switchInterfaceRate(pid, row.id, rate, confirmLinked)
    await Promise.all([fetchProjectPorts(), store.reloadProjectAll()])
    message.success(`${row.hostname} ${row.port_name} 已切换为 ${rate}`)
    if (res?.warnings?.length) {
      message.warning(`速率变更提示：${res.warnings[0]}`)
    }
  }
  try {
    await runSwitch(false)
  } catch (e: any) {
    if (e?.status === 409 && e?.data?.requires_confirm) {
      dialog.warning({
        title: '已连线端口速率切换保护',
        content: e.message,
        positiveText: '确认切换并复核链路',
        negativeText: '取消',
        onPositiveClick: async () => {
          try {
            await runSwitch(true)
          } catch (err2: any) {
            message.error(err2.message)
          }
        }
      })
      return
    }
    message.error(e?.message || '切换端口速率失败')
  }
}

const portColumns = computed<DataTableColumns<ProjectInterfaceRow>>(() => [
  {
    title: '设备主机名',
    key: 'hostname',
    width: 155,
    ellipsis: { tooltip: true },
    render: (row) =>
      h(
        'button',
        {
          class: 'host-link mono',
          onClick: () => void store.openInspector(row.device_id, 'ports')
        },
        row.hostname
      )
  },
  {
    title: '机房 / 机柜',
    key: 'loc',
    width: 135,
    ellipsis: { tooltip: true },
    render: (row) => `${row.room || '-'} / ${row.cabinet || '-'}`
  },
  {
    title: '槽位',
    key: 'slot_no',
    width: 68,
    align: 'center',
    render: (row) => row.slot_no || '-'
  },
  { title: '端口名称', key: 'port_name', width: 130, className: 'mono' },
  {
    title: '速率 / 切换',
    key: 'port_rate',
    width: 120,
    align: 'center',
    render: (row) => {
      const multi = row.supported_rates && row.supported_rates.length > 1
      if (!multi) return h(NTag, { size: 'tiny', bordered: false }, { default: () => row.port_rate || '-' })
      return h(
        NDropdown,
        {
          trigger: 'click',
          options: row.supported_rates.map((r) => ({ label: `${r}${r === row.port_rate ? ' (当前)' : ''}`, key: r })),
          onSelect: (r: string) => void handlePortRowSwitchRate(row, r)
        },
        {
          default: () =>
            h(
              NButton,
              { size: 'tiny', secondary: true, type: 'info' },
              { default: () => `${row.port_rate} ▾` }
            )
        }
      )
    }
  },
  { title: '封装', key: 'connector', width: 88, align: 'center' },
  {
    title: '端口角色',
    key: 'port_role',
    width: 88,
    align: 'center',
    render: (row) => row.port_role || '-'
  },
  {
    title: '占用状态',
    key: 'status',
    width: 92,
    align: 'center',
    render: (row) =>
      row.occupied_link_id
        ? h(NTag, { type: 'info', size: 'tiny', bordered: false }, { default: () => '已占用' })
        : h(NTag, { type: 'success', size: 'tiny', bordered: false }, { default: () => '空闲' })
  },
  {
    title: '对端设备与端口',
    key: 'peer_summary',
    minWidth: 220,
    ellipsis: { tooltip: true },
    render: (row) => {
      if (!row.peer_summary) return '-'
      if (row.peer_device_id) {
        return h(
          'button',
          {
            class: 'host-link mono',
            onClick: () => void store.openInspector(row.peer_device_id, 'info')
          },
          row.peer_summary
        )
      }
      return row.peer_summary
    }
  },
  {
    title: '用途',
    key: 'link_usage',
    width: 92,
    align: 'center',
    render: (row) =>
      row.link_usage
        ? h(NTag, { type: usageTagType(row.link_usage), size: 'tiny', bordered: false }, { default: () => row.link_usage })
        : '-'
  },
  {
    title: '操作',
    key: 'actions',
    width: 108,
    align: 'center',
    fixed: 'right',
    render: (row) =>
      row.occupied_link_id
        ? h(
            NButton,
            {
              text: true,
              type: 'error',
              size: 'small',
              onClick: () => softDeleteSingleLink(row.occupied_link_id!)
            },
            { default: () => '断开连线' }
          )
        : h(
            NButton,
            {
              text: true,
              type: 'primary',
              size: 'small',
              onClick: () => emit('create-link-from-port', { deviceId: row.device_id, interfaceId: row.id })
            },
            { default: () => '发起连线' }
          )
  }
])

// ===================== Subview 3: OOB Management Matrix =====================
interface OOBRow {
  device: ProjectDevice
  mgmtCount: number
  peersSummary: string
}
const oobKeyword = ref('')
const oobTags = ref<string[]>([])
const oobTagMode = ref<TagFilterMode>('any')
const oobOnlyMissing = ref(false)
const oobOnlyMissingIP = ref(false)
const oobPagination = reactive({ page: 1, pageSize: 50 })
const hasOOBFilters = computed(() => Boolean(oobKeyword.value.trim() || oobOnlyMissing.value || oobOnlyMissingIP.value || oobTags.value.length))
function resetOOBFilters() {
  oobKeyword.value = ''
  oobOnlyMissing.value = false
  oobOnlyMissingIP.value = false
  oobTags.value = []
  oobTagMode.value = 'any'
  oobPagination.page = 1
}

const oobRows = computed<OOBRow[]>(() => {
  const peerMap = new Map<string, string[]>()
  for (const l of store.links) {
    if (l.link_usage !== 'mgmt' && l.link_usage !== 'console') continue
    const sList = peerMap.get(l.src_device_id) || []
    sList.push(`[${l.link_usage}] ${l.src_port_name}→${l.dst_hostname}:${l.dst_port_name}`)
    peerMap.set(l.src_device_id, sList)

    const dList = peerMap.get(l.dst_device_id) || []
    dList.push(`[${l.link_usage}] ${l.dst_port_name}→${l.src_hostname}:${l.src_port_name}`)
    peerMap.set(l.dst_device_id, dList)
  }
  return store.devices.map((d) => {
    const peers = peerMap.get(d.id) || []
    return {
      device: d,
      mgmtCount: peers.length,
      peersSummary: peers.join('；')
    }
  })
})

const oobCoveredCount = computed(() => oobRows.value.filter((r) => r.mgmtCount > 0).length)
const filteredOOBRows = computed(() => {
  const kw = oobKeyword.value.trim().toLowerCase()
  return oobRows.value.filter((r) => {
    if (oobOnlyMissing.value && r.mgmtCount > 0) return false
    if (oobOnlyMissingIP.value && r.device.mgmt_ip.trim() !== '') return false
    if (!matchesDeviceTags(r.device.tags, oobTags.value, oobTagMode.value)) return false
    if (!kw) return true
    return (
      r.device.hostname.toLowerCase().includes(kw) ||
      r.device.mgmt_ip.toLowerCase().includes(kw) ||
      r.device.room.toLowerCase().includes(kw)
    )
  })
})

const pagedOOBRows = computed(() => {
  const start = (oobPagination.page - 1) * oobPagination.pageSize
  return filteredOOBRows.value.slice(start, start + oobPagination.pageSize)
})

watch(() => [filteredOOBRows.value.length, oobPagination.pageSize], () => {
  const maxPage = Math.max(1, Math.ceil(filteredOOBRows.value.length / oobPagination.pageSize))
  if (oobPagination.page > maxPage) oobPagination.page = maxPage
})

watch([() => store.currentProject?.id, () => store.projectEpoch], () => {
  ++portRequest
  if (portSearchTimer) clearTimeout(portSearchTimer)
  linkFilters.tags = []
  linkFilters.tagMode = 'any'
  linkFilters.tagScope = 'either'
  selectedLinkIds.value = []
  resetPortFilters()
  oobTags.value = []
  oobTagMode.value = 'any'
  loadingPorts.value = false
  portPage.value = {
    items: [],
    total: 0,
    free_count: 0,
    page: 1,
    page_size: portFilters.page_size,
    available_rates: [],
    available_connectors: []
  }
}, { flush: 'sync' })

const oobColumns: DataTableColumns<OOBRow> = [
  {
    title: '设备名称',
    key: 'hostname',
    minWidth: 155,
    render: (r) =>
      h(
        'button',
        {
          class: 'host-link mono',
          onClick: () => void store.openInspector(r.device.id, 'info')
        },
        r.device.hostname
      )
  },
  {
    title: '机房 / 机柜',
    key: 'loc',
    width: 145,
    render: (r) => `${r.device.room || '-'} / ${r.device.cabinet || '-'}`
  },
  { title: '网络层级', key: 'tier', width: 95, align: 'center', render: (r) => r.device.tier || '-' },
  { title: '管理 IP', key: 'mgmt_ip', width: 138, className: 'mono', render: (r) => r.device.mgmt_ip || '-' },
  {
    title: '带外覆盖状态',
    key: 'covered',
    width: 115,
    align: 'center',
    render: (r) =>
      r.mgmtCount > 0
        ? h(NTag, { type: 'success', size: 'small', bordered: false }, { default: () => `已覆盖 (${r.mgmtCount})` })
        : h(NTag, { type: 'warning', size: 'small', bordered: false }, { default: () => '未接入带外' })
  },
  { title: '带外接入对端详情', key: 'peersSummary', minWidth: 240, ellipsis: { tooltip: true }, render: (r) => r.peersSummary || '-' },
  {
    title: '快捷操作',
    key: 'action',
    width: 115,
    align: 'center',
    render: (r) =>
      h(
        NButton,
        { text: true, type: 'primary', size: 'small', onClick: () => emit('create-mgmt-link', r.device.id) },
        { default: () => '建管理连线' }
      )
  }
]

// ===================== Export & Intent Consumption =====================
async function exportCurrentTabXLSX() {
  if (!store.currentProject) return
  exportingTab.value = true
  try {
    const flt: TableExportQuery = {}
    if (activeSubTab.value === 'links') {
      if (linkFilters.keyword.trim()) flt.keyword = linkFilters.keyword.trim()
      if (linkFilters.usage) flt.usage = linkFilters.usage
      if (linkFilters.spaceType) flt.space_type = linkFilters.spaceType
      if (linkFilters.onlyMissingLength) flt.only_missing_length = true
      if (linkFilters.onlyMediaWarning) flt.only_media_warning = true
      if (linkFilters.tags.length) {
        flt.tags = [...linkFilters.tags]
        flt.tag_mode = linkFilters.tagMode
        flt.link_tag_scope = linkFilters.tagScope
      }
    } else if (activeSubTab.value === 'ports') {
      if (portFilters.keyword.trim()) flt.keyword = portFilters.keyword.trim()
      if (portFilters.device_id) flt.device_id = portFilters.device_id
      if (portFilters.room) flt.room = portFilters.room
      if (portFilters.port_rate) flt.port_rate = portFilters.port_rate
      if (portFilters.connector) flt.connector = portFilters.connector
      if (portFilters.occupied) flt.occupied = portFilters.occupied
      if (portFilters.tags.length) {
        flt.tags = [...portFilters.tags]
        flt.tag_mode = portFilters.tagMode
      }
    } else if (activeSubTab.value === 'oob') {
      if (oobOnlyMissing.value) flt.oob_only_missing = true
      if (oobOnlyMissingIP.value) flt.oob_only_missing_ip = true
      if (oobTags.value.length) {
        flt.tags = [...oobTags.value]
        flt.tag_mode = oobTagMode.value
      }
      if (oobKeyword.value.trim()) flt.keyword = oobKeyword.value.trim()
    }
    await api.exportTableXLSX(store.currentProject.id, activeSubTab.value, flt)
    message.success('当前台账页签已导出为 .xlsx 文件')
  } catch (e: any) {
    message.error(e.message)
  } finally {
    exportingTab.value = false
  }
}

function applyIntentNow() {
  if (store.activeView !== 'links' || !store.pendingIntent) return
  const intent = store.consumeViewIntent()
  if (!intent) return

  if (intent.linkSubTab) {
    activeSubTab.value = intent.linkSubTab
  }
  if (intent.onlyMissingLength) {
    activeSubTab.value = 'links'
    linkFilters.onlyMissingLength = true
  }
  if (intent.onlyMediaWarning) {
    activeSubTab.value = 'links'
    linkFilters.onlyMediaWarning = true
  }
  if (intent.deviceFilterId) {
    if (activeSubTab.value === 'ports') {
      portFilters.device_id = intent.deviceFilterId
      portFilters.page = 1
      void fetchProjectPorts()
    } else if (activeSubTab.value === 'oob') {
      const dev = store.devices.find((d) => d.id === intent.deviceFilterId)
      if (dev) oobKeyword.value = dev.hostname
    }
  }
  if (intent.focusDeviceId) {
    const dev = store.devices.find((d) => d.id === intent.focusDeviceId)
    if (dev) {
      if (activeSubTab.value === 'oob') oobKeyword.value = dev.hostname
      else if (activeSubTab.value === 'ports') {
        portFilters.device_id = dev.id
        portFilters.page = 1
        void fetchProjectPorts()
      } else {
        linkFilters.keyword = dev.hostname
      }
    }
  }
  if (intent.openEditLinkId) {
    const lnk = store.links.find((l) => l.id === intent.openEditLinkId)
    if (lnk) emit('edit-link', lnk)
  }
  if (intent.openBatchLengthModal) {
    const targetIds = intent.onlyMissingLength
      ? store.links.filter((l) => l.cable_length === null).map((l) => l.id)
      : [...selectedLinkIds.value]
    emit('batch-length-selected', targetIds)
  }
  if (intent.openBatchLinkModal) {
    emit('create-link')
  }
}

watch(
  () => [store.activeView, store.pendingIntent] as const,
  () => applyIntentNow(),
  { immediate: true }
)

onMounted(() => {
  applyIntentNow()
})
</script>

<style scoped>
.lm-shell {
  flex: 1;
  min-width: 0;
  min-height: 0;
  height: 100%;
  display: flex;
  flex-direction: column;
  background: #ffffff;
  overflow: hidden;
}
.lm-row1 {
  min-height: 44px;
  padding: 6px 12px;
  flex-wrap: wrap;
  background: #f8fafc;
  border-bottom: 1px solid #e2e8f0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.subview-pills {
  display: flex;
  align-items: center;
  gap: 6px;
}
.sub-pill {
  height: 28px;
  padding: 0 10px;
  border: 1px solid #e2e8f0;
  background: #ffffff;
  color: #334155;
  border-radius: 6px;
  font-size: 12px;
  font-weight: 500;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  cursor: pointer;
  transition: all 0.14s;
}
.sub-pill:hover {
  border-color: #cbd5e1;
  background: #f1f5f9;
}
.sub-pill.active {
  background: #eff6ff;
  border-color: #3b82f6;
  color: #1d4ed8;
  font-weight: 600;
}
.sub-count {
  font-size: 11px;
  padding: 0 5px;
  border-radius: 999px;
  background: rgba(15, 23, 42, 0.06);
  color: #475569;
}
.sub-pill.active .sub-count {
  background: #dbeafe;
  color: #1d4ed8;
}
.sub-warn {
  font-size: 10.5px;
  padding: 0 5px;
  border-radius: 999px;
  background: #fef3c7;
  color: #b45309;
  font-weight: 600;
}
.row1-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}
.lm-row2 {
  min-height: 40px;
  padding: 6px 12px;
  flex-wrap: wrap;
  background: #ffffff;
  border-bottom: 1px solid #e2e8f0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.lm-row2.batch-active {
  background: #eff6ff;
  border-bottom-color: #bfdbfe;
}
.filter-controls,
.batch-left,
.batch-right {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.filter-controls {
  flex-wrap: wrap;
}
.batch-count {
  color: #1d4ed8;
  font-size: 12.5px;
}
.row2-stat {
  font-size: 12px;
  color: #64748b;
  flex-shrink: 0;
}
.lm-table-wrap {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.lm-table {
  height: 100%;
}
.lm-table :deep(.n-data-table-thead .n-data-table-th) {
  height: 36px;
  padding: 6px 8px;
  font-size: 12px;
  background: #f8fafc;
}
.lm-table :deep(.n-data-table-tbody .n-data-table-td) {
  height: 36px;
  padding: 5px 8px;
  font-size: 12px;
}
.lm-footer {
  height: 32px;
  min-height: 32px;
  padding: 0 12px;
  background: #f8fafc;
  border-top: 1px solid #e2e8f0;
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.footer-info {
  font-size: 11.5px;
  color: #64748b;
}
:deep(.host-link) {
  background: transparent;
  border: none;
  padding: 0;
  color: #2563eb;
  font-weight: 600;
  font-size: 12px;
  cursor: pointer;
  text-align: left;
}
:deep(.host-link:hover) {
  text-decoration: underline;
}
:deep(.inline-len-input) {
  width: 72px;
  height: 24px;
  border: 1px solid #cbd5e1;
  border-radius: 4px;
  padding: 0 6px;
  font-size: 12px;
  text-align: center;
  background: #ffffff;
}
:deep(.inline-len-input.empty) {
  border-color: #f59e0b;
  background: #fffbeb;
}
:deep(.yes-cab) {
  color: #0284c7;
  font-weight: 600;
}
:deep(.yes-room) {
  color: #d97706;
  font-weight: 700;
}
</style>
