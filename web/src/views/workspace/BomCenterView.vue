<template>
  <div class="bom-shell">
    <!-- 44px Top Subview Header -->
    <header class="bom-toolbar">
      <div class="bom-pills">
        <button
          class="bom-pill"
          :class="{ active: activeTab === 'procurement' }"
          @click="activeTab = 'procurement'"
        >
          <Package :size="13" />
          <span>设备与板卡采购汇总</span>
          <span class="bom-cnt tabular-nums">{{ totalDevicesCount }} 台 / {{ totalLinecardsCount }} 块</span>
        </button>

        <button
          class="bom-pill"
          :class="{ active: activeTab === 'optics' }"
          @click="activeTab = 'optics'"
        >
          <Cpu :size="13" />
          <span>光模块 BOM</span>
          <span class="bom-cnt tabular-nums">{{ store.bom.total_optics_count }}</span>
        </button>

        <button
          class="bom-pill"
          :class="{ active: activeTab === 'cables' }"
          @click="activeTab = 'cables'"
        >
          <Route :size="13" />
          <span>线缆与跨机房统计</span>
          <span class="bom-cnt tabular-nums">{{ store.bom.total_cables_count }}</span>
          <span v-if="store.bom.missing_length_count > 0" class="bom-warn tabular-nums">
            缺线长 {{ store.bom.missing_length_count }}
          </span>
        </button>
      </div>

      <div class="bom-actions">
        <n-button
          v-if="store.bom.missing_length_count > 0"
          size="small"
          secondary
          type="warning"
          @click="gotoMissingLengths"
        >
          补齐缺线长 ({{ store.bom.missing_length_count }}) →
        </n-button>
        <n-button size="small" secondary :loading="exportingTab" @click="exportCurrentTabXLSX">
          <template #icon><Download :size="13" /></template>
          导出当前表 (.xlsx)
        </n-button>
        <n-button size="small" type="primary" @click="$emit('open-export-center')">
          交付导出中心
        </n-button>
      </div>
    </header>

    <!-- Main Full-Viewport BOM Content -->
    <div class="bom-content">
      <!-- Tab 1: Procurement Summary (Online Sheet 7 Parity) -->
      <div v-if="activeTab === 'procurement'" class="procurement-stack">
        <section class="bom-card">
          <div class="card-head">
            <strong>表 7-1：设备按型号采购汇总（区分 新增 / 利旧 / 搬迁 / 退网，与 LLD Sheet 7 口径一致）</strong>
            <span class="card-badge tabular-nums">共 {{ totalDevicesCount }} 台</span>
          </div>
          <n-data-table
            :columns="devicePurchaseColumns"
            :data="devicePurchaseList"
            :row-key="(r: DevicePurchaseBOMItem, i?: number) => `${r.vendor}_${r.model}_${i}`"
            size="small"
            striped
            :bordered="true"
            :scroll-x="1100"
          />
        </section>

        <section class="bom-card">
          <div class="card-head">
            <strong>表 7-2：框式交换机业务板卡采购汇总表</strong>
            <span class="card-badge tabular-nums">共 {{ totalLinecardsCount }} 块</span>
          </div>
          <n-data-table
            :columns="linecardPurchaseColumns"
            :data="linecardPurchaseList"
            :row-key="(r: LinecardPurchaseBOMItem, i?: number) => `${r.card_model}_${i}`"
            size="small"
            striped
            :bordered="true"
            :scroll-x="900"
          />
        </section>

        <section v-if="accessoryPurchaseList.length > 0" class="bom-card">
          <div class="card-head">
            <strong>表 7-3：机柜附件与配套无源部件采购清单（理线架 / ODF / PDU / 盲板等）</strong>
            <span class="card-badge tabular-nums">{{ accessoryPurchaseList.length }} 类规格</span>
          </div>
          <n-data-table
            :columns="devicePurchaseColumns"
            :data="accessoryPurchaseList"
            :row-key="(r: DevicePurchaseBOMItem, i?: number) => `acc_${r.model}_${i}`"
            size="small"
            striped
            :bordered="true"
            :scroll-x="1100"
          />
        </section>
      </div>

      <!-- Tab 2: Optics BOM -->
      <div v-else-if="activeTab === 'optics'" class="bom-optics-grid">
        <section class="bom-card full-h span-2">
          <div class="card-head">
            <strong>表 4-1：光模块 / 光电模块总需求汇总</strong>
            <span class="card-badge tabular-nums">总计 {{ store.bom.total_optics_count }} 个</span>
          </div>
          <n-data-table
            :columns="opticsTotalColumns"
            :data="store.bom.optics_totals"
            :row-key="(r: OpticsBOMItem, i?: number) => `${r.optic_type}_${i}`"
            size="small"
            striped
            :bordered="true"
            flex-height
            style="flex: 1; min-height: 0"
          />
        </section>

        <section class="bom-card full-h">
          <div class="card-head">
            <strong>表 4-2：按机房光模块种类数量统计</strong>
            <span class="card-badge tabular-nums">{{ opticsByRoomList.length }} 项</span>
          </div>
          <n-data-table
            :columns="opticsRoomColumns"
            :data="opticsByRoomList"
            :row-key="(r: OpticsRoomSummaryItem, i?: number) => `${r.room}_${r.optic_type}_${i}`"
            size="small"
            striped
            :bordered="true"
            flex-height
            style="flex: 1; min-height: 0"
          />
        </section>

        <section class="bom-card full-h">
          <div class="card-head">
            <strong>表 4-3：按机房与设备领料明细</strong>
            <span class="card-badge tabular-nums">{{ store.bom.optics_by_device.length }} 项</span>
          </div>
          <n-data-table
            :columns="opticsDeviceColumns"
            :data="store.bom.optics_by_device"
            :row-key="(r: OpticsDeviceDetailItem, i?: number) => `${r.hostname}_${r.optic_type}_${i}`"
            size="small"
            striped
            :bordered="true"
            flex-height
            style="flex: 1; min-height: 0"
          />
        </section>
      </div>

      <!-- Tab 3: Cables & Cross-Room/Cross-Cabinet -->
      <div v-else class="bom-grid-2x2">
        <section class="bom-card full-h">
          <div class="card-head">
            <strong>表 5-1：线缆采购汇总表</strong>
          </div>
          <n-data-table
            :columns="cablePurchaseColumns"
            :data="store.bom.cable_purchase"
            :row-key="(r: CablePurchaseBOMItem, i?: number) => `${r.fiber_type}_${r.length_label}_${i}`"
            size="small"
            striped
            :bordered="true"
            flex-height
            style="flex: 1; min-height: 0"
          />
        </section>

        <section class="bom-card full-h">
          <div class="card-head">
            <strong>表 5-2：按机房线缆类型与数量统计（跨机房单列）</strong>
            <span class="card-badge tabular-nums">{{ cableByRoomList.length }} 项</span>
          </div>
          <n-data-table
            :columns="cableRoomColumns"
            :data="cableByRoomList"
            :row-key="(r: CableRoomSummaryItem, i?: number) => `${r.room}_${r.fiber_type}_${i}`"
            size="small"
            striped
            :bordered="true"
            flex-height
            style="flex: 1; min-height: 0"
          />
        </section>

        <section class="bom-card full-h">
          <div class="card-head">
            <strong>表 5-3：跨区域 / 跨机房主干布线路由</strong>
          </div>
          <n-data-table
            :columns="crossRouteColumns"
            :data="store.bom.cross_room_routes"
            :row-key="(r: CrossRoomRouteItem, i?: number) => `${r.endpoint_a}_${r.endpoint_b}_${i}`"
            size="small"
            striped
            :bordered="true"
            flex-height
            style="flex: 1; min-height: 0"
          />
        </section>

        <section class="bom-card full-h">
          <div class="card-head">
            <strong>表 5-4：同机房跨机柜布线统计</strong>
          </div>
          <n-data-table
            :columns="crossCabinetColumns"
            :data="store.bom.cross_cabinet_routes"
            :row-key="(r: CrossCabinetRouteItem, i?: number) => `${r.room}_${r.cabinet_pair}_${i}`"
            size="small"
            striped
            :bordered="true"
            flex-height
            style="flex: 1; min-height: 0"
          />
        </section>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { NButton, NDataTable, useMessage, type DataTableColumns } from 'naive-ui'
import { Package, Cpu, Route, Download } from 'lucide-vue-next'
import { storeToRefs } from 'pinia'
import { useWorkspaceStore } from '@/stores/workspace'
import { useNavigationStore } from '@/stores/navigation'
import { api } from '@/api/client'
import type {
  CablePurchaseBOMItem,
  CableRoomSummaryItem,
  CrossCabinetRouteItem,
  CrossRoomRouteItem,
  DevicePurchaseBOMItem,
  LinecardPurchaseBOMItem,
  OpticsBOMItem,
  OpticsDeviceDetailItem,
  OpticsRoomSummaryItem
} from '@/types/models'

defineEmits<{
  (e: 'open-export-center'): void
}>()

const store = useWorkspaceStore()
const message = useMessage()

const { bomTab: activeTab } = storeToRefs(useNavigationStore())
const exportingTab = ref(false)

const devicePurchaseList = computed(() => store.bom.device_purchase || [])
const accessoryPurchaseList = computed(() => store.bom.accessory_purchase || [])
const linecardPurchaseList = computed(() => store.bom.linecard_purchase || [])
const opticsByRoomList = computed(() => store.bom.optics_by_room || [])
const cableByRoomList = computed(() => store.bom.cable_by_room || [])
const totalDevicesCount = computed(
  () => store.bom.total_devices_count ?? devicePurchaseList.value.reduce((s, x) => s + x.total_count, 0)
)
const totalLinecardsCount = computed(
  () => store.bom.total_linecards_count ?? linecardPurchaseList.value.reduce((s, x) => s + x.total_count, 0)
)

function gotoMissingLengths() {
  void store.navigateToView('links', { linkSubTab: 'links', onlyMissingLength: true })
}

async function exportCurrentTabXLSX() {
  if (!store.currentProject) return
  exportingTab.value = true
  try {
    await api.exportTableXLSX(store.currentProject.id, activeTab.value, {})
    message.success('当前 BOM 页签已导出为 .xlsx 文件')
  } catch (e: any) {
    message.error(e?.message || '导出失败')
  } finally {
    exportingTab.value = false
  }
}

const devicePurchaseColumns: DataTableColumns<DevicePurchaseBOMItem> = [
  { title: '#', key: 'seq', width: 48, align: 'center', render: (_r, i) => i + 1 },
  { title: '厂商', key: 'vendor', width: 105, sorter: 'default' },
  { title: '设备类别', key: 'category', width: 100, align: 'center', sorter: 'default' },
  {
    title: '设备形态',
    key: 'form_factor',
    width: 92,
    align: 'center',
    render: (r) => (r.form_factor === 'chassis' ? '框式机框' : '盒式')
  },
  { title: 'U高', key: 'u_height', width: 64, align: 'center', className: 'tabular-nums' },
  { title: '规格型号', key: 'model', minWidth: 190, sorter: 'default', ellipsis: { tooltip: true } },
  { title: '总数量', key: 'total_count', width: 78, align: 'center', sorter: (a, b) => a.total_count - b.total_count, className: 'tabular-nums' },
  { title: '新购', key: 'new_count', width: 72, align: 'center', className: 'tabular-nums' },
  { title: '利旧', key: 'reused_count', width: 72, align: 'center', className: 'tabular-nums' },
  { title: '搬迁', key: 'relocated_count', width: 72, align: 'center', className: 'tabular-nums' },
  { title: '退网', key: 'retired_count', width: 72, align: 'center', className: 'tabular-nums' },
  { title: '涉及机房分布', key: 'rooms_summary', minWidth: 150, ellipsis: { tooltip: true }, render: (r) => r.rooms_summary || '-' }
]

const linecardPurchaseColumns: DataTableColumns<LinecardPurchaseBOMItem> = [
  { title: '#', key: 'seq', width: 48, align: 'center', render: (_r, i) => i + 1 },
  { title: '板卡型号', key: 'card_model', minWidth: 200, sorter: 'default' },
  { title: '总数量(块)', key: 'total_count', width: 96, align: 'center', sorter: (a, b) => a.total_count - b.total_count, className: 'tabular-nums' },
  { title: '新购设备板卡', key: 'new_count', width: 112, align: 'center', className: 'tabular-nums' },
  { title: '利旧/搬迁设备板卡', key: 'old_count', width: 132, align: 'center', className: 'tabular-nums' },
  { title: '退网', key: 'retired_count', width: 72, align: 'center', className: 'tabular-nums', render: (row) => row.retired_count ?? 0 },
  { title: '所在设备及槽位分布', key: 'placements_summary', minWidth: 240, ellipsis: { tooltip: true } }
]

const opticsTotalColumns: DataTableColumns<OpticsBOMItem> = [
  { title: '#', key: 'seq', width: 48, align: 'center', render: (_r, i) => i + 1 },
  { title: '模块型号/规格', key: 'optic_type', minWidth: 180, sorter: 'default' },
  { title: '类别', key: 'module_class', width: 85, align: 'center', sorter: 'default' },
  { title: '速率', key: 'rate', width: 75, align: 'center', sorter: 'default' },
  { title: '数量(个)', key: 'total_count', width: 85, align: 'center', sorter: (a, b) => a.total_count - b.total_count, className: 'tabular-nums' },
  { title: '涉及机房', key: 'rooms_summary', minWidth: 120, ellipsis: { tooltip: true } }
]

const opticsRoomColumns: DataTableColumns<OpticsRoomSummaryItem> = [
  { title: '#', key: 'seq', width: 48, align: 'center', render: (_r, i) => i + 1 },
  { title: '所属机房', key: 'room', width: 130, sorter: 'default', ellipsis: { tooltip: true } },
  { title: '光模块型号', key: 'optic_type', minWidth: 180, sorter: 'default', ellipsis: { tooltip: true } },
  { title: '需求数量(个)', key: 'count', width: 100, align: 'center', sorter: (a, b) => a.count - b.count, className: 'tabular-nums' }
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

const cableRoomColumns: DataTableColumns<CableRoomSummaryItem> = [
  { title: '#', key: 'seq', width: 48, align: 'center', render: (_r, i) => i + 1 },
  { title: '所属机房', key: 'room', width: 115, sorter: 'default', ellipsis: { tooltip: true } },
  { title: '光纤/网线/成品缆类型', key: 'fiber_type', minWidth: 170, sorter: 'default', ellipsis: { tooltip: true } },
  { title: '需求根数', key: 'count', width: 82, align: 'center', sorter: (a, b) => a.count - b.count, className: 'tabular-nums' },
  {
    title: '累计米数(m)',
    key: 'total_meters',
    width: 96,
    align: 'center',
    sorter: (a, b) => a.total_meters - b.total_meters,
    className: 'tabular-nums',
    render: (r) => (r.has_length ? r.total_meters : '-')
  }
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
.bom-shell {
  flex: 1;
  min-width: 0;
  min-height: 0;
  height: 100%;
  display: flex;
  flex-direction: column;
  background: #f8fafc;
  overflow: hidden;
}
.bom-toolbar {
  height: 44px;
  min-height: 44px;
  padding: 0 12px;
  background: #ffffff;
  border-bottom: 1px solid #e2e8f0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.bom-pills {
  display: flex;
  align-items: center;
  gap: 6px;
}
.bom-pill {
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
}
.bom-pill.active {
  background: #eff6ff;
  border-color: #3b82f6;
  color: #1d4ed8;
  font-weight: 600;
}
.bom-cnt {
  font-size: 11px;
  padding: 0 5px;
  border-radius: 999px;
  background: rgba(15, 23, 42, 0.06);
}
.bom-warn {
  font-size: 10.5px;
  padding: 0 5px;
  border-radius: 999px;
  background: #fef3c7;
  color: #b45309;
  font-weight: 600;
}
.bom-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}
.bom-content {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 12px;
  display: flex;
  flex-direction: column;
}
.procurement-stack {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.bom-card {
  background: #ffffff;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  padding: 10px 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.bom-card.full-h {
  height: 100%;
  min-height: 0;
}
.card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12.5px;
  color: #0f172a;
}
.card-badge {
  font-size: 11.5px;
  color: #475569;
  background: #f1f5f9;
  padding: 2px 8px;
  border-radius: 999px;
}
.bom-optics-grid {
  flex: 1;
  min-height: 0;
  display: grid;
  grid-template-columns: 1fr 1fr;
  grid-template-rows: minmax(240px, 1fr) minmax(260px, 1fr);
  gap: 12px;
}
.bom-optics-grid .span-2 {
  grid-column: 1 / -1;
}
.bom-grid-2x2 {
  flex: 1;
  min-height: 0;
  display: grid;
  grid-template-columns: 1fr 1fr;
  grid-template-rows: minmax(250px, 1fr) minmax(250px, 1fr);
  gap: 12px;
}
</style>
