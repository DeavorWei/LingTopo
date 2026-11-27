<template>
  <div class="workspace-shell">
    <!-- Top Global & Project Action Bar -->
    <header class="ws-topbar">
      <div class="ws-left">
        <el-button size="small" plain @click="store.closeCurrentProject()">← 项目列表</el-button>
        <div class="proj-switcher">
          <span class="proj-badge">当前项目</span>
          <el-select
            :model-value="store.currentProject?.id"
            size="small"
            style="width: 230px"
            @change="(pid: string) => store.openProject(pid)"
          >
            <el-option v-for="p in store.projects" :key="p.id" :label="p.name" :value="p.id" />
          </el-select>
        </div>
        <el-button size="small" plain @click="openProjectSettingsModal(false)">
          ⚙️ 项目设置 ({{ store.uniqueRegions.length }}区/{{ store.uniqueRooms.length }}机房)
        </el-button>
        <el-button size="small" type="primary" plain @click="$emit('open-device-center')">
          全局设备中心
        </el-button>
      </div>

      <div class="ws-center">
        <el-dropdown trigger="click" @command="handleExcelCommand">
          <el-button size="small">Excel 导入 / 模板 ▾</el-button>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item command="template">下载标准设备导入 Excel 模板</el-dropdown-item>
              <el-dropdown-item command="import">上传 Excel 增量合并导入设备 (Upsert)</el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
        <input ref="excelInputRef" type="file" accept=".xlsx" style="display: none" @change="onExcelFileChosen" />

        <el-button size="small" type="warning" plain @click="openBatchLength([])">
          批量改线缆长度
        </el-button>

        <el-button size="small" @click="rackDrawerVisible = true">
          机柜立面图 ({{ store.racks.length }})
          <span v-if="store.uConflictCount > 0" class="top-err-dot">{{ store.uConflictCount }}</span>
        </el-button>

        <el-button size="small" type="success" :loading="exportingLLD" @click="handleExportLLD">
          一键导出 6-Sheet LLD (.xlsx)
        </el-button>

        <el-dropdown trigger="click" @command="handleExportGraphic">
          <el-button size="small" type="primary">导出拓扑图 ▾</el-button>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item command="png2x">导出 2x 高清白底 PNG</el-dropdown-item>
              <el-dropdown-item command="png4x">导出 4x 超清印刷级 PNG</el-dropdown-item>
              <el-dropdown-item command="svg">导出纯矢量 SVG 图</el-dropdown-item>
              <el-dropdown-item v-if="store.systemInfo?.headless_pdf" command="pdf_a3" divided>
                导出带标准图框 A3 横向矢量 PDF
              </el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
      </div>

      <div class="ws-right">
        <el-button size="small" type="danger" plain @click="handleShutdown">安全退出</el-button>
      </div>
    </header>

    <!-- Main 3-Column Body + Bottom Real-time Drawer -->
    <div class="ws-body">
      <!-- Left Palette: Standard/Custom Templates + Project Chassis Switch Pool -->
      <aside class="left-palette">
        <el-tabs v-model="leftTab" stretch class="palette-tabs">
          <el-tab-pane label="标准/自建设备" name="fixed">
            <div class="palette-inner">
              <el-input v-model="paletteSearch" size="small" clearable placeholder="筛选设备型号..." />
              <div class="drag-tip">拖拽机型至右侧画布即可实例化上架</div>

              <div class="tpl-list">
                <div
                  v-for="tpl in filteredPaletteTemplates"
                  :key="tpl.id"
                  class="tpl-card"
                  draggable="true"
                  @dragstart="(e) => onDragStartTemplate(e, tpl)"
                  @dblclick="openAddDeviceDialog(tpl, 0, 0, true, true)"
                >
                  <div class="tpl-row1">
                    <span class="cat-chip" :class="tpl.category.toLowerCase()">{{ tpl.category }}</span>
                    <span class="u-chip">{{ tpl.u_height }}U · {{ tpl.total_ports }}口</span>
                  </div>
                  <div class="tpl-model">{{ tpl.model }}</div>
                  <div class="tpl-desc">{{ tpl.display_name || tpl.vendor }}</div>
                </div>
              </div>

              <el-button size="small" style="width: 100%; margin-top: 6px" @click="$emit('open-device-center')">
                + 去设备中心新增自定义机型
              </el-button>
            </div>
          </el-tab-pane>

          <el-tab-pane label="框式交换机" name="chassis">
            <div class="palette-inner">
              <div class="drag-tip">
                框式交换机须<strong>先在本项目新增并配置板卡</strong>，解锁后再拖入拓扑画布：
              </div>
              <el-button type="primary" size="small" style="width: 100%" @click="openNewChassisInstanceModal">
                + 在本项目新增框式交换机
              </el-button>

              <div class="tpl-list" style="margin-top: 8px">
                <div v-if="store.projectChassisDevices.length === 0" class="empty-chassis">
                  当前项目暂无框式交换机实例
                </div>
                <div
                  v-for="cd in store.projectChassisDevices"
                  :key="cd.id"
                  class="tpl-card"
                  :class="{ locked: !cd.chassis_ready }"
                  :draggable="cd.chassis_ready && !cd.on_canvas"
                  @dragstart="(e) => onDragStartExistingDevice(e, cd)"
                >
                  <div class="tpl-row1">
                    <strong>{{ cd.hostname }}</strong>
                    <el-tag v-if="!cd.chassis_ready" type="warning" size="small">待配板卡</el-tag>
                    <el-tag v-else-if="cd.on_canvas" type="success" size="small">已入画布</el-tag>
                    <el-tag v-else type="primary" size="small">可拖入画布</el-tag>
                  </div>
                  <div class="tpl-desc">{{ cd.model }} · {{ cd.total_ports }}口</div>
                  <div class="chassis-btns">
                    <el-button link type="primary" size="small" @click="openChassisCardConfig(cd)">
                      配置板卡 ({{ cd.chassis_cards?.length || 0 }}槽)
                    </el-button>
                    <el-button
                      v-if="cd.chassis_ready && !cd.on_canvas"
                      link
                      type="success"
                      size="small"
                      @click="placeExistingDeviceSmart(cd)"
                    >
                      放入画布
                    </el-button>
                  </div>
                </div>
              </div>
            </div>
          </el-tab-pane>
        </el-tabs>
      </aside>

      <!-- Center: AntV X6 Topology Canvas + Bottom VxeTable Real-Time Drawer -->
      <section class="center-workarea">
        <TopologyCanvas
          ref="canvasRef"
          @request-drop-template="onCanvasDropTemplate"
          @request-place-existing="({ deviceId, x, y }) => placeExistingDeviceToCanvas(deviceId, x, y)"
          @request-connect-devices="onCanvasRequestConnect"
          @edit-link="openEditLinkModal"
        />

        <BottomTablesDrawer
          @edit-device="openEditDeviceDialog"
          @config-chassis="openChassisCardConfig"
          @create-link="openCreateLinkModal('', '')"
          @edit-link="openEditLinkModal"
          @batch-length-selected="openBatchLength"
        />
      </section>

      <!-- Right Inspector Panel (Selected Device Quick Edit & Mini Rack Preview) -->
      <aside v-if="store.selectedDevice" class="right-inspector">
        <div class="insp-header">
          <strong>设备属性面板</strong>
          <el-button link size="small" @click="store.selectedDeviceId = null">关闭 ✕</el-button>
        </div>

        <el-form :model="inspForm" label-width="76px" size="small" class="insp-form" @submit.prevent>
          <el-form-item label="设备名称">
            <el-input v-model="inspForm.hostname" />
          </el-form-item>
          <el-form-item label="设备型号">
            <el-input :model-value="store.selectedDevice.model" disabled />
          </el-form-item>
          <el-form-item label="设备角色">
            <el-select v-model="inspForm.role" filterable allow-create clearable style="width: 100%">
              <el-option label="核心交换机" value="核心交换机" />
              <el-option label="汇聚交换机" value="汇聚交换机" />
              <el-option label="接入交换机" value="接入交换机" />
              <el-option label="出口防火墙" value="出口防火墙" />
              <el-option label="出口路由器" value="出口路由器" />
              <el-option label="业务服务器" value="业务服务器" />
            </el-select>
          </el-form-item>
          <el-form-item label="所属区域">
            <el-select v-model="inspForm.region" filterable allow-create clearable style="width: 100%">
              <el-option v-for="r in store.uniqueRegions" :key="r" :label="r" :value="r" />
            </el-select>
          </el-form-item>
          <el-form-item label="所属机房">
            <el-select v-model="inspForm.room" filterable allow-create clearable style="width: 100%">
              <el-option v-for="r in store.uniqueRooms" :key="r" :label="r" :value="r" />
            </el-select>
          </el-form-item>
          <el-form-item label="机柜编号">
            <el-select v-model="inspForm.cabinet" filterable allow-create clearable style="width: 100%">
              <el-option v-for="c in store.uniqueCabinets" :key="c" :label="c" :value="c" />
            </el-select>
          </el-form-item>
          <el-form-item label="起始U位">
            <div style="display: flex; gap: 6px; align-items: center; width: 100%">
              <el-input-number
                v-model="inspForm.u_start"
                :min="1"
                :max="60"
                placeholder="未填"
                controls-position="right"
                style="flex: 1"
              />
              <span style="font-size: 12px; color: #64748b">占 {{ inspForm.u_height }}U</span>
            </div>
          </el-form-item>
          <el-form-item label="管理 IP">
            <el-input v-model="inspForm.mgmt_ip" placeholder="选填" />
          </el-form-item>
          <el-form-item label="备注">
            <el-input v-model="inspForm.remark" />
          </el-form-item>

          <div class="insp-actions">
            <el-button type="primary" size="small" style="flex: 1" @click="saveInspectorDevice">
              保存属性 (自动重算连线)
            </el-button>
            <el-button
              v-if="store.selectedDevice.form_factor === 'chassis'"
              type="warning"
              plain
              size="small"
              @click="openChassisCardConfig(store.selectedDevice)"
            >
              配板卡
            </el-button>
          </div>
        </el-form>
      </aside>
    </div>

    <!-- Add / Edit Device Instance Modal -->
    <el-dialog
      v-model="devModalVisible"
      :title="editingDevId ? '编辑设备位置与属性' : (addDevForm.isChassis ? '新增框式交换机实例 (下一步配置板卡)' : '上架新设备实例')"
      width="560px"
    >
      <el-form :model="addDevForm" label-width="95px" @submit.prevent>
        <el-form-item v-if="!editingDevId" label="设备型号" required>
          <el-select v-model="addDevForm.template_id" filterable style="width: 100%" @change="onAddTemplateChanged">
            <el-option
              v-for="t in (addDevForm.isChassis ? store.chassisTemplates : store.fixedTemplates)"
              :key="t.id"
              :label="`${t.model} (${t.u_height}U)`"
              :value="t.id"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="设备名称" required>
          <el-input v-model="addDevForm.hostname" placeholder="唯一主机名，如 DC1-Core-SW01" />
        </el-form-item>
        <el-row :gutter="12">
          <el-col :span="12">
            <el-form-item label="所属区域">
              <el-select
                v-model="addDevForm.region"
                filterable
                allow-create
                default-first-option
                clearable
                placeholder="选择或输入区域"
                style="width: 100%"
              >
                <el-option v-for="r in store.uniqueRegions" :key="r" :label="r" :value="r" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="所属机房">
              <el-select
                v-model="addDevForm.room"
                filterable
                allow-create
                default-first-option
                clearable
                placeholder="选择或输入机房"
                style="width: 100%"
              >
                <el-option v-for="r in store.uniqueRooms" :key="r" :label="r" :value="r" />
              </el-select>
            </el-form-item>
          </el-col>
        </el-row>
        <el-row :gutter="12">
          <el-col :span="8">
            <el-form-item label="机柜编号">
              <el-select v-model="addDevForm.cabinet" filterable allow-create default-first-option clearable style="width: 100%">
                <el-option v-for="c in store.uniqueCabinets" :key="c" :label="c" :value="c" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="起始 U 位">
              <el-input-number v-model="addDevForm.u_start" :min="1" :max="60" controls-position="right" style="width: 100%" />
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="占用 U 高">
              <el-input-number v-model="addDevForm.u_height" :min="1" :max="48" controls-position="right" style="width: 100%" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-row :gutter="12">
          <el-col :span="12">
            <el-form-item label="设备角色">
              <el-input v-model="addDevForm.role" placeholder="如 核心交换机 / 服务器" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="管理 IP">
              <el-input v-model="addDevForm.mgmt_ip" placeholder="选填" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-form-item label="备注">
          <el-input v-model="addDevForm.remark" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="devModalVisible = false">取消</el-button>
        <el-button type="primary" @click="submitAddOrEditDevice">
          {{ editingDevId ? '保存修改' : (addDevForm.isChassis ? '创建并去选配板卡' : '确认创建') }}
        </el-button>
      </template>
    </el-dialog>

    <!-- Modals & Drawers -->
    <ProjectSettingsModal
      v-model="projectSettingsVisible"
      :init-mode="projectSettingsInitMode"
    />
    <ChassisConfigModal v-model="chassisModalVisible" :device="chassisTargetDevice" />
    <LinkCreatorModal
      v-model="linkModalVisible"
      :initial-src-device-id="linkSrcDevId"
      :initial-src-interface-id="linkSrcIfId"
      :initial-dst-device-id="linkDstDevId"
      :initial-dst-interface-id="linkDstIfId"
      :edit-link="editingLink"
    />
    <BatchLengthModal v-model="batchLengthVisible" :preselected-ids="batchSelectedIds" />
    <RackViewDrawer v-model="rackDrawerVisible" />
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch } from 'vue'
import { ElMessage, ElMessageBox, ElNotification } from 'element-plus'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import TopologyCanvas from '@/components/TopologyCanvas.vue'
import BottomTablesDrawer from '@/components/BottomTablesDrawer.vue'
import ProjectSettingsModal from '@/components/ProjectSettingsModal.vue'
import ChassisConfigModal from '@/components/ChassisConfigModal.vue'
import LinkCreatorModal from '@/components/LinkCreatorModal.vue'
import BatchLengthModal from '@/components/BatchLengthModal.vue'
import RackViewDrawer from '@/components/RackViewDrawer.vue'
import type { DeviceTemplate, ProjectDevice, ProjectLink } from '@/types/models'

defineEmits<{ (e: 'open-device-center'): void }>()

const store = useWorkspaceStore()
const canvasRef = ref<InstanceType<typeof TopologyCanvas> | null>(null)
const excelInputRef = ref<HTMLInputElement | null>(null)

const leftTab = ref<'fixed' | 'chassis'>('fixed')
const paletteSearch = ref('')
const exportingLLD = ref(false)

const filteredPaletteTemplates = computed(() => {
  const kw = paletteSearch.value.trim().toLowerCase()
  return kw
    ? store.fixedTemplates.filter(
        (t) => t.model.toLowerCase().includes(kw) || t.category.toLowerCase().includes(kw)
      )
    : store.fixedTemplates
})

// Right Inspector sync
const inspForm = reactive<{
  hostname: string
  role: string
  region: string
  room: string
  cabinet: string
  u_start: number | undefined
  u_height: number
  mgmt_ip: string
  remark: string
}>({
  hostname: '',
  role: '',
  region: '',
  room: '',
  cabinet: '',
  u_start: undefined,
  u_height: 1,
  mgmt_ip: '',
  remark: ''
})

watch(
  () => store.selectedDevice,
  (dev) => {
    if (!dev) return
    inspForm.hostname = dev.hostname
    inspForm.role = dev.role
    inspForm.region = dev.region
    inspForm.room = dev.room
    inspForm.cabinet = dev.cabinet
    inspForm.u_start = dev.u_start ?? undefined
    inspForm.u_height = dev.u_height
    inspForm.mgmt_ip = dev.mgmt_ip
    inspForm.remark = dev.remark
  },
  { immediate: true }
)

async function saveInspectorDevice() {
  if (!store.currentProject || !store.selectedDevice) return
  try {
    const res = await api.updateDevice(store.currentProject.id, store.selectedDevice.id, {
      hostname: inspForm.hostname,
      role: inspForm.role,
      region: inspForm.region,
      room: inspForm.room,
      cabinet: inspForm.cabinet,
      u_start: inspForm.u_start ?? null,
      u_height: inspForm.u_height,
      mgmt_ip: inspForm.mgmt_ip,
      remark: inspForm.remark
    })
    await store.reloadProjectAll()
    ElMessage.success('设备信息已更新，关联连线空间属性与BOM已实时重算')
    if (res.media_warnings?.length) {
      ElNotification({
        title: '跨机房介质核查提醒',
        message: res.media_warnings.join('；'),
        type: 'warning',
        duration: 8000
      })
    }
  } catch (e: any) {
    ElMessage.error(e.message)
  }
}

// Drag & Drop from palette
function onDragStartTemplate(ev: DragEvent, tpl: DeviceTemplate) {
  ev.dataTransfer?.setData('application/lingtopo-template', tpl.id)
}

function onDragStartExistingDevice(ev: DragEvent, dev: ProjectDevice) {
  if (!dev.chassis_ready) {
    ev.preventDefault()
    return
  }
  ev.dataTransfer?.setData('application/lingtopo-device', dev.id)
}

function onCanvasDropTemplate({ templateId, x, y }: { templateId: string; x: number; y: number }) {
  const tpl = store.templates.find((t) => t.id === templateId)
  if (!tpl) return
  openAddDeviceDialog(tpl, x, y, true)
}

function computeSmartCanvasSpot(region: string, room: string): { x: number; y: number } {
  const placed = store.devices.filter((d) => d.on_canvas)
  if (placed.length === 0) {
    return { x: 120, y: 120 }
  }
  const cleanRoom = (room || '').trim()
  if (cleanRoom) {
    const sameRoom = placed.filter((d) => (d.room || '').trim() === cleanRoom && (d.region || '').trim() === (region || '').trim())
    if (sameRoom.length > 0) {
      const baseX = Math.min(...sameRoom.map((d) => d.canvas_x))
      const baseY = Math.min(...sameRoom.map((d) => d.canvas_y))
      const col = sameRoom.length % 2
      const row = Math.floor(sameRoom.length / 2)
      return { x: baseX + col * 240, y: baseY + row * 135 }
    }
  }
  const maxRight = Math.max(...placed.map((d) => d.canvas_x + 190))
  return { x: maxRight + 130, y: 120 }
}

async function placeExistingDeviceSmart(dev: ProjectDevice) {
  const spot = computeSmartCanvasSpot(dev.region, dev.room)
  await placeExistingDeviceToCanvas(dev.id, spot.x, spot.y)
}

async function placeExistingDeviceToCanvas(deviceId: string, x: number, y: number) {
  if (!store.currentProject) return
  try {
    await api.patchPositions(store.currentProject.id, [{ id: deviceId, on_canvas: true, canvas_x: x, canvas_y: y }])
    await store.reloadProjectAll()
    setTimeout(() => canvasRef.value?.fitView(), 80)
    ElMessage.success('设备已放入拓扑画布')
  } catch (e: any) {
    ElMessage.error(e.message)
  }
}

// Add / Edit Device Modal
const devModalVisible = ref(false)
const editingDevId = ref<string | null>(null)
const useAutoSpotOnCreate = ref(false)
const addDevForm = reactive<{
  isChassis: boolean
  template_id: string
  hostname: string
  role: string
  region: string
  room: string
  cabinet: string
  u_start: number | undefined
  u_height: number
  mgmt_ip: string
  remark: string
  on_canvas: boolean
  canvas_x: number
  canvas_y: number
}>({
  isChassis: false,
  template_id: '',
  hostname: '',
  role: '',
  region: '',
  room: '',
  cabinet: '',
  u_start: undefined,
  u_height: 1,
  mgmt_ip: '',
  remark: '',
  on_canvas: true,
  canvas_x: 200,
  canvas_y: 160
})

// Project Settings & Init Prompt
const projectSettingsVisible = ref(false)
const projectSettingsInitMode = ref(false)

function openProjectSettingsModal(initMode = false) {
  projectSettingsInitMode.value = initMode
  projectSettingsVisible.value = true
}

watch(
  [() => store.currentProject?.id, () => store.loadingProject],
  ([pid, loading]) => {
    if (!loading && pid && !store.projectSettings.setup_completed && !projectSettingsVisible.value) {
      openProjectSettingsModal(true)
    }
  },
  { immediate: true }
)

watch(
  () => addDevForm.room,
  (room) => {
    const mappedRegion = room ? store.roomRegionMap[room.trim()] : ''
    if (mappedRegion && !addDevForm.region?.trim()) {
      addDevForm.region = mappedRegion
    }
  }
)

watch(
  () => inspForm.room,
  (room) => {
    const mappedRegion = room ? store.roomRegionMap[room.trim()] : ''
    if (mappedRegion && !inspForm.region?.trim()) {
      inspForm.region = mappedRegion
    }
  }
)

function suggestHostname(category: string, isChassis: boolean): string {
  const prefix = isChassis
    ? 'Core-SW'
    : category === 'Firewall'
      ? 'FW'
      : category === 'Router'
        ? 'RT'
        : category === 'Server'
          ? 'SRV'
          : 'SW'
  const idx = store.devices.length + 1
  return `${prefix}-${String(idx).padStart(2, '0')}`
}

function openAddDeviceDialog(tpl: DeviceTemplate, x: number, y: number, onCanvas: boolean, autoSpot = false) {
  editingDevId.value = null
  useAutoSpotOnCreate.value = autoSpot
  addDevForm.isChassis = tpl.form_factor === 'chassis'
  addDevForm.template_id = tpl.id
  addDevForm.hostname = suggestHostname(tpl.category, tpl.form_factor === 'chassis')
  addDevForm.role = tpl.category === 'Server' ? '业务服务器' : tpl.category === 'Firewall' ? '安全防火墙' : '交换机'
  const defRoom = store.projectSettings.default_room || store.uniqueRooms[0] || ''
  const defRegion =
    store.projectSettings.default_region ||
    (defRoom ? store.roomRegionMap[defRoom] : '') ||
    store.uniqueRegions[0] ||
    ''
  addDevForm.region = defRegion
  addDevForm.room = defRoom
  addDevForm.u_start = undefined
  addDevForm.u_height = tpl.u_height
  addDevForm.mgmt_ip = ''
  addDevForm.remark = ''
  addDevForm.on_canvas = onCanvas
  addDevForm.canvas_x = x
  addDevForm.canvas_y = y
  devModalVisible.value = true
}

function openNewChassisInstanceModal() {
  const firstChassis = store.chassisTemplates[0]
  if (!firstChassis) {
    ElMessage.warning('请先在全局设备中心添加框式机框模板')
    return
  }
  openAddDeviceDialog(firstChassis, 240, 180, false)
}

function onAddTemplateChanged() {
  const tpl = store.templates.find((t) => t.id === addDevForm.template_id)
  if (tpl) {
    addDevForm.u_height = tpl.u_height
  }
}

function openEditDeviceDialog(dev: ProjectDevice) {
  editingDevId.value = dev.id
  addDevForm.isChassis = dev.form_factor === 'chassis'
  addDevForm.template_id = dev.template_id
  addDevForm.hostname = dev.hostname
  addDevForm.role = dev.role
  addDevForm.region = dev.region
  addDevForm.room = dev.room
  addDevForm.cabinet = dev.cabinet
  addDevForm.u_start = dev.u_start ?? undefined
  addDevForm.u_height = dev.u_height
  addDevForm.mgmt_ip = dev.mgmt_ip
  addDevForm.remark = dev.remark
  addDevForm.on_canvas = dev.on_canvas
  addDevForm.canvas_x = dev.canvas_x
  addDevForm.canvas_y = dev.canvas_y
  devModalVisible.value = true
}

async function submitAddOrEditDevice() {
  if (!store.currentProject) return
  if (!addDevForm.hostname.trim()) {
    ElMessage.warning('请输入设备名称')
    return
  }
  try {
    if (editingDevId.value) {
      const res = await api.updateDevice(store.currentProject.id, editingDevId.value, {
        hostname: addDevForm.hostname,
        role: addDevForm.role,
        region: addDevForm.region,
        room: addDevForm.room,
        cabinet: addDevForm.cabinet,
        u_start: addDevForm.u_start ?? null,
        u_height: addDevForm.u_height,
        mgmt_ip: addDevForm.mgmt_ip,
        remark: addDevForm.remark
      })
      await store.reloadProjectAll()
      devModalVisible.value = false
      ElMessage.success('设备信息已更新')
      if (res.media_warnings?.length) {
        ElNotification({
          title: '跨机房介质核查提醒',
          message: res.media_warnings.join('；'),
          type: 'warning',
          duration: 8000
        })
      }
    } else {
      let cx = addDevForm.canvas_x
      let cy = addDevForm.canvas_y
      if (useAutoSpotOnCreate.value) {
        const spot = computeSmartCanvasSpot(addDevForm.region, addDevForm.room)
        cx = spot.x
        cy = spot.y
      }
      const created = await api.createDevice(store.currentProject.id, {
        hostname: addDevForm.hostname,
        template_id: addDevForm.template_id,
        role: addDevForm.role,
        region: addDevForm.region,
        room: addDevForm.room,
        cabinet: addDevForm.cabinet,
        u_start: addDevForm.u_start ?? null,
        u_height: addDevForm.u_height,
        mgmt_ip: addDevForm.mgmt_ip,
        on_canvas: addDevForm.on_canvas,
        canvas_x: cx,
        canvas_y: cy,
        remark: addDevForm.remark
      })
      await store.reloadProjectAll()
      devModalVisible.value = false
      if (created.form_factor === 'chassis') {
        openChassisCardConfig(created)
      } else {
        ElMessage.success(`已添加设备 [${created.hostname}]`)
      }
    }
  } catch (e: any) {
    ElMessage.error(e.message)
  }
}

// Chassis Configurator
const chassisModalVisible = ref(false)
const chassisTargetDevice = ref<ProjectDevice | null>(null)
function openChassisCardConfig(dev: ProjectDevice) {
  chassisTargetDevice.value = dev
  chassisModalVisible.value = true
}

// Link Creator / Editor
const linkModalVisible = ref(false)
const linkSrcDevId = ref('')
const linkSrcIfId = ref('')
const linkDstDevId = ref('')
const linkDstIfId = ref('')
const editingLink = ref<ProjectLink | null>(null)

function openCreateLinkModal(srcId: string, dstId: string, srcIfId = '', dstIfId = '') {
  if (store.devices.length < 2) {
    ElMessage.warning('项目中至少需要有 2 台设备才能创建互联连线')
    return
  }
  editingLink.value = null
  linkSrcDevId.value = srcId
  linkSrcIfId.value = srcIfId
  linkDstDevId.value = dstId
  linkDstIfId.value = dstIfId
  linkModalVisible.value = true
}

function onCanvasRequestConnect({
  srcDeviceId,
  srcInterfaceId = '',
  dstDeviceId,
  dstInterfaceId = ''
}: {
  srcDeviceId: string
  srcInterfaceId?: string
  dstDeviceId: string
  dstInterfaceId?: string
}) {
  openCreateLinkModal(srcDeviceId, dstDeviceId, srcInterfaceId, dstInterfaceId)
}

function openEditLinkModal(lnk: ProjectLink) {
  editingLink.value = lnk
  linkModalVisible.value = true
}

// Batch Cable Length & Rack Drawer
const batchLengthVisible = ref(false)
const batchSelectedIds = ref<string[]>([])
const rackDrawerVisible = ref(false)

function openBatchLength(ids: string[]) {
  batchSelectedIds.value = ids
  batchLengthVisible.value = true
}

// Excel Import & Exports
async function handleExcelCommand(cmd: string) {
  if (!store.currentProject) return
  if (cmd === 'template') {
    await api.downloadExcelTemplate(store.currentProject.id)
  } else if (cmd === 'import') {
    excelInputRef.value?.click()
  }
}

async function onExcelFileChosen(ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || !store.currentProject) return
  try {
    const rep = await api.importDevicesExcel(store.currentProject.id, file)
    await store.reloadProjectAll()
    setTimeout(() => canvasRef.value?.fitView(), 120)
    const msgLines = [
      `新增设备 ${rep.created_count} 台，增量更新 ${rep.updated_count} 台。`,
      rep.u_conflict_count > 0 ? `⚠️ 检测到 ${rep.u_conflict_count} 台设备存在机柜 U 位冲突，请打开机柜立面图核查。` : '',
      rep.chassis_pending > 0 ? `提示：有 ${rep.chassis_pending} 台框式设备待选配板卡后入画布。` : '',
      rep.row_errors?.length ? `跳过/提示 (${rep.row_errors.length})：${rep.row_errors.slice(0, 3).join('；')}` : ''
    ].filter(Boolean)
    ElNotification({
      title: 'Excel 增量合并导入完成',
      message: msgLines.join('\n'),
      type: rep.row_errors?.length || rep.u_conflict_count > 0 ? 'warning' : 'success',
      duration: 9000
    })
  } catch (e: any) {
    ElMessage.error(e.message)
  }
}

async function handleExportLLD() {
  if (!store.currentProject) return
  exportingLLD.value = true
  try {
    const pngDataUrl = (await canvasRef.value?.exportPNGDataURL(2)) || ''
    await api.exportLLDWorkbook(store.currentProject.id, pngDataUrl)
    ElMessage.success('6-Sheet Excel LLD 台账（含拓扑图与机柜立面排布图）导出成功')
  } catch (e: any) {
    ElMessage.error(e.message)
  } finally {
    exportingLLD.value = false
  }
}

function downloadDataUri(dataUri: string, filename: string) {
  const a = document.createElement('a')
  a.href = dataUri
  a.download = filename
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
}

async function handleExportGraphic(cmd: string) {
  if (!store.currentProject || !canvasRef.value) return
  const pName = store.currentProject.name
  try {
    if (cmd === 'png2x' || cmd === 'png4x') {
      const scale = cmd === 'png4x' ? 4 : 2
      const uri = await canvasRef.value.exportPNGDataURL(scale)
      if (!uri) {
        ElMessage.warning('当前拓扑画布为空')
        return
      }
      downloadDataUri(uri, `${pName}_物理拓扑图_${scale}x.png`)
    } else if (cmd === 'svg') {
      const svg = await canvasRef.value.exportSVGString()
      if (!svg) {
        ElMessage.warning('当前拓扑画布为空')
        return
      }
      const blob = new Blob([svg], { type: 'image/svg+xml;charset=utf-8' })
      const url = URL.createObjectURL(blob)
      downloadDataUri(url, `${pName}_物理拓扑矢量图.svg`)
      setTimeout(() => URL.revokeObjectURL(url), 2000)
    } else if (cmd === 'pdf_a3') {
      const svg = await canvasRef.value.exportSVGString()
      const png = await canvasRef.value.exportPNGDataURL(2)
      await api.exportTopologyPDF(store.currentProject.id, {
        svg_markup: svg,
        image_data_url: png,
        paper_size: 'A3'
      })
      ElMessage.success('带工程图框的矢量 PDF 已导出')
    }
  } catch (e: any) {
    ElMessage.error(e.message)
  }
}

async function handleShutdown() {
  try {
    await ElMessageBox.confirm('确定安全关闭本地 LingTopo 服务进程吗？', '安全退出', { type: 'info' })
    await api.shutdownSystem()
    ElMessage.success('服务已安全退出')
  } catch {
    // cancelled
  }
}
</script>

<style scoped>
.workspace-shell {
  height: 100vh;
  width: 100vw;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  background: #f1f5f9;
}
.ws-topbar {
  height: 48px;
  min-height: 48px;
  background: #0f172a;
  color: #f8fafc;
  padding: 0 14px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
}
.ws-left,
.ws-center,
.ws-right {
  display: flex;
  align-items: center;
  gap: 8px;
}
.proj-switcher {
  display: flex;
  align-items: center;
  gap: 6px;
}
.proj-badge {
  font-size: 12px;
  color: #94a3b8;
}
.top-err-dot {
  background: #ef4444;
  color: #fff;
  padding: 0 5px;
  border-radius: 8px;
  font-size: 11px;
  margin-left: 3px;
}
.ws-body {
  flex: 1;
  display: flex;
  overflow: hidden;
}
.left-palette {
  width: 248px;
  min-width: 248px;
  background: #ffffff;
  border-right: 1px solid #cbd5e1;
  display: flex;
  flex-direction: column;
}
.palette-tabs {
  flex: 1;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.palette-tabs :deep(.el-tabs__content) {
  flex: 1;
  overflow: hidden;
  padding: 0;
}
.palette-tabs :deep(.el-tab-pane) {
  height: 100%;
}
.palette-inner {
  height: 100%;
  display: flex;
  flex-direction: column;
  padding: 8px 10px;
}
.drag-tip {
  font-size: 11.5px;
  color: #64748b;
  margin: 6px 0;
  line-height: 1.4;
}
.tpl-list {
  flex: 1;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 7px;
  padding-right: 2px;
}
.tpl-card {
  border: 1px solid #e2e8f0;
  border-radius: 6px;
  padding: 7px 9px;
  background: #f8fafc;
  cursor: grab;
  transition: all 0.15s;
}
.tpl-card:hover {
  border-color: #3b82f6;
  background: #eff6ff;
}
.tpl-card.locked {
  cursor: default;
  background: #fffbeb;
  border-color: #fde68a;
}
.tpl-row1 {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 3px;
}
.cat-chip {
  font-size: 10.5px;
  font-weight: 700;
  padding: 1px 6px;
  border-radius: 3px;
  background: #dbeafe;
  color: #1e40af;
}
.cat-chip.firewall {
  background: #ffedd5;
  color: #9a3412;
}
.cat-chip.router {
  background: #ccfbf1;
  color: #115e59;
}
.cat-chip.server {
  background: #e2e8f0;
  color: #334155;
}
.u-chip {
  font-size: 11px;
  color: #64748b;
}
.tpl-model {
  font-size: 12.5px;
  font-weight: 700;
  color: #0f172a;
}
.tpl-desc {
  font-size: 11px;
  color: #64748b;
  margin-top: 2px;
}
.chassis-btns {
  display: flex;
  justify-content: space-between;
  margin-top: 4px;
}
.empty-chassis {
  text-align: center;
  color: #94a3b8;
  font-size: 12px;
  padding: 24px 0;
}
.center-workarea {
  flex: 1;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.right-inspector {
  width: 268px;
  min-width: 268px;
  background: #ffffff;
  border-left: 1px solid #cbd5e1;
  padding: 10px 12px;
  overflow-y: auto;
}
.insp-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding-bottom: 8px;
  margin-bottom: 10px;
  border-bottom: 1px solid #e2e8f0;
  font-size: 13.5px;
}
.insp-actions {
  display: flex;
  gap: 6px;
  margin-top: 10px;
}
</style>
