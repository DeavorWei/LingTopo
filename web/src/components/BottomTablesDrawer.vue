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

        <button
          class="pill-btn"
          :class="{ active: activeTab === 'oob' }"
          @click="switchTab('oob')"
        >
          <ShieldAlert :size="13" />
          <span>带外管理覆盖</span>
          <span class="pill-count tabular-nums">{{ oobCoveredCount }}/{{ store.devices.length }}</span>
        </button>
      </div>

      <div class="drawer-right-tools">
        <template v-if="!collapsed && activeTab === 'links'">
          <n-select
            v-model:value="linkUsageFilter"
            :options="linkUsageFilterOptions"
            size="small"
            clearable
            placeholder="全部用途"
            style="width: 120px"
          />
          <n-input
            v-model:value="linkSearch"
            size="small"
            clearable
            placeholder="过滤设备/机房/端口..."
            style="width: 145px"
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
            批量改连线 ({{ selectedLinkIds.length }})
          </n-button>
          <n-button
            v-if="selectedLinkIds.length > 0"
            size="small"
            secondary
            type="error"
            :loading="batchDeletingLinks"
            @click="confirmBatchDeleteLinks"
          >
            批量删除 ({{ selectedLinkIds.length }})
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
          <n-button
            v-if="selectedDeviceRowIds.length > 0"
            size="small"
            secondary
            type="primary"
            @click="openBatchDevUpdateModal"
          >
            批量修改设备 ({{ selectedDeviceRowIds.length }})
          </n-button>
          <n-button
            v-if="selectedDeviceRowIds.length > 0"
            size="small"
            secondary
            type="error"
            :loading="batchDeletingDevices"
            @click="confirmBatchDeleteDevices"
          >
            批量删除 ({{ selectedDeviceRowIds.length }})
          </n-button>
          <n-button size="small" secondary @click="openAllocateIPModal(false)">
            自动分配管理 IP
          </n-button>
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

        <template v-if="!collapsed && activeTab === 'oob'">
          <n-button size="small" secondary @click="openAllocateIPModal(false)">
            自动分配管理 IP
          </n-button>
          <n-checkbox v-model:checked="oobOnlyMissing" size="small">仅显示未接入带外</n-checkbox>
        </template>

        <n-tooltip v-if="!collapsed" trigger="hover">
          <template #trigger>
            <n-button size="small" secondary :loading="exportingTab" @click="exportCurrentTabXLSX">
              <template #icon><Download :size="13" /></template>
              导出 .xlsx
            </n-button>
          </template>
          将当前页签数据导出为 .xlsx 表格
        </n-tooltip>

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
        v-model:checked-row-keys="selectedDeviceRowIds"
        :columns="deviceColumns"
        :data="filteredDevices"
        :row-key="(r: ProjectDevice) => r.id"
        size="small"
        striped
        :bordered="true"
        :scroll-x="1440"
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

      <!-- Tab 5: C8 Out-of-Band Management Coverage -->
      <n-data-table
        v-if="activeTab === 'oob'"
        :columns="oobColumns"
        :data="filteredOOBRows"
        :row-key="(r: OOBRow) => r.device.id"
        size="small"
        striped
        :bordered="true"
        :max-height="tableBodyMaxHeight"
        flex-height
        style="height: 100%"
      />
    </div>

    <!-- Batch Edit Selected Devices Modal -->
    <n-modal v-model:show="batchDevModalVisible" preset="card" :title="`批量修改选中的 ${selectedDeviceRowIds.length} 台设备`" style="width: min(560px, 94vw)">
      <n-form label-placement="top" size="small">
        <n-grid :cols="2" :x-gap="12">
          <n-form-item-gi>
            <template #label><n-checkbox v-model:checked="batchDevForm.applyRegion">修改区域</n-checkbox></template>
            <n-select v-model:value="batchDevForm.region" :disabled="!batchDevForm.applyRegion" :options="regionOptions" filterable tag clearable />
          </n-form-item-gi>
          <n-form-item-gi>
            <template #label><n-checkbox v-model:checked="batchDevForm.applyRoom">修改机房</n-checkbox></template>
            <n-select v-model:value="batchDevForm.room" :disabled="!batchDevForm.applyRoom" :options="roomOptions" filterable tag clearable />
          </n-form-item-gi>
          <n-form-item-gi>
            <template #label><n-checkbox v-model:checked="batchDevForm.applyCabinet">修改机柜</n-checkbox></template>
            <n-input v-model:value="batchDevForm.cabinet" :disabled="!batchDevForm.applyCabinet" placeholder="如 A02" clearable />
          </n-form-item-gi>
          <n-form-item-gi>
            <template #label><n-checkbox v-model:checked="batchDevForm.applyRole">修改角色</n-checkbox></template>
            <n-input v-model:value="batchDevForm.role" :disabled="!batchDevForm.applyRole" placeholder="如 接入交换机" clearable />
          </n-form-item-gi>
          <n-form-item-gi>
            <template #label><n-checkbox v-model:checked="batchDevForm.applyTier">修改网络层级</n-checkbox></template>
            <n-select v-model:value="batchDevForm.tier" :disabled="!batchDevForm.applyTier" :options="tierOptions" clearable />
          </n-form-item-gi>
          <n-form-item-gi>
            <template #label><n-checkbox v-model:checked="batchDevForm.applyStatus">修改状态</n-checkbox></template>
            <n-select v-model:value="batchDevForm.status" :disabled="!batchDevForm.applyStatus" :options="statusOptions" />
          </n-form-item-gi>
        </n-grid>
      </n-form>
      <template #footer>
        <div class="modal-footer-end">
          <n-button @click="batchDevModalVisible = false">取消</n-button>
          <n-button type="primary" :loading="savingBatchDev" @click="submitBatchDevUpdate">确认批量修改</n-button>
        </div>
      </template>
    </n-modal>

    <!-- Auto-allocate Mgmt IP Modal -->
    <n-modal v-model:show="allocIPVisible" preset="card" title="自动顺序分配设备管理 IP" style="width: min(480px, 92vw)">
      <n-form :model="allocIPForm" label-placement="top" @submit.prevent="submitAllocateMgmtIP">
        <n-form-item label="目标管理网段 CIDR" required>
          <n-input v-model:value="allocIPForm.cidr" placeholder="如 10.10.0.0/24" />
        </n-form-item>
        <n-form-item label="起始 IP (选填，默认从网段第一个可用主机开始)">
          <n-input v-model:value="allocIPForm.start_ip" placeholder="如 10.10.0.10" clearable />
        </n-form-item>
        <n-form-item :show-feedback="false">
          <n-checkbox v-model:checked="allocIPForm.overwrite">
            覆盖已有管理 IP（默认跳过已配置 IP 的设备与退网设备）
          </n-checkbox>
        </n-form-item>
      </n-form>
      <template #footer>
        <div class="modal-footer-end">
          <n-button @click="allocIPVisible = false">取消</n-button>
          <n-button type="primary" :loading="allocatingIP" @click="submitAllocateMgmtIP">立即分配</n-button>
        </div>
      </template>
    </n-modal>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, h, watch } from 'vue'
import {
  NInput,
  NButton,
  NDataTable,
  NTag,
  NTooltip,
  NSelect,
  NCheckbox,
  NModal,
  NForm,
  NFormItem,
  NFormItemGi,
  NGrid,
  useMessage,
  useDialog,
  useNotification,
  type DataTableColumns
} from 'naive-ui'
import {
  Server,
  Cable,
  Cpu,
  Route,
  ShieldAlert,
  Download,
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
  DeviceStatus,
  OpticsBOMItem,
  OpticsDeviceDetailItem,
  ProjectDevice,
  ProjectLink
} from '@/types/models'

const emit = defineEmits<{
  (e: 'edit-device', dev: ProjectDevice): void
  (e: 'change-template', dev: ProjectDevice): void
  (e: 'config-chassis', dev: ProjectDevice): void
  (e: 'create-link'): void
  (e: 'create-mgmt-link', devId: string): void
  (e: 'edit-link', link: ProjectLink): void
  (e: 'batch-length-selected', ids: string[]): void
  (e: 'restore-topology'): void
  (e: 'focus-device', deviceId: string): void
}>()

const store = useWorkspaceStore()
const message = useMessage()
const dialog = useDialog()
const notification = useNotification()

const DRAWER_PREFS_KEY = 'lingtopo_drawer_prefs_v1'
function loadDrawerPrefs() {
  if (typeof window === 'undefined') return { tab: 'links' as const, collapsed: false, height: 270 }
  try {
    const raw = window.localStorage.getItem(DRAWER_PREFS_KEY)
    if (!raw) return { tab: 'links' as const, collapsed: false, height: 270 }
    const p = JSON.parse(raw)
    return {
      tab: (['devices', 'links', 'optics', 'cables', 'oob'].includes(p.tab) ? p.tab : 'links') as
        | 'devices'
        | 'links'
        | 'optics'
        | 'cables'
        | 'oob',
      collapsed: !!p.collapsed,
      height: typeof p.height === 'number' && p.height >= 200 ? p.height : 270
    }
  } catch {
    return { tab: 'links' as const, collapsed: false, height: 270 }
  }
}
const initDrawerPrefs = loadDrawerPrefs()

const activeTab = ref<'devices' | 'links' | 'optics' | 'cables' | 'oob'>(initDrawerPrefs.tab)
const collapsed = ref(initDrawerPrefs.collapsed)
const drawerHeight = ref(initDrawerPrefs.height)
const deviceSearch = ref('')
const linkSearch = ref('')
const linkUsageFilter = ref<string | null>(null)
const oobOnlyMissing = ref(false)
const exportingTab = ref(false)
const selectedLinkIds = ref<string[]>([])
const selectedDeviceRowIds = ref<string[]>([])
const batchDeletingDevices = ref(false)
const batchDeletingLinks = ref(false)

const linkUsageFilterOptions = [
  { label: 'normal (业务)', value: 'normal' },
  { label: 'mgmt (带外管理)', value: 'mgmt' },
  { label: 'console (串口)', value: 'console' },
  { label: 'peer-link', value: 'peer-link' },
  { label: 'dad', value: 'dad' },
  { label: 'stack-link', value: 'stack-link' }
]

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

watch(
  () => store.devices,
  (list) => {
    const idSet = new Set(list.map((d) => d.id))
    selectedDeviceRowIds.value = selectedDeviceRowIds.value.filter((id) => idSet.has(id))
  }
)

watch(
  () => store.links,
  (list) => {
    const idSet = new Set(list.map((l) => l.id))
    selectedLinkIds.value = selectedLinkIds.value.filter((id) => idSet.has(id))
  }
)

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

function clearLinkSelection() {
  selectedLinkIds.value = []
}

defineExpose({ focusDevice, focusLink, clearLinkSelection })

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
  return store.links.filter((l) => {
    if (linkUsageFilter.value && l.link_usage !== linkUsageFilter.value) return false
    if (!kw) return true
    return (
      l.src_hostname.toLowerCase().includes(kw) ||
      l.dst_hostname.toLowerCase().includes(kw) ||
      l.src_room.toLowerCase().includes(kw) ||
      l.dst_room.toLowerCase().includes(kw) ||
      l.link_usage.toLowerCase().includes(kw) ||
      l.link_group.toLowerCase().includes(kw)
    )
  })
})

interface OOBRow {
  device: ProjectDevice
  mgmtCount: number
  peersSummary: string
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
const filteredOOBRows = computed(() =>
  oobOnlyMissing.value ? oobRows.value.filter((r) => r.mgmtCount === 0) : oobRows.value
)

async function exportCurrentTabXLSX() {
  if (!store.currentProject) return
  exportingTab.value = true
  try {
    const flt: { keyword?: string; usage?: string; oob_only_missing?: boolean } = {}
    if (activeTab.value === 'devices') {
      if (deviceSearch.value.trim()) flt.keyword = deviceSearch.value.trim()
    } else if (activeTab.value === 'links') {
      if (linkSearch.value.trim()) flt.keyword = linkSearch.value.trim()
      if (linkUsageFilter.value) flt.usage = linkUsageFilter.value
    } else if (activeTab.value === 'oob') {
      if (oobOnlyMissing.value) flt.oob_only_missing = true
    }
    await api.exportTableXLSX(store.currentProject.id, activeTab.value, flt)
    message.success('当前台账页签已导出为 .xlsx 文件')
  } catch (e: any) {
    message.error(e.message)
  } finally {
    exportingTab.value = false
  }
}

const batchDevModalVisible = ref(false)
const savingBatchDev = ref(false)
const batchDevForm = reactive<{
  applyRegion: boolean
  region: string | null
  applyRoom: boolean
  room: string | null
  applyCabinet: boolean
  cabinet: string
  applyRole: boolean
  role: string
  applyTier: boolean
  tier: string | null
  applyStatus: boolean
  status: DeviceStatus
}>({
  applyRegion: false,
  region: null,
  applyRoom: false,
  room: null,
  applyCabinet: false,
  cabinet: '',
  applyRole: false,
  role: '',
  applyTier: false,
  tier: null,
  applyStatus: false,
  status: 'new'
})

const regionOptions = computed(() => store.uniqueRegions.map((r) => ({ label: r, value: r })))
const roomOptions = computed(() => store.uniqueRooms.map((r) => ({ label: r, value: r })))
const tierOptions = [
  { label: '出口', value: '出口' },
  { label: '防火墙', value: '防火墙' },
  { label: '路由器', value: '路由器' },
  { label: '核心', value: '核心' },
  { label: '汇聚', value: '汇聚' },
  { label: '接入', value: '接入' },
  { label: 'TOR', value: 'TOR' },
  { label: '服务器', value: '服务器' },
  { label: '存储', value: '存储' }
]
const statusOptions: { label: string; value: DeviceStatus }[] = [
  { label: '新增 (新购)', value: 'new' },
  { label: '利旧 (现有)', value: 'reused' },
  { label: '搬迁', value: 'relocated' },
  { label: '替换退网', value: 'retired' }
]

function openBatchDevUpdateModal() {
  batchDevForm.applyRegion = false
  batchDevForm.applyRoom = false
  batchDevForm.applyCabinet = false
  batchDevForm.applyRole = false
  batchDevForm.applyTier = false
  batchDevForm.applyStatus = false
  batchDevModalVisible.value = true
}

async function submitBatchDevUpdate() {
  if (!store.currentProject || selectedDeviceRowIds.value.length === 0) return
  if (
    !batchDevForm.applyRegion &&
    !batchDevForm.applyRoom &&
    !batchDevForm.applyCabinet &&
    !batchDevForm.applyRole &&
    !batchDevForm.applyTier &&
    !batchDevForm.applyStatus
  ) {
    message.warning('请至少勾选一项要批量修改的字段')
    return
  }
  savingBatchDev.value = true
  try {
    const res = await api.batchUpdateDevices(store.currentProject.id, {
      device_ids: selectedDeviceRowIds.value,
      region: batchDevForm.applyRegion ? batchDevForm.region || '' : undefined,
      room: batchDevForm.applyRoom ? batchDevForm.room || '' : undefined,
      cabinet: batchDevForm.applyCabinet ? batchDevForm.cabinet : undefined,
      role: batchDevForm.applyRole ? batchDevForm.role : undefined,
      tier: batchDevForm.applyTier ? batchDevForm.tier || '' : undefined,
      status: batchDevForm.applyStatus ? batchDevForm.status : undefined
    })
    await store.reloadProjectAll()
    batchDevModalVisible.value = false
    selectedDeviceRowIds.value = []
    message.success(`已批量更新 ${res.updated_count} 台设备`)
    if (res.media_warnings?.length) {
      notification.warning({
        title: '跨机房介质核查提醒',
        content: res.media_warnings.join('；'),
        duration: 8000
      })
    }
  } catch (e: any) {
    message.error(e.message)
  } finally {
    savingBatchDev.value = false
  }
}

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
  { type: 'selection', width: 42 },
  {
    title: '#',
    key: 'seq',
    width: 48,
    align: 'center',
    render: (_row, index) => index + 1
  },
  { title: '区域', key: 'region', width: 110, sorter: 'default', ellipsis: { tooltip: true } },
  { title: '机房', key: 'room', width: 120, sorter: 'default', ellipsis: { tooltip: true } },
  { title: '机柜', key: 'cabinet', width: 85, sorter: 'default', align: 'center' },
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
    sorter: 'default',
    render: (row) => h('strong', { class: 'mono' }, row.hostname)
  },
  { title: '角色', key: 'role', width: 105, sorter: 'default', ellipsis: { tooltip: true } },
  {
    title: '层级',
    key: 'tier',
    width: 82,
    sorter: 'default',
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
    key: 'used_ports',
    width: 96,
    align: 'center',
    sorter: (a, b) => a.used_ports - b.used_ports,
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
    width: 245,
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
            type: 'info',
            size: 'small',
            onClick: (e: MouseEvent) => {
              e.stopPropagation()
              emit('change-template', row)
            }
          },
          { default: () => '换型' }
        ),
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
  { title: '源设备', key: 'src_hostname', width: 135, sorter: 'default', ellipsis: { tooltip: true } },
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
  { title: '目的设备', key: 'dst_hostname', width: 135, sorter: 'default', ellipsis: { tooltip: true } },
  { title: '目的接口', key: 'dst_port_name', width: 115, className: 'mono' },
  {
    title: '目模块',
    key: 'dst_optic_type',
    width: 145,
    ellipsis: { tooltip: true },
    render: (row) => row.dst_optic_type || '-'
  },
  { title: '逻辑组', key: 'link_group', width: 110, sorter: 'default', ellipsis: { tooltip: true } },
  {
    title: '链路用途',
    key: 'link_usage',
    width: 105,
    align: 'center',
    sorter: 'default',
    render: (row) =>
      h(NTag, { type: usageTagType(row.link_usage), size: 'small', bordered: false }, { default: () => row.link_usage })
  },
  { title: '光纤/线缆类型', key: 'fiber_type', minWidth: 155, sorter: 'default', ellipsis: { tooltip: true } },
  {
    title: '长度(m)',
    key: 'cable_length',
    width: 102,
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
  { title: '模块型号/规格', key: 'optic_type', minWidth: 180, sorter: 'default' },
  { title: '类别', key: 'module_class', width: 85, align: 'center', sorter: 'default' },
  { title: '速率', key: 'rate', width: 75, align: 'center', sorter: 'default' },
  { title: '数量(个)', key: 'total_count', width: 85, align: 'center', sorter: (a, b) => a.total_count - b.total_count, className: 'tabular-nums' },
  { title: '涉及机房', key: 'rooms_summary', minWidth: 120, ellipsis: { tooltip: true } }
]

const opticsDeviceColumns: DataTableColumns<OpticsDeviceDetailItem> = [
  { title: '机房', key: 'room', width: 120, sorter: 'default' },
  { title: '设备名称', key: 'hostname', width: 145, sorter: 'default' },
  { title: '模块型号', key: 'optic_type', minWidth: 170, sorter: 'default' },
  { title: '数量(个)', key: 'count', width: 80, align: 'center', sorter: (a, b) => a.count - b.count, className: 'tabular-nums' }
]

const cablePurchaseColumns: DataTableColumns<CablePurchaseBOMItem> = [
  { title: '光纤/网线/成品缆类型', key: 'fiber_type', minWidth: 180, sorter: 'default' },
  { title: '长度规格', key: 'length_label', width: 105, align: 'center', sorter: 'default' },
  { title: '空间场景', key: 'space_label', width: 105, align: 'center', sorter: 'default' },
  { title: '根数', key: 'count', width: 70, align: 'center', sorter: (a, b) => a.count - b.count, className: 'tabular-nums' },
  { title: '总米数', key: 'total_meters', width: 85, align: 'center', sorter: (a, b) => a.total_meters - b.total_meters, className: 'tabular-nums' }
]

const crossRouteColumns: DataTableColumns<CrossRoomRouteItem> = [
  { title: '本端机房', key: 'endpoint_a', minWidth: 110, sorter: 'default' },
  { title: '对端机房', key: 'endpoint_b', minWidth: 110, sorter: 'default' },
  { title: '线缆类型', key: 'fiber_type', minWidth: 130, ellipsis: { tooltip: true } },
  { title: '长度', key: 'length_label', width: 82, align: 'center' },
  { title: '主干根数', key: 'count', width: 78, align: 'center', sorter: (a, b) => a.count - b.count, className: 'tabular-nums' }
]

const crossCabinetColumns: DataTableColumns<CrossCabinetRouteItem> = [
  { title: '所属机房', key: 'room', width: 105, sorter: 'default', ellipsis: { tooltip: true } },
  { title: '机柜间路径', key: 'cabinet_pair', minWidth: 115, sorter: 'default' },
  { title: '线缆类型', key: 'fiber_type', minWidth: 130, ellipsis: { tooltip: true } },
  { title: '长度', key: 'length_label', width: 82, align: 'center' },
  { title: '根数', key: 'count', width: 65, align: 'center', sorter: (a, b) => a.count - b.count, className: 'tabular-nums' }
]

const oobColumns: DataTableColumns<OOBRow> = [
  { title: '设备名称', key: 'hostname', minWidth: 150, render: (r) => h('strong', { class: 'mono' }, r.device.hostname) },
  { title: '网络层级', key: 'tier', width: 95, align: 'center', render: (r) => r.device.tier || '-' },
  { title: '管理 IP', key: 'mgmt_ip', width: 135, className: 'mono', render: (r) => r.device.mgmt_ip || '-' },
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

const allocIPVisible = ref(false)
const allocatingIP = ref(false)
const allocIPForm = reactive({
  cidr: '10.0.0.0/24',
  start_ip: '',
  overwrite: false
})

function openAllocateIPModal(overwrite = false) {
  allocIPForm.cidr = store.projectSettings.mgmt_subnet_cidr?.trim() || '10.0.0.0/24'
  allocIPForm.start_ip = ''
  allocIPForm.overwrite = overwrite
  allocIPVisible.value = true
}

async function submitAllocateMgmtIP() {
  if (!store.currentProject) return
  if (!allocIPForm.cidr.trim()) {
    message.warning('请输入管理网段 CIDR')
    return
  }
  allocatingIP.value = true
  try {
    const res = await api.allocateMgmtIP(store.currentProject.id, {
      cidr: allocIPForm.cidr.trim(),
      start_ip: allocIPForm.start_ip.trim(),
      device_ids: selectedDeviceRowIds.value.length > 0 ? selectedDeviceRowIds.value : undefined,
      overwrite: allocIPForm.overwrite
    })
    await store.reloadProjectAll()
    allocIPVisible.value = false
    message.success(`管理 IP 分配完成：新增分配 ${res.assigned_count} 台，跳过 ${res.skipped_count} 台`)
  } catch (e: any) {
    message.error(e.message)
  } finally {
    allocatingIP.value = false
  }
}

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

async function confirmBatchDeleteDevices() {
  if (!store.currentProject || selectedDeviceRowIds.value.length === 0 || batchDeletingDevices.value) return
  const pid = store.currentProject.id
  const ids = [...selectedDeviceRowIds.value]
  batchDeletingDevices.value = true
  try {
    const prev = await api.previewBatchDeleteDevices(pid, ids)
    if (prev.device_count === 0) {
      selectedDeviceRowIds.value = []
      return
    }
    const sampleTxt = prev.device_hostnames_sample?.length
      ? `（如 ${prev.device_hostnames_sample.join('、')}${prev.device_count > prev.device_hostnames_sample.length ? ' 等' : ''}）`
      : ''
    dialog.warning({
      title: '批量删除设备确认',
      content: `即将删除选中的 ${prev.device_count} 台设备${sampleTxt}，其中 ${prev.devices_with_links} 台存在已建连线，共将级联清理 ${prev.affected_link_count} 条物理连线。删除后将作为同一批次存入回收站，支持一键整批恢复。`,
      positiveText: `确认删除 (${prev.device_count} 台)`,
      negativeText: '取消',
      onPositiveClick: async () => {
        try {
          const res = await api.batchDeleteDevices(pid, ids)
          selectedDeviceRowIds.value = []
          if (store.selectedDeviceId && ids.includes(store.selectedDeviceId)) {
            store.selectedDeviceId = null
          }
          await store.reloadProjectAll()
          const nRef = notification.info({
            title: '设备批量删除完成',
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
          message.error(err?.message || '批量删除设备失败')
        }
      }
    })
  } catch (e: any) {
    message.error(e?.message || '获取批量删除影响预览失败')
  } finally {
    batchDeletingDevices.value = false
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
