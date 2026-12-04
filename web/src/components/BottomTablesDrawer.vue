<template>
  <div class="bottom-drawer" :style="{ height: collapsed ? '42px' : `${drawerHeight}px` }">
    <div class="drawer-toolbar">
      <div class="tab-pills">
        <button
          class="pill-btn"
          title="前往独立设备管理视图"
          @click="$emit('goto-devices')"
        >
          <Server :size="13" />
          <span>设备管理 (Alt+2) →</span>
          <span class="pill-count tabular-nums">{{ store.devices.length }}</span>
          <span v-if="store.uConflictCount > 0" class="badge-err tabular-nums">U冲突 {{ store.uConflictCount }}</span>
        </button>

        <button
          class="pill-btn"
          title="前往独立连线与端口矩阵视图"
          @click="$emit('goto-links')"
        >
          <Cable :size="13" />
          <span>连线端口 (Alt+3) →</span>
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
      <!-- Tab 1: Optics BOM -->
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
import { ref, watch } from 'vue'
import {
  NButton,
  NDataTable,
  NTooltip,
  useMessage,
  type DataTableColumns
} from 'naive-ui'
import {
  Server,
  Cable,
  Cpu,
  Route,
  Download,
  ChevronUp,
  ChevronDown,
  Maximize2,
  Minimize2
} from 'lucide-vue-next'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type {
  CablePurchaseBOMItem,
  CrossCabinetRouteItem,
  CrossRoomRouteItem,
  OpticsBOMItem,
  OpticsDeviceDetailItem
} from '@/types/models'

defineEmits<{
  (e: 'goto-devices'): void
  (e: 'goto-links'): void
}>()

const store = useWorkspaceStore()
const message = useMessage()

const DRAWER_PREFS_KEY = 'lingtopo_drawer_prefs_v2'
function loadDrawerPrefs() {
  if (typeof window === 'undefined') return { tab: 'optics' as const, collapsed: false, height: 270 }
  try {
    const raw = window.localStorage.getItem(DRAWER_PREFS_KEY)
    if (!raw) return { tab: 'optics' as const, collapsed: false, height: 270 }
    const p = JSON.parse(raw)
    return {
      tab: (['optics', 'cables'].includes(p.tab) ? p.tab : 'optics') as 'optics' | 'cables',
      collapsed: !!p.collapsed,
      height: typeof p.height === 'number' && p.height >= 200 ? p.height : 270
    }
  } catch {
    return { tab: 'optics' as const, collapsed: false, height: 270 }
  }
}
const initDrawerPrefs = loadDrawerPrefs()

const activeTab = ref<'optics' | 'cables'>(initDrawerPrefs.tab)
const collapsed = ref(initDrawerPrefs.collapsed)
const drawerHeight = ref(initDrawerPrefs.height)
const exportingTab = ref(false)

watch([activeTab, collapsed, drawerHeight], ([t, c, hVal]) => {
  if (typeof window !== 'undefined') {
    try {
      window.localStorage.setItem(DRAWER_PREFS_KEY, JSON.stringify({ tab: t, collapsed: c, height: hVal }))
    } catch {
      // ignore storage quota errors
    }
  }
})

function switchTab(tab: 'optics' | 'cables') {
  activeTab.value = tab
  collapsed.value = false
}

defineExpose({ switchTab })

function toggleHeight() {
  collapsed.value = false
  drawerHeight.value = drawerHeight.value > 300 ? 270 : 440
}

async function exportCurrentTabXLSX() {
  if (!store.currentProject) return
  exportingTab.value = true
  try {
    await api.exportTableXLSX(store.currentProject.id, activeTab.value, {})
    message.success('当前台账页签已导出为 .xlsx 文件')
  } catch (e: any) {
    message.error(e.message)
  } finally {
    exportingTab.value = false
  }
}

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
