<template>
  <div class="bottom-drawer" :style="{ height: collapsed ? '42px' : `${drawerHeight}px` }">
    <div class="drawer-toolbar">
      <div class="tab-pills">
        <button
          class="pill-btn"
          :class="{ active: activeTab === 'devices' }"
          @click="switchTab('devices')"
        >
          <Server :size="13" />
          <span>设备位置台账</span>
          <span class="pill-count tabular-nums">{{ store.devices.length }}</span>
          <span v-if="store.uConflictCount > 0" class="badge-err tabular-nums">U冲突 {{ store.uConflictCount }}</span>
        </button>

        <button
          class="pill-btn"
          :class="{ active: activeTab === 'links' }"
          @click="switchTab('links')"
        >
          <Cable :size="13" />
          <span>物理端口连线表</span>
          <span class="pill-count tabular-nums">{{ store.links.length }}</span>
          <span v-if="store.bom.missing_length_count > 0" class="badge-warn tabular-nums">
            待填长 {{ store.bom.missing_length_count }}
          </span>
        </button>

        <button
          class="pill-btn"
          :class="{ active: activeTab === 'optics' }"
          @click="switchTab('optics')"
        >
          <Cpu :size="13" />
          <span>光模块 BOM</span>
          <span class="pill-count tabular-nums">{{ store.bom.total_optics_count }}</span>
        </button>

        <button
          class="pill-btn"
          :class="{ active: activeTab === 'cables' }"
          @click="switchTab('cables')"
        >
          <Route :size="13" />
          <span>线缆与跨机房统计</span>
          <span class="pill-count tabular-nums">{{ store.bom.cable_purchase.length }}</span>
        </button>
      </div>

      <div class="drawer-right-tools">
        <template v-if="!collapsed && activeTab === 'links'">
          <n-input
            v-model:value="linkSearch"
            size="small"
            clearable
            placeholder="过滤设备/机房/端口..."
            style="width: 155px"
          >
            <template #prefix><Search :size="13" class="text-muted" /></template>
          </n-input>
          <n-button
            v-if="selectedLinkIds.length > 0"
            size="small"
            secondary
            type="primary"
            @click="$emit('batch-length-selected', selectedLinkIds)"
          >
            批量设长度 ({{ selectedLinkIds.length }})
          </n-button>
          <n-button size="small" secondary type="primary" @click="$emit('restore-topology')">
            <template #icon><Network :size="14" /></template>
            连线表还原拓扑
          </n-button>
          <n-button size="small" type="primary" @click="$emit('create-link')">
            <template #icon><Plus :size="14" /></template>
            新增连线
          </n-button>
        </template>

        <template v-if="!collapsed && activeTab === 'devices'">
          <n-input
            v-model:value="deviceSearch"
            size="small"
            clearable
            placeholder="过滤设备/机房/机柜..."
            style="width: 155px"
          >
            <template #prefix><Search :size="13" class="text-muted" /></template>
          </n-input>
        </template>

        <n-tooltip trigger="hover">
          <template #trigger>
            <n-button size="small" quaternary @click="toggleHeight">
              <template #icon>
                <Minimize2 v-if="drawerHeight > 300" :size="14" />
                <Maximize2 v-else :size="14" />
              </template>
            </n-button>
          </template>
          {{ drawerHeight > 300 ? '恢复标准高度' : '加高表格视图' }}
        </n-tooltip>

        <n-button size="small" quaternary @click="collapsed = !collapsed">
          <template #icon>
            <ChevronUp v-if="collapsed" :size="15" />
            <ChevronDown v-else :size="15" />
          </template>
          {{ collapsed ? '展开台账' : '折叠' }}
        </n-button>
      </div>
    </div>

    <div v-show="!collapsed" class="drawer-content">
      <!-- Tab 1: Devices Table -->
      <n-data-table
        v-if="activeTab === 'devices'"
        :columns="deviceColumns"
        :data="filteredDevices"
        :row-key="(r: ProjectDevice) => r.id"
        size="small"
        striped
        :bordered="true"
        :scroll-x="1320"
        :max-height="tableBodyMaxHeight"
        :row-props="deviceRowProps"
        flex-height
        style="height: 100%"
      />

      <!-- Tab 2: Physical Links Matrix -->
      <n-data-table
        v-if="activeTab === 'links'"
        v-model:checked-row-keys="selectedLinkIds"
        :columns="linkColumns"
        :data="filteredLinks"
        :row-key="(r: ProjectLink) => r.id"
        size="small"
        striped
        :bordered="true"
        :scroll-x="1780"
        :max-height="tableBodyMaxHeight"
        flex-height
        style="height: 100%"
      />

      <!-- Tab 3: Optics BOM -->
      <div v-if="activeTab === 'optics'" class="bom-split">
        <div class="bom-col">
          <div class="bom-sub-title">表 4-1：光模块/光电模块总需求汇总</div>
          <n-data-table
            :columns="opticsTotalColumns"
            :data="store.bom.optics_totals"
            :row-key="(r: OpticsBOMItem, idx?: number) => `${r.optic_type}_${idx}`"
            size="small"
            striped
            :bordered="true"
            flex-height
            style="height: calc(100% - 26px)"
          />
        </div>
        <div class="bom-col">
          <div class="bom-sub-title">表 4-2：按机房与设备领料明细</div>
          <n-data-table
            :columns="opticsDeviceColumns"
            :data="store.bom.optics_by_device"
            :row-key="(r: OpticsDeviceDetailItem, idx?: number) => `${r.hostname}_${r.optic_type}_${idx}`"
            size="small"
            striped
            :bordered="true"
            flex-height
            style="height: calc(100% - 26px)"
          />
        </div>
      </div>

      <!-- Tab 4: Cables & Cross-Room/Cross-Cabinet BOM (G7) -->
      <div v-if="activeTab === 'cables'" class="bom-split-3">
        <div class="bom-col">
          <div class="bom-sub-title">表 5-1：线缆采购汇总表</div>
          <n-data-table
            :columns="cablePurchaseColumns"
            :data="store.bom.cable_purchase"
            :row-key="(r: CablePurchaseBOMItem, idx?: number) => `${r.fiber_type}_${r.length_label}_${idx}`"
            size="small"
            striped
            :bordered="true"
            flex-height
            style="height: calc(100% - 26px)"
          />
        </div>
        <div class="bom-col">
          <div class="bom-sub-title">表 5-2：跨区域/跨机房主干布线路由</div>
          <n-data-table
            :columns="crossRouteColumns"
            :data="store.bom.cross_room_routes"
            :row-key="(r: CrossRoomRouteItem, idx?: number) => `${r.endpoint_a}_${r.endpoint_b}_${idx}`"
            size="small"
            striped
            :bordered="true"
            flex-height
            style="height: calc(100% - 26px)"
          />
        </div>
        <div class="bom-col">
          <div class="bom-sub-title">表 5-3：同机房跨机柜布线统计</div>
          <n-data-table
            :columns="crossCabinetColumns"
            :data="store.bom.cross_cabinet_routes"
            :row-key="(r: CrossCabinetRouteItem, idx?: number) => `${r.room}_${r.cabinet_pair}_${idx}`"
            size="small"
            striped
            :bordered="true"
            flex-height
            style="height: calc(100% - 26px)"
          />
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, h, watch } from 'vue'
import { NInput, NButton, NDataTable, NTag, NTooltip, useMessage, useDialog, type DataTableColumns } from 'naive-ui'
import {
  Server,
  Cable,
  Cpu,
  Route,
  Search,
  Plus,
  ChevronUp,
  ChevronDown,
  Maximize2,
  Minimize2,
  Network
} from 'lucide-vue-next'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type {
  CablePurchaseBOMItem,
  CrossCabinetRouteItem,
  CrossRoomRouteItem,
  OpticsBOMItem,
  OpticsDeviceDetailItem,
  ProjectDevice,
  ProjectLink
} from '@/types/models'

const emit = defineEmits<{
  (e: 'edit-device', dev: ProjectDevice): void
  (e: 'config-chassis', dev: ProjectDevice): void
  (e: 'create-link'): void
  (e: 'edit-link', link: ProjectLink): void
  (e: 'batch-length-selected', ids: string[]): void
  (e: 'restore-topology'): void
  (e: 'focus-device', deviceId: string): void
}>()

const store = useWorkspaceStore()
const message = useMessage()
const dialog = useDialog()

const DRAWER_PREFS_KEY = 'lingtopo_drawer_prefs_v1'
function loadDrawerPrefs() {
  if (typeof window === 'undefined') return { tab: 'links' as const, collapsed: false, height: 270 }
  try {
    const raw = window.localStorage.getItem(DRAWER_PREFS_KEY)
    if (!raw) return { tab: 'links' as const, collapsed: false, height: 270 }
    const p = JSON.parse(raw)
    return {
      tab: (['devices', 'links', 'optics', 'cables'].includes(p.tab) ? p.tab : 'links') as 'devices' | 'links' | 'optics' | 'cables',
      collapsed: !!p.collapsed,
      height: typeof p.height === 'number' && p.height >= 200 ? p.height : 270
    }
  } catch {
    return { tab: 'links' as const, collapsed: false, height: 270 }
  }
}
const initDrawerPrefs = loadDrawerPrefs()

const activeTab = ref<'devices' | 'links' | 'optics' | 'cables'>(initDrawerPrefs.tab)
const collapsed = ref(initDrawerPrefs.collapsed)
const drawerHeight = ref(initDrawerPrefs.height)
const deviceSearch = ref('')
const linkSearch = ref('')
const selectedLinkIds = ref<string[]>([])

watch([activeTab, collapsed, drawerHeight], ([t, c, hVal]) => {
  if (typeof window !== 'undefined') {
    try {
      window.localStorage.setItem(DRAWER_PREFS_KEY, JSON.stringify({ tab: t, collapsed: c, height: hVal }))
    } catch {
      // ignore storage quota errors
    }
  }
})

const tableBodyMaxHeight = computed(() => Math.max(140, drawerHeight.value - 90))

function switchTab(tab: typeof activeTab.value) {
  activeTab.value = tab
  collapsed.value = false
}

function focusDevice(hostname: string) {
  activeTab.value = 'devices'
  collapsed.value = false
  deviceSearch.value = hostname || ''
}

function focusLink(keyword: string) {
  activeTab.value = 'links'
  collapsed.value = false
  linkSearch.value = keyword || ''
}

defineExpose({ focusDevice, focusLink })

function toggleHeight() {
  collapsed.value = false
  drawerHeight.value = drawerHeight.value > 300 ? 270 : 440
}

const filteredDevices = computed(() => {
  const kw = deviceSearch.value.trim().toLowerCase()
  if (!kw) return store.devices
  return store.devices.filter(
    (d) =>
      d.hostname.toLowerCase().includes(kw) ||
      d.room.toLowerCase().includes(kw) ||
      d.cabinet.toLowerCase().includes(kw) ||
      d.model.toLowerCase().includes(kw)
  )
})

const filteredLinks = computed(() => {
  const kw = linkSearch.value.trim().toLowerCase()
  if (!kw) return store.links
  return store.links.filter(
    (l) =>
      l.src_hostname.toLowerCase().includes(kw) ||
      l.dst_hostname.toLowerCase().includes(kw) ||
      l.src_room.toLowerCase().includes(kw) ||
      l.dst_room.toLowerCase().includes(kw) ||
      l.link_usage.toLowerCase().includes(kw) ||
      l.link_group.toLowerCase().includes(kw)
  )
})

function deviceRowProps(row: ProjectDevice) {
  return {
    style: 'cursor: pointer',
    onClick: () => {
      store.selectedDeviceId = row.id
      if (row.on_canvas) {
        emit('focus-device', row.id)
      }
    }
  }
}

function usageTagType(u: string): 'error' | 'warning' | 'success' | 'default' {
  if (u === 'peer-link') return 'error'
  if (u === 'dad') return 'warning'
  if (u === 'stack-link') return 'success'
  return 'default'
}

const deviceColumns = computed<DataTableColumns<ProjectDevice>>(() => [
  {
    title: '#',
    key: 'seq',
    width: 48,
    align: 'center',
    render: (_row, index) => index + 1
  },
  { title: '区域', key: 'region', width: 110, ellipsis: { tooltip: true } },
  { title: '机房', key: 'room', width: 120, ellipsis: { tooltip: true } },
  { title: '机柜', key: 'cabinet', width: 85, align: 'center' },
  {
    title: 'U位区间',
    key: 'u_range_text',
    width: 115,
    align: 'center',
    render: (row) => {
      if (row.u_conflict) {
        return h(
          NTag,
          { type: 'error', size: 'small', bordered: false, title: row.u_conflict_detail },
          { default: () => `冲突 ${row.u_range_text || ''}` }
        )
      }
      return h('span', { class: 'tabular-nums' }, `${row.u_range_text || '-'} (${row.u_height}U)`)
    }
  },
  {
    title: '设备名称',
    key: 'hostname',
    minWidth: 150,
    render: (row) => h('strong', { class: 'mono' }, row.hostname)
  },
  { title: '角色', key: 'role', width: 105, ellipsis: { tooltip: true } },
  {
    title: '层级',
    key: 'tier',
    width: 82,
    align: 'center',
    render: (row) => (row.tier ? h(NTag, { size: 'small', bordered: false }, { default: () => row.tier }) : '-')
  },
  {
    title: '状态',
    key: 'status',
    width: 86,
    align: 'center',
    render: (row) => {
      const map: Record<string, { label: string; type: 'info' | 'success' | 'warning' | 'error' }> = {
        new: { label: '新增', type: 'info' },
        reused: { label: '利旧', type: 'success' },
        relocated: { label: '搬迁', type: 'warning' },
        retired: { label: '退网', type: 'error' }
      }
      const meta = map[row.status || 'new'] || map.new
      return h(NTag, { type: meta.type, size: 'small', bordered: false }, { default: () => meta.label })
    }
  },
  { title: '序列号', key: 'serial_no', width: 130, className: 'mono', ellipsis: { tooltip: true } },
  { title: '设备型号', key: 'model', minWidth: 180, ellipsis: { tooltip: true } },
  {
    title: '端口占用',
    key: 'ports',
    width: 90,
    align: 'center',
    render: (row) => h('span', { class: 'tabular-nums' }, `${row.used_ports} / ${row.total_ports}`)
  },
  { title: '管理IP', key: 'mgmt_ip', width: 125, className: 'mono' },
  {
    title: '画布/板卡状态',
    key: 'canvas_status',
    width: 125,
    align: 'center',
    render: (row) => {
      if (row.form_factor === 'chassis' && !row.chassis_ready) {
        return h(NTag, { type: 'warning', size: 'small', bordered: false }, { default: () => '待配板卡' })
      }
      if (row.on_canvas) {
        return h(NTag, { type: 'success', size: 'small', bordered: false }, { default: () => '已在拓扑' })
      }
      return h(NTag, { size: 'small', bordered: false }, { default: () => '未入画布' })
    }
  },
  {
    title: '操作',
    key: 'actions',
    width: 200,
    align: 'center',
    fixed: 'right',
    render: (row) => {
      const btns = []
      if (row.form_factor === 'chassis') {
        btns.push(
          h(
            NButton,
            {
              text: true,
              type: 'warning',
              size: 'small',
              onClick: (e: MouseEvent) => {
                e.stopPropagation()
                emit('config-chassis', row)
              }
            },
            { default: () => '配板卡' }
          )
        )
      }
      if (!row.on_canvas && row.chassis_ready) {
        btns.push(
          h(
            NButton,
            {
              text: true,
              type: 'success',
              size: 'small',
              onClick: (e: MouseEvent) => {
                e.stopPropagation()
                putDeviceOnCanvas(row)
              }
            },
            { default: () => '放入画布' }
          )
        )
      }
      btns.push(
        h(
          NButton,
          {
            text: true,
            type: 'primary',
            size: 'small',
            onClick: (e: MouseEvent) => {
              e.stopPropagation()
              emit('edit-device', row)
            }
          },
          { default: () => '编辑' }
        ),
        h(
          NButton,
          {
            text: true,
            type: 'error',
            size: 'small',
            onClick: (e: MouseEvent) => {
              e.stopPropagation()
              removeDevice(row)
            }
          },
          { default: () => '删除' }
        )
      )
      return h('div', { style: 'display: flex; gap: 10px; justify-content: center;' }, btns)
    }
  }
])

const linkColumns = computed<DataTableColumns<ProjectLink>>(() => [
  { type: 'selection', width: 42 },
  {
    title: '#',
    key: 'seq',
    width: 46,
    align: 'center',
    render: (_row, index) => index + 1
  },
  {
    title: '源机房/机柜/U位',
    key: 'src_loc',
    width: 145,
    ellipsis: { tooltip: true },
    render: (row) => `${row.src_room || '-'} / ${row.src_cabinet || '-'} ${row.src_u_text || ''}`
  },
  { title: '源设备', key: 'src_hostname', width: 135, ellipsis: { tooltip: true } },
  { title: '源接口', key: 'src_port_name', width: 115, className: 'mono' },
  {
    title: '源模块',
    key: 'src_optic_type',
    width: 145,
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
  { title: '目的设备', key: 'dst_hostname', width: 135, ellipsis: { tooltip: true } },
  { title: '目的接口', key: 'dst_port_name', width: 115, className: 'mono' },
  {
    title: '目模块',
    key: 'dst_optic_type',
    width: 145,
    ellipsis: { tooltip: true },
    render: (row) => row.dst_optic_type || '-'
  },
  { title: '逻辑组', key: 'link_group', width: 110, ellipsis: { tooltip: true } },
  {
    title: '链路用途',
    key: 'link_usage',
    width: 105,
    align: 'center',
    render: (row) =>
      h(NTag, { type: usageTagType(row.link_usage), size: 'small', bordered: false }, { default: () => row.link_usage })
  },
  { title: '光纤/线缆类型', key: 'fiber_type', minWidth: 155, ellipsis: { tooltip: true } },
  {
    title: '长度(m)',
    key: 'cable_length',
    width: 102,
    align: 'center',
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
    width: 78,
    align: 'center',
    render: (row) => h('span', { class: { 'yes-cab': row.is_cross_cabinet === '是' } }, row.is_cross_cabinet)
  },
  {
    title: '跨机房',
    key: 'is_cross_room',
    width: 74,
    align: 'center',
    render: (row) => h('span', { class: { 'yes-room': row.is_cross_room === '是' } }, row.is_cross_room)
  },
  {
    title: '操作',
    key: 'actions',
    width: 105,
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
          { text: true, type: 'error', size: 'small', onClick: () => removeLink(row) },
          { default: () => '删除' }
        )
      ])
  }
])

const opticsTotalColumns: DataTableColumns<OpticsBOMItem> = [
  { title: '#', key: 'seq', width: 48, align: 'center', render: (_r, i) => i + 1 },
  { title: '模块型号/规格', key: 'optic_type', minWidth: 180 },
  { title: '类别', key: 'module_class', width: 85, align: 'center' },
  { title: '速率', key: 'rate', width: 75, align: 'center' },
  { title: '数量(个)', key: 'total_count', width: 85, align: 'center', className: 'tabular-nums' },
  { title: '涉及机房', key: 'rooms_summary', minWidth: 120, ellipsis: { tooltip: true } }
]

const opticsDeviceColumns: DataTableColumns<OpticsDeviceDetailItem> = [
  { title: '机房', key: 'room', width: 120 },
  { title: '设备名称', key: 'hostname', width: 145 },
  { title: '模块型号', key: 'optic_type', minWidth: 170 },
  { title: '数量(个)', key: 'count', width: 80, align: 'center', className: 'tabular-nums' }
]

const cablePurchaseColumns: DataTableColumns<CablePurchaseBOMItem> = [
  { title: '光纤/网线/成品缆类型', key: 'fiber_type', minWidth: 180 },
  { title: '长度规格', key: 'length_label', width: 105, align: 'center' },
  { title: '空间场景', key: 'space_label', width: 105, align: 'center' },
  { title: '根数', key: 'count', width: 70, align: 'center', className: 'tabular-nums' },
  { title: '总米数', key: 'total_meters', width: 85, align: 'center', className: 'tabular-nums' }
]

const crossRouteColumns: DataTableColumns<CrossRoomRouteItem> = [
  { title: '本端机房', key: 'endpoint_a', minWidth: 110 },
  { title: '对端机房', key: 'endpoint_b', minWidth: 110 },
  { title: '线缆类型', key: 'fiber_type', minWidth: 130, ellipsis: { tooltip: true } },
  { title: '长度', key: 'length_label', width: 82, align: 'center' },
  { title: '主干根数', key: 'count', width: 78, align: 'center', className: 'tabular-nums' }
]

const crossCabinetColumns: DataTableColumns<CrossCabinetRouteItem> = [
  { title: '所属机房', key: 'room', width: 105, ellipsis: { tooltip: true } },
  { title: '机柜间路径', key: 'cabinet_pair', minWidth: 115 },
  { title: '线缆类型', key: 'fiber_type', minWidth: 130, ellipsis: { tooltip: true } },
  { title: '长度', key: 'length_label', width: 82, align: 'center' },
  { title: '根数', key: 'count', width: 65, align: 'center', className: 'tabular-nums' }
]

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

async function putDeviceOnCanvas(dev: ProjectDevice) {
  if (!store.currentProject) return
  const placed = store.devices.filter((d) => d.on_canvas)
  const maxRight = placed.length > 0 ? Math.max(...placed.map((d) => d.canvas_x + 190)) : 0
  const x = dev.canvas_x > 0 ? dev.canvas_x : maxRight > 0 ? maxRight + 130 : 120
  const y = dev.canvas_y > 0 ? dev.canvas_y : 120
  try {
    await api.patchPositions(store.currentProject.id, [
      { id: dev.id, on_canvas: true, canvas_x: x, canvas_y: y }
    ])
    await store.reloadProjectAll()
    message.success(`设备 [${dev.hostname}] 已放入拓扑画布`)
  } catch (e: any) {
    message.error(e.message)
  }
}

function removeDevice(dev: ProjectDevice) {
  if (!store.currentProject) return
  dialog.warning({
    title: '删除设备',
    content: `确认删除设备 [${dev.hostname}] 及其关联的 ${dev.used_ports} 条连线吗？`,
    positiveText: '确认删除',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        await api.deleteDevice(store.currentProject!.id, dev.id)
        await store.reloadProjectAll()
        message.success('设备已删除')
      } catch (e: any) {
        message.error(e.message)
      }
    }
  })
}

async function removeLink(lnk: ProjectLink) {
  if (!store.currentProject) return
  try {
    await api.deleteLink(store.currentProject.id, lnk.id)
    await store.reloadProjectAll()
    message.success('连线已删除，两端端口已释放')
  } catch (e: any) {
    message.error(e.message)
  }
}
</script>

<style scoped>
.bottom-drawer {
  background: #ffffff;
  border-top: 1px solid var(--lt-border-strong);
  display: flex;
  flex-direction: column;
  transition: height 0.16s ease;
  z-index: 10;
  box-shadow: 0 -2px 10px rgba(15, 23, 42, 0.04);
}

.drawer-toolbar {
  height: 42px;
  min-height: 42px;
  background: #f8fafc;
  border-bottom: 1px solid var(--lt-border);
  padding: 0 12px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
}

.tab-pills {
  display: flex;
  gap: 4px;
  flex-shrink: 0;
}

.pill-btn {
  border: 1px solid transparent;
  background: transparent;
  color: #475569;
  font-size: 12px;
  font-weight: 500;
  padding: 4px 8px;
  border-radius: 7px;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  white-space: nowrap;
  flex-shrink: 0;
  transition: all 0.14s;
}

.pill-btn:hover {
  background: #e2e8f0;
  color: #0f172a;
}

.pill-btn.active {
  background: #ffffff;
  color: #2563eb;
  border-color: #cbd5e1;
  font-weight: 600;
  box-shadow: 0 1px 2px rgba(15, 23, 42, 0.06);
}

.pill-count {
  font-size: 11px;
  padding: 0 6px;
  border-radius: 999px;
  background: #f1f5f9;
  color: #475569;
}

.pill-btn.active .pill-count {
  background: #eff6ff;
  color: #2563eb;
}

.badge-err {
  background: #dc2626;
  color: #fff;
  border-radius: 999px;
  padding: 1px 6px;
  font-size: 10.5px;
}

.badge-warn {
  background: #d97706;
  color: #fff;
  border-radius: 999px;
  padding: 1px 6px;
  font-size: 10.5px;
}

.drawer-right-tools {
  display: flex;
  align-items: center;
  gap: 8px;
}

.text-muted {
  color: #94a3b8;
}

.drawer-content {
  flex: 1;
  overflow: hidden;
  padding: 8px;
  min-height: 0;
}

:deep(.inline-len-input) {
  width: 78px;
  border: 1px solid #cbd5e1;
  border-radius: 5px;
  padding: 2px 6px;
  text-align: center;
  font-size: 12px;
  font-family: var(--lt-mono);
  outline: none;
  transition: border-color 0.15s;
}

:deep(.inline-len-input:focus) {
  border-color: #2563eb;
}

:deep(.inline-len-input.empty) {
  background: #fffbeb;
  border-color: #f59e0b;
}

:deep(.yes-room) {
  color: #dc2626;
  font-weight: 700;
}

:deep(.yes-cab) {
  color: #d97706;
  font-weight: 700;
}

.bom-split {
  display: flex;
  gap: 12px;
  height: 100%;
}

.bom-split-3 {
  display: flex;
  gap: 10px;
  height: 100%;
}

.bom-col {
  flex: 1;
  height: 100%;
  overflow: hidden;
}

.bom-sub-title {
  font-size: 12.5px;
  font-weight: 600;
  color: #0f172a;
  margin-bottom: 6px;
}
</style>
