<template>
  <div class="bottom-drawer" :style="{ height: collapsed ? '38px' : `${drawerHeight}px` }">
    <div class="drawer-toolbar">
      <div class="tab-pills">
        <button
          class="pill-btn"
          :class="{ active: activeTab === 'devices' }"
          @click="switchTab('devices')"
        >
          设备位置台账 ({{ store.devices.length }})
          <span v-if="store.uConflictCount > 0" class="badge-err">U冲突 {{ store.uConflictCount }}</span>
        </button>
        <button
          class="pill-btn"
          :class="{ active: activeTab === 'links' }"
          @click="switchTab('links')"
        >
          物理端口连线表 ({{ store.links.length }})
          <span v-if="store.bom.missing_length_count > 0" class="badge-warn">
            待填长 {{ store.bom.missing_length_count }}
          </span>
        </button>
        <button
          class="pill-btn"
          :class="{ active: activeTab === 'optics' }"
          @click="switchTab('optics')"
        >
          光模块 BOM ({{ store.bom.total_optics_count }}个)
        </button>
        <button
          class="pill-btn"
          :class="{ active: activeTab === 'cables' }"
          @click="switchTab('cables')"
        >
          线缆与跨机房统计 ({{ store.bom.cable_purchase.length }}项)
        </button>
      </div>

      <div class="drawer-right-tools">
        <template v-if="!collapsed && activeTab === 'links'">
          <el-input
            v-model="linkSearch"
            size="small"
            clearable
            placeholder="过滤设备/机房/端口/用途..."
            style="width: 195px"
          />
          <el-button
            v-if="selectedLinkIds.length > 0"
            size="small"
            type="primary"
            plain
            @click="$emit('batch-length-selected', selectedLinkIds)"
          >
            勾选行批量设长度 ({{ selectedLinkIds.length }})
          </el-button>
          <el-button size="small" type="primary" @click="$emit('create-link')">+ 新增连线</el-button>
        </template>
        <template v-if="!collapsed && activeTab === 'devices'">
          <el-input
            v-model="deviceSearch"
            size="small"
            clearable
            placeholder="过滤设备名称/机房/机柜..."
            style="width: 195px"
          />
        </template>
        <el-button size="small" link @click="toggleHeight">
          {{ drawerHeight > 300 ? '标准高' : '加高' }}
        </el-button>
        <el-button size="small" link @click="collapsed = !collapsed">
          {{ collapsed ? '▲ 展开台账' : '▼ 折叠' }}
        </el-button>
      </div>
    </div>

    <div v-show="!collapsed" class="drawer-content">
      <!-- Tab 1: Devices Table (VxeTable) -->
      <vxe-table
        v-if="activeTab === 'devices'"
        :data="filteredDevices"
        border
        stripe
        size="mini"
        height="100%"
        :row-config="{ isHover: true, keyField: 'id' }"
        @cell-click="({ row }: any) => (store.selectedDeviceId = row.id)"
      >
        <vxe-column type="seq" width="50" title="#" align="center" />
        <vxe-column field="region" title="区域" width="115" />
        <vxe-column field="room" title="机房" width="125" />
        <vxe-column field="cabinet" title="机柜" width="85" align="center" />
        <vxe-column title="U位区间" width="110" align="center">
          <template #default="{ row }">
            <el-tag v-if="row.u_conflict" type="danger" size="small" :title="row.u_conflict_detail">
              ⚠️ {{ row.u_range_text || '冲突' }}
            </el-tag>
            <span v-else>{{ row.u_range_text || '-' }} ({{ row.u_height }}U)</span>
          </template>
        </vxe-column>
        <vxe-column field="hostname" title="设备名称" min-width="155">
          <template #default="{ row }">
            <strong>{{ row.hostname }}</strong>
          </template>
        </vxe-column>
        <vxe-column field="role" title="角色" width="110" />
        <vxe-column field="model" title="设备型号" min-width="190" show-overflow-tooltip />
        <vxe-column title="端口占用" width="95" align="center">
          <template #default="{ row }">{{ row.used_ports }} / {{ row.total_ports }}</template>
        </vxe-column>
        <vxe-column field="mgmt_ip" title="管理IP" width="125" />
        <vxe-column title="画布/板卡状态" width="135" align="center">
          <template #default="{ row }">
            <el-tag v-if="row.form_factor === 'chassis' && !row.chassis_ready" type="warning" size="small">
              待配板卡
            </el-tag>
            <el-tag v-else-if="row.on_canvas" type="success" size="small">已在拓扑</el-tag>
            <el-tag v-else type="info" size="small">未入画布</el-tag>
          </template>
        </vxe-column>
        <vxe-column title="操作" width="210" align="center" fixed="right">
          <template #default="{ row }">
            <el-button
              v-if="row.form_factor === 'chassis'"
              link
              type="warning"
              size="small"
              @click.stop="$emit('config-chassis', row)"
            >
              配板卡
            </el-button>
            <el-button
              v-if="!row.on_canvas && row.chassis_ready"
              link
              type="success"
              size="small"
              @click.stop="putDeviceOnCanvas(row)"
            >
              放入画布
            </el-button>
            <el-button link type="primary" size="small" @click.stop="$emit('edit-device', row)">编辑</el-button>
            <el-button link type="danger" size="small" @click.stop="removeDevice(row)">删除</el-button>
          </template>
        </vxe-column>
      </vxe-table>

      <!-- Tab 2: Physical Links Matrix (VxeTable) -->
      <vxe-table
        v-if="activeTab === 'links'"
        :data="filteredLinks"
        border
        stripe
        size="mini"
        height="100%"
        :row-config="{ isHover: true, keyField: 'id' }"
        @checkbox-change="onLinkSelectionChange"
        @checkbox-all="onLinkSelectionChange"
      >
        <vxe-column type="checkbox" width="42" align="center" />
        <vxe-column type="seq" width="46" title="#" align="center" />
        <vxe-column title="源机房/机柜/U位" width="145" show-overflow-tooltip>
          <template #default="{ row }">
            {{ row.src_room || '-' }} / {{ row.src_cabinet || '-' }} {{ row.src_u_text }}
          </template>
        </vxe-column>
        <vxe-column field="src_hostname" title="源设备" width="135" show-overflow-tooltip />
        <vxe-column field="src_port_name" title="源接口" width="115" />
        <vxe-column field="src_optic_type" title="源模块" width="145" show-overflow-tooltip>
          <template #default="{ row }">{{ row.src_optic_type || '-' }}</template>
        </vxe-column>
        <vxe-column title="目机房/机柜/U位" width="145" show-overflow-tooltip>
          <template #default="{ row }">
            {{ row.dst_room || '-' }} / {{ row.dst_cabinet || '-' }} {{ row.dst_u_text }}
          </template>
        </vxe-column>
        <vxe-column field="dst_hostname" title="目的设备" width="135" show-overflow-tooltip />
        <vxe-column field="dst_port_name" title="目的接口" width="115" />
        <vxe-column field="dst_optic_type" title="目模块" width="145" show-overflow-tooltip>
          <template #default="{ row }">{{ row.dst_optic_type || '-' }}</template>
        </vxe-column>
        <vxe-column field="link_group" title="逻辑组" width="110" show-overflow-tooltip />
        <vxe-column title="链路用途" width="115" align="center">
          <template #default="{ row }">
            <el-tag :type="usageTagType(row.link_usage)" size="small" effect="light">
              {{ row.link_usage }}
            </el-tag>
          </template>
        </vxe-column>
        <vxe-column field="fiber_type" title="光纤/线缆类型" min-width="155" show-overflow-tooltip />
        <vxe-column title="长度(m)" width="105" align="center">
          <template #default="{ row }">
            <input
              class="inline-len-input"
              :class="{ empty: row.cable_length === null }"
              :value="row.cable_length ?? ''"
              placeholder="手填米数"
              @change="(e) => quickSaveLength(row, (e.target as HTMLInputElement).value)"
            />
          </template>
        </vxe-column>
        <vxe-column title="跨机柜(互斥)" width="92" align="center">
          <template #default="{ row }">
            <span :class="{ 'yes-cab': row.is_cross_cabinet === '是' }">{{ row.is_cross_cabinet }}</span>
          </template>
        </vxe-column>
        <vxe-column title="跨机房" width="76" align="center">
          <template #default="{ row }">
            <span :class="{ 'yes-room': row.is_cross_room === '是' }">{{ row.is_cross_room }}</span>
          </template>
        </vxe-column>
        <vxe-column title="操作" width="110" align="center" fixed="right">
          <template #default="{ row }">
            <el-button link type="primary" size="small" @click="$emit('edit-link', row)">编辑</el-button>
            <el-button link type="danger" size="small" @click="removeLink(row)">删除</el-button>
          </template>
        </vxe-column>
      </vxe-table>

      <!-- Tab 3: Optics BOM -->
      <div v-if="activeTab === 'optics'" class="bom-split">
        <div class="bom-col">
          <div class="bom-sub-title">表 4-1：光模块/光电模块总需求汇总 (自动剔除电口与DAC/AOC)</div>
          <el-table :data="store.bom.optics_totals" border size="small" height="calc(100% - 28px)">
            <el-table-column type="index" width="50" label="#" align="center" />
            <el-table-column prop="optic_type" label="模块型号/规格" min-width="190" />
            <el-table-column prop="module_class" label="类别" width="85" align="center" />
            <el-table-column prop="rate" label="速率" width="75" align="center" />
            <el-table-column prop="total_count" label="数量(个)" width="85" align="center" />
            <el-table-column prop="rooms_summary" label="涉及机房" min-width="130" show-overflow-tooltip />
          </el-table>
        </div>
        <div class="bom-col">
          <div class="bom-sub-title">表 4-2：按机房与设备领料明细</div>
          <el-table :data="store.bom.optics_by_device" border size="small" height="calc(100% - 28px)">
            <el-table-column prop="room" label="机房" width="120" />
            <el-table-column prop="hostname" label="设备名称" width="145" />
            <el-table-column prop="optic_type" label="模块型号" min-width="180" />
            <el-table-column prop="count" label="数量(个)" width="80" align="center" />
          </el-table>
        </div>
      </div>

      <!-- Tab 4: Cables & Cross-Room BOM -->
      <div v-if="activeTab === 'cables'" class="bom-split">
        <div class="bom-col">
          <div class="bom-sub-title">表 5-1：线缆采购汇总表 (类型 + 自定义长度 + 空间场景)</div>
          <el-table :data="store.bom.cable_purchase" border size="small" height="calc(100% - 28px)">
            <el-table-column prop="fiber_type" label="光纤/网线/成品缆类型" min-width="180" />
            <el-table-column prop="length_label" label="长度规格" width="105" align="center" />
            <el-table-column prop="space_label" label="空间场景" width="105" align="center" />
            <el-table-column prop="count" label="根数" width="70" align="center" />
            <el-table-column prop="total_meters" label="总米数" width="85" align="center" />
          </el-table>
        </div>
        <div class="bom-col">
          <div class="bom-sub-title">表 5-2：跨区域/跨机房主干布线路由汇总</div>
          <el-table :data="store.bom.cross_room_routes" border size="small" height="calc(100% - 28px)">
            <el-table-column prop="endpoint_a" label="本端机房" min-width="120" />
            <el-table-column prop="endpoint_b" label="对端机房" min-width="120" />
            <el-table-column prop="fiber_type" label="线缆类型" min-width="150" show-overflow-tooltip />
            <el-table-column prop="length_label" label="长度" width="90" align="center" />
            <el-table-column prop="count" label="主干根数" width="80" align="center" />
          </el-table>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { ProjectDevice, ProjectLink } from '@/types/models'

defineEmits<{
  (e: 'edit-device', dev: ProjectDevice): void
  (e: 'config-chassis', dev: ProjectDevice): void
  (e: 'create-link'): void
  (e: 'edit-link', link: ProjectLink): void
  (e: 'batch-length-selected', ids: string[]): void
}>()

const store = useWorkspaceStore()
const activeTab = ref<'devices' | 'links' | 'optics' | 'cables'>('links')
const collapsed = ref(false)
const drawerHeight = ref(265)
const deviceSearch = ref('')
const linkSearch = ref('')
const selectedLinkIds = ref<string[]>([])

function switchTab(tab: typeof activeTab.value) {
  activeTab.value = tab
  collapsed.value = false
}

function toggleHeight() {
  collapsed.value = false
  drawerHeight.value = drawerHeight.value > 300 ? 265 : 430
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

function onLinkSelectionChange({ records }: any) {
  selectedLinkIds.value = (records || []).map((r: ProjectLink) => r.id)
}

function usageTagType(u: string) {
  if (u === 'peer-link') return 'danger'
  if (u === 'dad') return 'warning'
  if (u === 'stack-link') return 'success'
  return 'info'
}

async function quickSaveLength(row: ProjectLink, rawVal: string) {
  if (!store.currentProject) return
  const trimmed = rawVal.trim()
  let lenVal: number | null = null
  if (trimmed !== '') {
    const n = Number(trimmed)
    if (Number.isNaN(n) || n <= 0) {
      ElMessage.warning('线缆长度须为大于 0 的数值')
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
    ElMessage.success('线缆长度已更新并同步 BOM')
  } catch (e: any) {
    ElMessage.error(e.message)
  }
}

async function putDeviceOnCanvas(dev: ProjectDevice) {
  if (!store.currentProject) return
  const placed = store.devices.filter((d) => d.on_canvas)
  const maxRight = placed.length > 0 ? Math.max(...placed.map((d) => d.canvas_x + 190)) : 0
  const x = dev.canvas_x > 0 ? dev.canvas_x : (maxRight > 0 ? maxRight + 130 : 120)
  const y = dev.canvas_y > 0 ? dev.canvas_y : 120
  try {
    await api.patchPositions(store.currentProject.id, [
      { id: dev.id, on_canvas: true, canvas_x: x, canvas_y: y }
    ])
    await store.reloadProjectAll()
    ElMessage.success(`设备 [${dev.hostname}] 已放入拓扑画布`)
  } catch (e: any) {
    ElMessage.error(e.message)
  }
}

async function removeDevice(dev: ProjectDevice) {
  if (!store.currentProject) return
  try {
    await ElMessageBox.confirm(`确认删除设备 [${dev.hostname}] 及其关联的 ${dev.used_ports} 条连线吗？`, '删除设备', {
      type: 'warning'
    })
    await api.deleteDevice(store.currentProject.id, dev.id)
    await store.reloadProjectAll()
    ElMessage.success('设备已删除')
  } catch {
    // cancelled
  }
}

async function removeLink(lnk: ProjectLink) {
  if (!store.currentProject) return
  try {
    await api.deleteLink(store.currentProject.id, lnk.id)
    await store.reloadProjectAll()
    ElMessage.success('连线已删除，两端端口已释放')
  } catch (e: any) {
    ElMessage.error(e.message)
  }
}
</script>

<style scoped>
.bottom-drawer {
  background: #ffffff;
  border-top: 2px solid #cbd5e1;
  display: flex;
  flex-direction: column;
  transition: height 0.15s ease;
  z-index: 10;
}
.drawer-toolbar {
  height: 38px;
  min-height: 38px;
  background: #f8fafc;
  border-bottom: 1px solid #e2e8f0;
  padding: 0 12px;
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.tab-pills {
  display: flex;
  gap: 6px;
}
.pill-btn {
  border: 1px solid #cbd5e1;
  background: #ffffff;
  color: #475569;
  font-size: 12px;
  padding: 4px 10px;
  border-radius: 4px;
  cursor: pointer;
  display: flex;
  align-items: center;
  gap: 5px;
}
.pill-btn.active {
  background: #1e40af;
  color: #ffffff;
  border-color: #1e40af;
  font-weight: 600;
}
.badge-err {
  background: #ef4444;
  color: #fff;
  border-radius: 10px;
  padding: 0 5px;
  font-size: 10.5px;
}
.badge-warn {
  background: #f59e0b;
  color: #fff;
  border-radius: 10px;
  padding: 0 5px;
  font-size: 10.5px;
}
.drawer-right-tools {
  display: flex;
  align-items: center;
  gap: 8px;
}
.drawer-content {
  flex: 1;
  overflow: hidden;
  padding: 6px;
}
.inline-len-input {
  width: 78px;
  border: 1px solid #cbd5e1;
  border-radius: 3px;
  padding: 2px 5px;
  text-align: center;
  font-size: 12px;
}
.inline-len-input.empty {
  background: #fef3c7;
  border-color: #f59e0b;
}
.yes-room {
  color: #dc2626;
  font-weight: 700;
}
.yes-cab {
  color: #d97706;
  font-weight: 700;
}
.bom-split {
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
  font-size: 12px;
  font-weight: 700;
  color: #0f172a;
  margin-bottom: 4px;
}
</style>
