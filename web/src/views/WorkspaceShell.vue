<template>
  <div class="workspace-shell">
    <!-- 44px Compact Top Bar -->
    <header class="ws-topbar">
      <div class="ws-left">
        <n-tooltip trigger="hover">
          <template #trigger>
            <n-button size="small" quaternary class="top-ghost-btn" @click="handleExitToHub">
              <template #icon><ArrowLeft :size="15" /></template>
              项目列表
            </n-button>
          </template>
          返回工程项目中心
        </n-tooltip>

        <div class="top-divider"></div>

        <div class="proj-switcher">
          <FolderKanban :size="14" class="proj-icon" />
          <n-select
            :value="store.currentProject?.id"
            :options="projectOptions"
            filterable
            size="small"
            class="proj-select"
            @update:value="handleSwitchProject"
          />
        </div>

        <span v-if="projMetaBadge" class="proj-meta-chip">{{ projMetaBadge }}</span>
      </div>

      <div class="ws-right-group">
        <n-button size="small" quaternary class="top-ghost-btn" @click="cmdPaletteVisible = true">
          <template #icon><Search :size="13" /></template>
          Ctrl+K 速跳
        </n-button>

        <n-badge
          :value="store.healthErrorCount > 0 ? store.healthErrorCount : store.healthWarningCount"
          :show="store.healthErrorCount > 0 || store.healthWarningCount > 0"
          :type="store.healthErrorCount > 0 ? 'error' : 'warning'"
          :offset="[-4, 2]"
        >
          <n-button
            size="small"
            quaternary
            class="top-ghost-btn"
            :class="{ 'is-active': store.healthPanelOpen }"
            @click="void store.toggleHealthPanel()"
          >
            <template #icon><ShieldCheck :size="14" /></template>
            自检 (Alt+H)
          </n-button>
        </n-badge>

        <n-button size="small" quaternary class="top-ghost-btn accent" @click="$emit('open-device-center')">
          <template #icon><Cpu :size="14" /></template>
          全局设备中心
        </n-button>

        <n-button size="small" quaternary class="top-ghost-btn" @click="backupModalVisible = true">
          <template #icon><Archive :size="14" /></template>
          快照/回收站
        </n-button>

        <n-dropdown trigger="click" :options="quickImportOptions" @select="handleQuickImport">
          <n-button size="small" quaternary class="top-ghost-btn">
            <template #icon><FileUp :size="14" /></template>
            快速导入
            <ChevronDown :size="12" style="margin-left: 3px; opacity: 0.7" />
          </n-button>
        </n-dropdown>
        <input ref="excelInputRef" type="file" accept=".xlsx" style="display: none" @change="onExcelFileChosen" />

        <n-button
          size="small"
          type="success"
          :secondary="store.activeView === 'export'"
          @click="handleRailNav('export')"
        >
          <template #icon><FileSpreadsheet :size="14" /></template>
          交付与导出中心
        </n-button>

        <div class="top-divider"></div>

        <n-tooltip trigger="hover">
          <template #trigger>
            <n-button size="small" quaternary circle class="top-exit-btn" @click="handleShutdown">
              <template #icon><Power :size="15" /></template>
            </n-button>
          </template>
          安全退出本地服务
        </n-tooltip>
      </div>
    </header>

    <!-- Shell Body: 64px Activity Rail + Main Stage -->
    <div class="shell-body">
      <nav class="activity-rail" aria-label="工作区模块导航">
        <button
          v-for="item in railItems"
          :key="item.key"
          class="rail-btn"
          :class="{ active: isRailActive(item.key) }"
          :title="`${item.label} (${item.shortcut})`"
          @click="handleRailNav(item.key)"
        >
          <div class="rail-ico-wrap">
            <component :is="item.icon" :size="18" />
            <span v-if="item.badge && item.badge > 0" class="rail-badge tabular-nums">{{ item.badge }}</span>
          </div>
          <span class="rail-lbl">{{ item.label }}</span>
        </button>
      </nav>

      <main class="main-stage">
        <!-- Kept-Alive Topology View (with offscreen capture class support) -->
        <div
          class="topo-keepalive-host"
          :class="{
            'is-active': store.activeView === 'topology' && !offscreenCaptureActive,
            'is-offscreen': offscreenCaptureActive,
            'is-hidden': store.activeView !== 'topology' && !offscreenCaptureActive
          }"
        >
          <TopologyStudioView
            ref="topoStudioRef"
            :active="store.activeView === 'topology'"
            @open-device-center="$emit('open-device-center')"
            @create-device="openCreateDeviceModal(null, 200, 160, true, true)"
            @batch-create="batchCreateVisible = true"
            @create-from-template="({ template, x, y, onCanvas, autoSpot }) => openCreateDeviceModal(template, x, y, onCanvas, autoSpot)"
            @place-smart="placeExistingDeviceSmart"
            @place-at="({ deviceId, x, y }) => placeExistingDeviceToCanvas(deviceId, x, y)"
            @connect-devices="onCanvasRequestConnect"
            @edit-link="openEditLinkModal"
            @change-template="openChangeTemplateModal"
          />
        </div>

        <!-- Independent Full-Viewport Device Ledger View -->
        <DeviceLedgerView
          v-if="store.activeView === 'devices'"
          @create-device="openCreateDeviceModal(null, 200, 160, false, true)"
          @batch-create="batchCreateVisible = true"
          @import-excel="excelInputRef?.click()"
          @change-template="openChangeTemplateModal"
          @locate-canvas="locateDeviceOnCanvas"
          @locate-rack="locateDeviceInRack"
          @export-port-panels="openPortPanelExportModal"
        />

        <!-- Independent Full-Viewport Link & 15k Port Matrix View -->
        <LinkMatrixView
          v-if="store.activeView === 'links'"
          @create-link="openCreateLinkModal('', '')"
          @create-mgmt-link="(did: string) => openCreateLinkModal(did, '')"
          @create-link-from-port="({ deviceId, interfaceId }) => openCreateLinkModal(deviceId, '', interfaceId, '')"
          @edit-link="openEditLinkModal"
          @restore-topology="topoRestoreVisible = true"
        />

        <!-- Independent Full-Viewport L2/L3 Network Planning View -->
        <NetworkPlanView v-if="store.activeView === 'network'" />

        <!-- Independent Full-Viewport Rack Elevation Studio View -->
        <RackStudioView v-if="store.activeView === 'racks'" />

        <!-- Independent Full-Viewport BOM Procurement Center View -->
        <BomCenterView
          v-if="store.activeView === 'bom'"
          @open-export-center="handleRailNav('export')"
        />

        <!-- Independent Full-Viewport Export & Delivery Center View -->
        <ExportCenterView
          v-if="store.activeView === 'export'"
          ref="exportCenterViewRef"
          :capture-p-n-g="captureCanvasPNG"
          :capture-s-v-g="captureCanvasSVG"
          @goto-titleblock="onExportGotoTitleBlock"
          @open-port-panel-export="openPortPanelExportModal([])"
        />

        <!-- Independent Full-Viewport Project Settings & Title Block View -->
        <ProjectSettingsView v-if="store.activeView === 'settings'" />

        <!-- Global Single Right Dock Slot: HealthIssueSidePanel vs DeviceInspectorPanel -->
        <HealthIssueSidePanel
          v-if="store.healthPanelOpen"
          @locate-issue="onLocateHealthIssue"
          @fix-issue="onFixHealthIssue"
          @open-rules-settings="openHealthRulesSettings"
        />
        <DeviceInspectorPanel
          ref="inspectorPanelRef"
          :mode="store.activeView === 'topology' || store.healthCursorActive ? 'docked' : 'overlay'"
          :width-override="store.healthCursorActive ? 400 : undefined"
          @change-template="openChangeTemplateModal"
          @place-canvas="placeExistingDeviceSmart"
          @remove-from-canvas="removeSingleFromCanvas"
        >
          <template v-if="store.healthCursorActive && store.currentHealthCursorIssue" #top-banner>
            <div class="health-cursor-banner">
              <div class="hcb-left">
                <span class="hcb-pos tabular-nums">
                  问题 {{ store.healthCursorIndex + 1 }}/{{ store.healthCursorIssues.length }}
                </span>
                <span class="hcb-rule">{{ store.currentHealthCursorIssue.rule_id }}</span>
              </div>
              <div class="hcb-actions">
                <n-button
                  size="tiny"
                  quaternary
                  :disabled="store.healthCursorIndex <= 0"
                  @click="void stepHealthCursor(-1)"
                >
                  上一条
                </n-button>
                <n-button
                  size="tiny"
                  type="primary"
                  @click="void saveAndNextHealthCursor()"
                >
                  保存并下一条
                </n-button>
                <n-button
                  size="tiny"
                  quaternary
                  :disabled="store.healthCursorIndex >= store.healthCursorIssues.length - 1"
                  @click="void stepHealthCursor(1)"
                >
                  下一条
                </n-button>
                <n-button size="tiny" secondary @click="void store.returnToHealthList()">
                  返回列表
                </n-button>
              </div>
            </div>
          </template>
        </DeviceInspectorPanel>

        <DevicePortPanelModal
          @connect-from-port="({ deviceId, interfaceId }) => openCreateLinkModal(deviceId, '', interfaceId, '')"
          @edit-link="openEditLinkModal"
          @focus-device="focusDeviceAcrossViews"
          @open-batch-export="(did: string) => openPortPanelExportModal([did])"
        />
      </main>
    </div>

    <!-- Unified Single-Device Creation Modal (All Form Factors & Categories) -->
    <n-modal
      v-if="openedModals.createDev || createDevModalVisible"
      v-model:show="createDevModalVisible"
      preset="card"
      :title="createForm.isChassis ? '新增框式机框设备' : '新增单台设备实例'"
      style="width: min(680px, 92vw)"
      :mask-closable="false"
    >
      <n-form :model="createForm" label-placement="top" @submit.prevent="submitCreateDevice">
        <n-grid :cols="2" :x-gap="16">
          <n-form-item-gi label="设备型号模板 (支持盒式与框式)" required :span="2">
            <n-select
              v-model:value="createForm.template_id"
              :options="allTemplateOptions"
              filterable
              @update:value="onCreateTemplateChanged"
            />
          </n-form-item-gi>

          <n-form-item-gi label="设备名称" required>
            <n-input v-model:value="createForm.hostname" placeholder="唯一主机名，如 DC1-Core-SW01" />
          </n-form-item-gi>
          <n-form-item-gi label="设备角色">
            <n-select
              v-model:value="createForm.role"
              :options="roleOptions"
              filterable
              tag
              clearable
              placeholder="如 核心交换机 / 服务器"
            />
          </n-form-item-gi>

          <n-form-item-gi label="所属区域">
            <n-select
              v-model:value="createForm.region"
              :options="regionOptions"
              filterable
              tag
              clearable
              placeholder="选择或输入区域"
            />
          </n-form-item-gi>
          <n-form-item-gi label="所属机房">
            <n-select
              v-model:value="createForm.room"
              :options="roomOptions"
              filterable
              tag
              clearable
              placeholder="选择或输入机房"
            />
          </n-form-item-gi>
        </n-grid>

        <n-grid :cols="3" :x-gap="16">
          <n-form-item-gi label="机柜编号">
            <n-select
              v-model:value="createForm.cabinet"
              :options="cabinetOptions"
              filterable
              tag
              clearable
              placeholder="如 A01"
            />
          </n-form-item-gi>
          <n-form-item-gi label="起始 U 位">
            <n-input-number v-model:value="createForm.u_start" :min="1" :max="60" clearable style="width: 100%" />
          </n-form-item-gi>
          <n-form-item-gi label="占用 U 高">
            <n-input-number v-model:value="createForm.u_height" :min="1" :max="48" style="width: 100%" />
          </n-form-item-gi>
        </n-grid>

        <n-grid :cols="2" :x-gap="16">
          <n-form-item-gi label="设备状态">
            <n-select v-model:value="createForm.status" :options="statusOptions" />
          </n-form-item-gi>
          <n-form-item-gi label="网络层级">
            <n-select
              v-model:value="createForm.tier"
              :options="tierOptions"
              filterable
              tag
              clearable
              placeholder="如 核心 / 汇聚 / 接入"
            />
          </n-form-item-gi>
          <n-form-item-gi label="功耗 (W)">
            <n-input-number v-model:value="createForm.power_w" :min="0" :max="50000" style="width: 100%" />
          </n-form-item-gi>
          <n-form-item-gi label="重量 (kg)">
            <n-input-number v-model:value="createForm.weight_kg" :min="0" :max="2000" :step="0.5" style="width: 100%" />
          </n-form-item-gi>
          <n-form-item-gi label="序列号 (SN)">
            <n-input v-model:value="createForm.serial_no" placeholder="选填设备序列号" />
          </n-form-item-gi>
          <n-form-item-gi label="管理 IP">
            <n-input v-model:value="createForm.mgmt_ip" placeholder="选填，如 10.10.1.1" />
          </n-form-item-gi>
          <n-form-item-gi label="设备标签" :span="2">
            <DeviceTagInput v-model="createForm.tags" :options="tagOptions" size="medium" />
          </n-form-item-gi>
          <n-form-item-gi v-if="!createForm.isChassis" :span="2">
            <n-checkbox v-model:checked="createForm.on_canvas">创建后立即放入拓扑画布</n-checkbox>
          </n-form-item-gi>
          <n-form-item-gi label="节点画布底色" :span="2">
            <div class="insp-color-row">
              <button
                v-for="p in NODE_COLOR_PRESETS"
                :key="p.label"
                type="button"
                class="insp-color-dot"
                :class="{ active: (createForm.canvas_color || '') === p.value }"
                :style="{ background: p.preview }"
                :title="p.label"
                @click="createForm.canvas_color = p.value"
              />
            </div>
          </n-form-item-gi>
          <n-form-item-gi label="备注" :span="2">
            <n-input v-model:value="createForm.remark" placeholder="选填备注" />
          </n-form-item-gi>
        </n-grid>
      </n-form>

      <template #footer>
        <div class="modal-footer-end">
          <n-button @click="createDevModalVisible = false">取消</n-button>
          <n-button type="primary" :loading="creatingDevice" @click="submitCreateDevice">
            {{ createForm.isChassis ? '创建并配置槽位板卡 →' : '确认创建' }}
          </n-button>
        </div>
      </template>
    </n-modal>

    <!-- Modals & Transitional Drawers -->
    <GlobalCommandPalette
      v-if="openedModals.cmdPalette || cmdPaletteVisible"
      v-model="cmdPaletteVisible"
      @navigate="onPaletteNavigate"
    />
    <ProjectSettingsModal
      v-if="openedModals.projectSettings || projectSettingsVisible"
      v-model="projectSettingsVisible"
      :init-mode="projectSettingsInitMode"
      :initial-tab="projectSettingsInitialTab"
    />
    <LinkCreatorModal
      v-if="openedModals.linkModal || linkModalVisible"
      v-model="linkModalVisible"
      :initial-src-device-id="linkSrcDevId"
      :initial-src-interface-id="linkSrcIfId"
      :initial-dst-device-id="linkDstDevId"
      :initial-dst-interface-id="linkDstIfId"
      :edit-link="editingLink"
    />
    <TopologyRestoreModal
      v-if="openedModals.topoRestore || topoRestoreVisible"
      v-model="topoRestoreVisible"
      @restored="onTopologyRestored"
      @request-import-devices="excelInputRef?.click()"
      @config-chassis="(d) => store.openInspector(d.id, 'chassis')"
    />
    <BackupRecycleModal
      v-if="openedModals.backupModal || backupModalVisible"
      v-model="backupModalVisible"
    />
    <BatchCreateDevicesModal
      v-if="openedModals.batchCreate || batchCreateVisible"
      v-model="batchCreateVisible"
    />
    <ExcelImportPreviewModal
      v-if="openedModals.excelPreview || excelPreviewVisible"
      v-model="excelPreviewVisible"
      :preview="excelPreviewData"
      :committing="committingExcelImport"
      @confirm-import="confirmCommitExcelImport"
    />
    <ChangeDeviceTemplateModal
      v-if="openedModals.changeTemplate || changeTemplateVisible"
      v-model="changeTemplateVisible"
      :device="changeTemplateDevice"
    />
    <PortPanelExportModal
      v-if="openedModals.portPanelExport || portPanelExportVisible"
      v-model="portPanelExportVisible"
      :initial-selected-ids="portPanelExportInitialIds"
      @exported="exportCenterViewRef?.loadHistory?.()"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch, nextTick, onMounted, onBeforeUnmount, h, defineAsyncComponent } from 'vue'
import {
  NButton,
  NSelect,
  NInput,
  NInputNumber,
  NCheckbox,
  NBadge,
  NDropdown,
  NTooltip,
  NModal,
  NForm,
  NFormItemGi,
  NGrid,
  useMessage,
  useDialog,
  useNotification
} from 'naive-ui'
import {
  ArrowLeft,
  FolderKanban,
  SlidersHorizontal,
  Cpu,
  FileUp,
  ChevronDown,
  Server,
  FileSpreadsheet,
  Power,
  Search,
  Network,
  ShieldCheck,
  Archive,
  LayoutGrid,
  Cable,
  Layers,
  Package
} from 'lucide-vue-next'
import { useWorkspaceStore, type WorkspaceViewKey } from '@/stores/workspace'
import { useNavigationStore } from '@/stores/navigation'
import { api } from '@/api/client'
import TopologyStudioView from '@/views/workspace/TopologyStudioView.vue'
const DeviceLedgerView = defineAsyncComponent(() => import('@/views/workspace/DeviceLedgerView.vue'))
const LinkMatrixView = defineAsyncComponent(() => import('@/views/workspace/LinkMatrixView.vue'))
const NetworkPlanView = defineAsyncComponent(() => import('@/views/workspace/NetworkPlanView.vue'))
const RackStudioView = defineAsyncComponent(() => import('@/views/workspace/RackStudioView.vue'))
const BomCenterView = defineAsyncComponent(() => import('@/views/workspace/BomCenterView.vue'))
const ProjectSettingsView = defineAsyncComponent(() => import('@/views/workspace/ProjectSettingsView.vue'))
import DeviceInspectorPanel from '@/components/common/DeviceInspectorPanel.vue'
import DevicePortPanelModal from '@/components/common/DevicePortPanelModal.vue'
import HealthIssueSidePanel from '@/components/common/HealthIssueSidePanel.vue'
import GlobalCommandPalette from '@/components/common/GlobalCommandPalette.vue'
import ProjectSettingsModal from '@/components/ProjectSettingsModal.vue'
import LinkCreatorModal from '@/components/LinkCreatorModal.vue'
import TopologyRestoreModal from '@/components/TopologyRestoreModal.vue'
import BackupRecycleModal from '@/components/BackupRecycleModal.vue'
import BatchCreateDevicesModal from '@/components/BatchCreateDevicesModal.vue'
import ExcelImportPreviewModal from '@/components/ExcelImportPreviewModal.vue'
import ChangeDeviceTemplateModal from '@/components/ChangeDeviceTemplateModal.vue'
import ExportCenterView from '@/views/workspace/ExportCenterView.vue'
import PortPanelExportModal from '@/components/PortPanelExportModal.vue'
import { NODE_COLOR_PRESETS } from '@/utils/canvas_theme'
import DeviceTagInput from '@/components/common/DeviceTagInput.vue'
import { normalizeDeviceTags, projectTagOptions } from '@/utils/device_tags'
import type {
  DeviceStatus,
  DeviceTemplate,
  ExcelImportPreviewResponse,
  HealthCheckIssue,
  ProjectDevice,
  ProjectLink
} from '@/types/models'

defineEmits<{ (e: 'open-device-center'): void }>()

const store = useWorkspaceStore()
const navigation = useNavigationStore()
const message = useMessage()
const dialog = useDialog()
const notification = useNotification()

const topoStudioRef = ref<InstanceType<typeof TopologyStudioView> | null>(null)
const inspectorPanelRef = ref<InstanceType<typeof DeviceInspectorPanel> | null>(null)
const exportCenterViewRef = ref<InstanceType<typeof ExportCenterView> | null>(null)
const excelInputRef = ref<HTMLInputElement | null>(null)

const cmdPaletteVisible = ref(false)
const backupModalVisible = computed({
  get: () => navigation.panel === 'backups',
  set: (visible: boolean) => {
    if (visible) navigation.panel = 'backups'
    else if (navigation.panel === 'backups') navigation.panel = ''
  }
})
const batchCreateVisible = ref(false)
const offscreenCaptureActive = ref(false)

const openedModals = reactive({
  createDev: false,
  cmdPalette: false,
  projectSettings: false,
  linkModal: false,
  topoRestore: false,
  backupModal: false,
  batchCreate: false,
  excelPreview: false,
  changeTemplate: false,
  portPanelExport: false
})

const portPanelExportVisible = ref(false)
const portPanelExportInitialIds = ref<string[]>([])
function openPortPanelExportModal(deviceIds: string[] = []) {
  openedModals.portPanelExport = true
  portPanelExportInitialIds.value = [...deviceIds]
  portPanelExportVisible.value = true
}

const changeTemplateVisible = ref(false)
const changeTemplateDevice = ref<ProjectDevice | null>(null)
function openChangeTemplateModal(dev: ProjectDevice) {
  changeTemplateDevice.value = dev
  changeTemplateVisible.value = true
}

const excelPreviewVisible = ref(false)
const excelPreviewData = ref<ExcelImportPreviewResponse | null>(null)
const pendingExcelFile = ref<File | null>(null)
const committingExcelImport = ref(false)
let excelPreviewRequest = 0
let excelPreviewContext: ReturnType<typeof store.captureProjectContext> = null
let fitViewTimer: ReturnType<typeof setTimeout> | undefined

function clearFitViewTimer() {
  if (fitViewTimer !== undefined) clearTimeout(fitViewTimer)
  fitViewTimer = undefined
}

function scheduleFitView(delay: number) {
  clearFitViewTimer()
  const context = store.captureProjectContext()
  if (!context) return
  fitViewTimer = setTimeout(() => {
    fitViewTimer = undefined
    if (store.isProjectContextCurrent(context)) topoStudioRef.value?.fitView()
  }, delay)
}

const projectOptions = computed(() => store.projects.map((p) => ({ label: p.name, value: p.id })))
const projMetaBadge = computed(() => {
  const p = store.currentProject
  if (!p) return ''
  return [p.project_code, p.version].filter(Boolean).join(' · ')
})

const railItems = computed(() => [
  { key: 'topology' as WorkspaceViewKey, label: '拓扑画布', shortcut: 'Alt+1', icon: Network, badge: 0 },
  { key: 'devices' as WorkspaceViewKey, label: '设备管理', shortcut: 'Alt+2', icon: LayoutGrid, badge: store.devices.length },
  { key: 'links' as WorkspaceViewKey, label: '连线端口', shortcut: 'Alt+3', icon: Cable, badge: store.links.length },
  { key: 'network' as WorkspaceViewKey, label: '网络规划', shortcut: 'Alt+4', icon: Layers, badge: store.vlans.length + store.ipPrefixes.length },
  { key: 'racks' as WorkspaceViewKey, label: '机柜排布', shortcut: 'Alt+5', icon: Server, badge: store.uConflictCount },
  { key: 'bom' as WorkspaceViewKey, label: '物料BOM', shortcut: 'Alt+6', icon: Package, badge: 0 },
  { key: 'export' as WorkspaceViewKey, label: '交付出图', shortcut: 'Alt+7', icon: FileSpreadsheet, badge: 0 },
  { key: 'settings' as WorkspaceViewKey, label: '项目设置', shortcut: 'Alt+8', icon: SlidersHorizontal, badge: 0 }
])

function isRailActive(key: WorkspaceViewKey): boolean {
  return store.activeView === key
}

async function handleRailNav(key: WorkspaceViewKey) {
  if (key === 'settings') {
    await store.navigateToView('settings', { settingsTab: 'space' })
    return
  }
  await store.navigateToView(key)
}

async function onPaletteNavigate(view: WorkspaceViewKey, payload?: any) {
  if (view === 'topology' && payload?.focusDeviceId) {
    const ok = await store.navigateToView('topology')
    if (ok) {
      await nextTick()
      topoStudioRef.value?.focusDevice(payload.focusDeviceId)
    }
    return
  }
  if (view === 'links' || view === 'racks' || view === 'bom' || view === 'export' || view === 'settings') {
    await store.navigateToView(view, payload)
    return
  }
  await handleRailNav(view)
}

async function handleExitToHub() {
  if (store.inspectorVisible) {
    const ok = await store.closeInspector()
    if (!ok) return
  }
  try { await store.closeCurrentProject() } catch (e: any) { message.error(e?.message || '关闭工程失败') }
}

async function handleSwitchProject(pid: string) {
  if (!pid || pid === store.currentProject?.id) return
  if (store.inspectorVisible) {
    const ok = await store.closeInspector()
    if (!ok) return
  }
  await topoStudioRef.value?.flushPendingSaves?.()
  try { await store.openProject(pid) } catch (e: any) { message.error(e?.message || '切换工程失败') }
}

// --- Offscreen Canvas Screenshot Fallback for Export Center ---
async function withOffscreenCanvas<T>(fn: () => Promise<T>): Promise<T> {
  if (store.activeView === 'topology' && !offscreenCaptureActive.value) {
    return fn()
  }
  offscreenCaptureActive.value = true
  await nextTick()
  topoStudioRef.value?.prepareOffscreenCapture(1440, 900)
  await nextTick()
  try {
    return await fn()
  } finally {
    offscreenCaptureActive.value = false
  }
}

function captureCanvasPNG(scale = 2): Promise<string> {
  return withOffscreenCanvas(() => (topoStudioRef.value ? topoStudioRef.value.exportPNGDataURL(scale) : Promise.resolve('')))
}

function captureCanvasSVG(): Promise<string> {
  return withOffscreenCanvas(() => (topoStudioRef.value ? topoStudioRef.value.exportSVGString() : Promise.resolve('')))
}

// --- Global Workspace Keyboard Shortcuts ---
function onShellKeyDown(ev: KeyboardEvent) {
  if ((ev.ctrlKey || ev.metaKey) && ev.key.toLowerCase() === 'k') {
    ev.preventDefault()
    cmdPaletteVisible.value = !cmdPaletteVisible.value
    return
  }
  if (ev.altKey && !ev.ctrlKey && !ev.metaKey) {
    const k = ev.key.toLowerCase()
    if (k === '1') {
      ev.preventDefault()
      void handleRailNav('topology')
    } else if (k === '2') {
      ev.preventDefault()
      void handleRailNav('devices')
    } else if (k === '3') {
      ev.preventDefault()
      void handleRailNav('links')
    } else if (k === '4') {
      ev.preventDefault()
      void handleRailNav('network')
    } else if (k === '5') {
      ev.preventDefault()
      void handleRailNav('racks')
    } else if (k === '6') {
      ev.preventDefault()
      void handleRailNav('bom')
    } else if (k === '7') {
      ev.preventDefault()
      void handleRailNav('export')
    } else if (k === '8') {
      ev.preventDefault()
      void handleRailNav('settings')
    } else if (k === 'h') {
      ev.preventDefault()
      void store.toggleHealthPanel()
    }
  }
}

onMounted(() => window.addEventListener('keydown', onShellKeyDown))
onBeforeUnmount(() => window.removeEventListener('keydown', onShellKeyDown))

// --- Unified Single-Device Creation Modal ---
const statusOptions: { label: string; value: DeviceStatus }[] = [
  { label: '新增 (新购)', value: 'new' },
  { label: '利旧 (现有)', value: 'reused' },
  { label: '搬迁', value: 'relocated' },
  { label: '替换退网', value: 'retired' }
]
const roleOptions = [
  { label: '核心交换机', value: '核心交换机' },
  { label: '汇聚交换机', value: '汇聚交换机' },
  { label: '接入交换机', value: '接入交换机' },
  { label: '出口防火墙', value: '出口防火墙' },
  { label: '出口路由器', value: '出口路由器' },
  { label: '业务服务器', value: '业务服务器' },
  { label: '存储设备', value: '存储设备' }
]
const tierOptions = [
  { label: '出口 / 边界', value: '出口' },
  { label: '防火墙', value: '防火墙' },
  { label: '路由器', value: '路由器' },
  { label: '核心', value: '核心' },
  { label: '汇聚', value: '汇聚' },
  { label: '接入', value: '接入' },
  { label: 'TOR', value: 'TOR' },
  { label: '服务器', value: '服务器' },
  { label: '存储', value: '存储' }
]

const regionOptions = computed(() => store.uniqueRegions.map((r) => ({ label: r, value: r })))
const roomOptions = computed(() => store.uniqueRooms.map((r) => ({ label: r, value: r })))
const cabinetOptions = computed(() => store.uniqueCabinets.map((c) => ({ label: c, value: c })))

const allTemplateOptions = computed(() =>
  store.projectTemplates.map((t) => ({
    label: `[${t.form_factor === 'chassis' ? '框式' : '盒式'}] ${t.category} · ${t.model} (${t.u_height}U)`,
    value: t.id
  }))
)

const tagOptions = computed(() => projectTagOptions(store.devices))
const createDevModalVisible = ref(false)
const creatingDevice = ref(false)
const useAutoSpotOnCreate = ref(false)
const createForm = reactive<{
  isChassis: boolean
  template_id: string
  hostname: string
  role: string | null
  tier: string | null
  status: DeviceStatus
  serial_no: string
  region: string | null
  room: string | null
  cabinet: string | null
  u_start: number | null
  u_height: number
  power_w: number
  weight_kg: number
  canvas_color: string
  mgmt_ip: string
  tags: string[]
  remark: string
  on_canvas: boolean
  canvas_x: number
  canvas_y: number
}>({
  isChassis: false,
  template_id: '',
  hostname: '',
  role: null,
  tier: null,
  status: 'new',
  serial_no: '',
  region: null,
  room: null,
  cabinet: null,
  u_start: null,
  u_height: 1,
  power_w: 0,
  weight_kg: 0,
  canvas_color: '',
  mgmt_ip: '',
  tags: [],
  remark: '',
  on_canvas: true,
  canvas_x: 200,
  canvas_y: 160
})

let createDeviceRequest = 0
let createDeviceSession = 0
watch(
  createDevModalVisible,
  () => {
    ++createDeviceSession
    ++createDeviceRequest
    creatingDevice.value = false
  },
  { flush: 'sync' }
)
watch(
  [() => store.currentProject?.id, () => store.projectEpoch],
  () => {
    ++createDeviceRequest
    ++excelPreviewRequest
    clearFitViewTimer()
    createDevModalVisible.value = false
    excelPreviewVisible.value = false
    topoRestoreVisible.value = false
    linkModalVisible.value = false
    changeTemplateVisible.value = false
    portPanelExportVisible.value = false
    batchCreateVisible.value = false
    projectSettingsVisible.value = false
    backupModalVisible.value = false
    cmdPaletteVisible.value = false
    pendingExcelFile.value = null
    excelPreviewData.value = null
    excelPreviewContext = null
    changeTemplateDevice.value = null
    editingLink.value = null
    linkSrcDevId.value = ''
    linkSrcIfId.value = ''
    linkDstDevId.value = ''
    linkDstIfId.value = ''
    portPanelExportInitialIds.value = []
    if (excelInputRef.value) excelInputRef.value.value = ''
    creatingDevice.value = false
    createForm.tags = []
  },
  { flush: 'sync' }
)
onBeforeUnmount(() => {
  ++createDeviceSession
  ++createDeviceRequest
  ++excelPreviewRequest
  clearFitViewTimer()
})

watch(
  () => createForm.room,
  (room) => {
    const mappedRegion = room ? store.roomRegionMap[room.trim()] : ''
    if (mappedRegion && !createForm.region?.trim()) {
      createForm.region = mappedRegion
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
        : category === 'Storage'
          ? 'STG'
          : category === 'Server'
            ? 'SRV'
            : 'SW'
  return `${prefix}-${String(store.devices.length + 1).padStart(2, '0')}`
}

function applyTemplateDefaultsToCreateForm(tpl: DeviceTemplate) {
  createForm.isChassis = tpl.form_factor === 'chassis'
  createForm.template_id = tpl.id
  createForm.hostname = suggestHostname(tpl.category, createForm.isChassis)
  createForm.role =
    tpl.category === 'Server'
      ? '业务服务器'
      : tpl.category === 'Firewall'
        ? '出口防火墙'
        : tpl.category === 'Storage'
          ? '存储设备'
          : '交换机'
  createForm.tier =
    createForm.isChassis
      ? '核心'
      : tpl.category === 'Firewall'
        ? '防火墙'
        : tpl.category === 'Router'
          ? '路由器'
          : tpl.category === 'Server'
            ? '服务器'
            : tpl.category === 'Storage'
              ? '存储'
              : null
  createForm.u_height = tpl.u_height
  createForm.power_w = tpl.power_w ?? 0
  createForm.weight_kg = tpl.weight_kg ?? 0
}

function openCreateDeviceModal(
  tpl: DeviceTemplate | null,
  x: number,
  y: number,
  onCanvas: boolean,
  autoSpot = false
) {
  const chosenTpl = tpl || store.projectFixedTemplates[0] || store.projectTemplates[0]
  if (!chosenTpl) {
    message.warning(
      store.projectTemplateScopeRestricted
        ? '当前项目尚未启用任何设备型号，请先在「项目设置 → 设备与光模块」中启用'
        : '请先在全局设备中心添加设备机型模板'
    )
    return
  }
  useAutoSpotOnCreate.value = autoSpot
  applyTemplateDefaultsToCreateForm(chosenTpl)
  const defRoom = store.projectSettings.default_room || store.uniqueRooms[0] || ''
  const defRegion =
    store.projectSettings.default_region ||
    (defRoom ? store.roomRegionMap[defRoom] : '') ||
    store.uniqueRegions[0] ||
    ''
  createForm.region = defRegion || null
  createForm.room = defRoom || null
  createForm.cabinet = null
  createForm.u_start = null
  createForm.canvas_color = ''
  createForm.status = 'new'
  createForm.serial_no = ''
  createForm.mgmt_ip = ''
  createForm.tags = []
  createForm.remark = ''
  createForm.on_canvas = chosenTpl.form_factor === 'chassis' ? false : onCanvas
  createForm.canvas_x = x
  createForm.canvas_y = y
  createDevModalVisible.value = true
}

function onCreateTemplateChanged() {
  const tpl = store.projectTemplates.find((t) => t.id === createForm.template_id)
  if (tpl) applyTemplateDefaultsToCreateForm(tpl)
}

function computeSmartCanvasSpot(region: string, room: string): { x: number; y: number } {
  const placed = store.devices.filter((d) => d.on_canvas)
  if (placed.length === 0) return { x: 120, y: 120 }
  const cleanRoom = (room || '').trim()
  if (cleanRoom) {
    const sameRoom = placed.filter(
      (d) => (d.room || '').trim() === cleanRoom && (d.region || '').trim() === (region || '').trim()
    )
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

async function submitCreateDevice() {
  const context = store.captureProjectContext()
  if (!context || !createDevModalVisible.value || creatingDevice.value) return
  if (!createForm.hostname.trim()) {
    message.warning('请输入设备名称')
    return
  }
  const request = ++createDeviceRequest
  const session = createDeviceSession
  const isCurrentSession = () =>
    request === createDeviceRequest &&
    session === createDeviceSession &&
    createDevModalVisible.value &&
    store.isProjectContextCurrent(context)
  creatingDevice.value = true
  try {
    const tags = normalizeDeviceTags(createForm.tags)
    let cx = createForm.canvas_x
    let cy = createForm.canvas_y
    if (useAutoSpotOnCreate.value) {
      const spot = computeSmartCanvasSpot(createForm.region || '', createForm.room || '')
      cx = spot.x
      cy = spot.y
    }
    const created = await api.createDevice(context.projectId, {
      hostname: createForm.hostname.trim(),
      template_id: createForm.template_id,
      role: createForm.role || '',
      tier: createForm.tier || '',
      status: createForm.status,
      serial_no: createForm.serial_no.trim(),
      region: createForm.region || '',
      room: createForm.room || '',
      cabinet: createForm.cabinet || '',
      u_start: createForm.u_start ?? null,
      u_height: createForm.u_height,
      power_w: createForm.power_w ?? 0,
      weight_kg: createForm.weight_kg ?? 0,
      canvas_color: createForm.canvas_color || '',
      mgmt_ip: createForm.mgmt_ip.trim(),
      tags,
      on_canvas: !createForm.isChassis && createForm.on_canvas,
      canvas_x: cx,
      canvas_y: cy,
      remark: createForm.remark.trim()
    })
    if (!isCurrentSession()) return
    await store.reloadProjectAll(context.projectId)
    if (!isCurrentSession()) return
    if (created.form_factor === 'chassis') {
      await store.openInspector(created.id, 'chassis')
      if (!isCurrentSession()) return
    } else {
      message.success(`已创建设备 [${created.hostname}]`)
    }
    createDevModalVisible.value = false
  } catch (e: any) {
    if (isCurrentSession()) message.error(e.message)
  } finally {
    if (isCurrentSession()) creatingDevice.value = false
  }
}

async function placeExistingDeviceSmart(dev: ProjectDevice) {
  const spot = computeSmartCanvasSpot(dev.region, dev.room)
  await placeExistingDeviceToCanvas(dev.id, spot.x, spot.y)
}

async function placeExistingDeviceToCanvas(deviceId: string, x: number, y: number) {
  const context = store.captureProjectContext()
  if (!context) return
  try {
    await api.patchPositions(context.projectId, [{ id: deviceId, on_canvas: true, canvas_x: x, canvas_y: y }])
    if (!store.isProjectContextCurrent(context)) return
    await store.reloadProjectAll(context.projectId)
    if (!store.isProjectContextCurrent(context)) return
    scheduleFitView(80)
    message.success('设备已放入拓扑画布')
  } catch (e: any) {
    if (store.isProjectContextCurrent(context)) message.error(e.message)
  }
}

async function removeSingleFromCanvas(dev: ProjectDevice) {
  const context = store.captureProjectContext()
  if (!context) return
  const pid = context.projectId
  const undoPatch = { id: dev.id, on_canvas: true, canvas_x: dev.canvas_x, canvas_y: dev.canvas_y }
  try {
    await api.patchPositions(pid, [{ id: dev.id, on_canvas: false, canvas_x: dev.canvas_x, canvas_y: dev.canvas_y }])
    if (!store.isProjectContextCurrent(context)) return
    await store.reloadProjectAll(pid)
    if (!store.isProjectContextCurrent(context)) return
  } catch (e: any) {
    if (store.isProjectContextCurrent(context)) message.error(e.message)
    return
  }
  const notif = notification.info({
    title: '已移出画布（保留台账与连线）',
    content: `已将 [${dev.hostname}] 移出画布。`,
    duration: 6000,
    keepAliveOnHover: true,
    action: () =>
      h(
        NButton,
        {
          text: true,
          type: 'primary',
          onClick: async () => {
            notif.destroy()
            if (!store.isProjectContextCurrent(context)) return
            try {
              await api.patchPositions(pid, [undoPatch])
              if (!store.isProjectContextCurrent(context)) return
              await store.reloadProjectAll(pid)
              if (!store.isProjectContextCurrent(context)) return
              message.success(`已撤销移出 [${dev.hostname}]`)
            } catch (e: any) {
              if (store.isProjectContextCurrent(context)) message.error(e.message)
            }
          }
        },
        { default: () => '撤销移出' }
      )
  })
}

async function locateDeviceOnCanvas(dev: ProjectDevice) {
  const ok = await store.navigateToView('topology', {
    openInspectorDeviceId: dev.id,
    inspectorTab: 'info',
    focusDeviceId: dev.id
  })
  if (ok) {
    await nextTick()
    topoStudioRef.value?.focusDevice(dev.id)
  }
}

async function locateDeviceInRack(dev: ProjectDevice) {
  const devReg = (dev.region || '').trim() || '默认区域'
  const cab = store.racks.find(
    (r) => ((r.region || '').trim() || '默认区域') === devReg && r.room === dev.room && r.cabinet === dev.cabinet
  )
  await store.navigateToView('racks', {
    rackRoom: dev.room || '',
    highlightCabinetId: cab?.id
  })
}

async function focusDeviceAcrossViews(deviceId: string) {
  if (store.activeView === 'topology') {
    topoStudioRef.value?.focusDevice(deviceId)
  }
}

// --- Settings, Link, Rack, Health, Restore, Quick Import ---
const projectSettingsVisible = ref(false)
const projectSettingsInitMode = ref(false)
const projectSettingsInitialTab = ref<'space' | 'meta' | 'health'>('space')
function openProjectSettingsModal(initMode = false, initialTab: 'space' | 'meta' | 'health' = 'space') {
  projectSettingsInitMode.value = initMode
  projectSettingsInitialTab.value = initialTab
  projectSettingsVisible.value = true
}
function openHealthRulesSettings() {
  store.closeHealthPanel()
  void store.navigateToView('settings', { settingsTab: 'health' })
}

function onExportGotoTitleBlock() {
  void store.navigateToView('settings', { settingsTab: 'meta' })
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

const linkModalVisible = ref(false)
const linkSrcDevId = ref('')
const linkSrcIfId = ref('')
const linkDstDevId = ref('')
const linkDstIfId = ref('')
const editingLink = ref<ProjectLink | null>(null)

function openCreateLinkModal(srcId: string, dstId: string, srcIfId = '', dstIfId = '') {
  if (store.devices.length < 2) {
    message.warning('项目中至少需要有 2 台设备才能创建互联连线')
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

const topoRestoreVisible = ref(false)

watch(
  [
    createDevModalVisible,
    cmdPaletteVisible,
    projectSettingsVisible,
    linkModalVisible,
    topoRestoreVisible,
    backupModalVisible,
    batchCreateVisible,
    excelPreviewVisible,
    changeTemplateVisible
  ],
  ([
    createDev,
    cmdPalette,
    projectSettings,
    linkModal,
    topoRestore,
    backupModal,
    batchCreate,
    excelPreview,
    changeTemplate
  ]) => {
    if (createDev) openedModals.createDev = true
    if (cmdPalette) openedModals.cmdPalette = true
    if (projectSettings) openedModals.projectSettings = true
    if (linkModal) openedModals.linkModal = true
    if (topoRestore) openedModals.topoRestore = true
    if (backupModal) openedModals.backupModal = true
    if (batchCreate) openedModals.batchCreate = true
    if (excelPreview) openedModals.excelPreview = true
    if (changeTemplate) openedModals.changeTemplate = true
  },
  { flush: 'sync' }
)

function onTopologyRestored() {
  scheduleFitView(120)
}

const quickImportOptions = [
  { label: '下载设备导入 Excel 标准模板', key: 'excel_tpl' },
  { label: '上传 Excel 增量合并导入设备', key: 'excel_import' },
  { type: 'divider', key: 'd1', label: '' },
  { label: '连线表还原拓扑（Excel 一键建线）', key: 'topo_restore' }
]

async function handleQuickImport(cmd: string) {
  if (!store.currentProject) return
  if (cmd === 'excel_tpl') {
    try {
      await api.downloadExcelTemplate(store.currentProject.id)
    } catch (e: any) {
      message.error(e?.message || '模板下载失败')
    }
  } else if (cmd === 'excel_import') {
    excelInputRef.value?.click()
  } else if (cmd === 'topo_restore') {
    topoRestoreVisible.value = true
  }
}

async function onExcelFileChosen(ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (committingExcelImport.value) return
  const request = ++excelPreviewRequest
  const context = store.captureProjectContext()
  pendingExcelFile.value = null
  excelPreviewData.value = null
  excelPreviewContext = null
  excelPreviewVisible.value = false
  if (!file || !context) return
  const isCurrent = () => request === excelPreviewRequest && store.isProjectContextCurrent(context)
  try {
    const prev = await api.previewDevicesExcel(context.projectId, file)
    if (!isCurrent()) return
    excelPreviewData.value = prev
    pendingExcelFile.value = file
    excelPreviewContext = context
    excelPreviewVisible.value = true
  } catch (e: any) {
    if (isCurrent()) message.error(e.message)
  }
}

async function confirmCommitExcelImport() {
  if (committingExcelImport.value) return
  const context = excelPreviewContext
  if (!excelPreviewVisible.value || !pendingExcelFile.value || !excelPreviewData.value || !context || !store.isProjectContextCurrent(context)) return
  const request = excelPreviewRequest
  const isCurrent = () => request === excelPreviewRequest && store.isProjectContextCurrent(context)
  committingExcelImport.value = true
  try {
    const rep = await api.importDevicesExcel(context.projectId, pendingExcelFile.value)
    if (!isCurrent()) return
    excelPreviewVisible.value = false
    pendingExcelFile.value = null
    excelPreviewData.value = null
    excelPreviewContext = null
    await store.reloadProjectAll(context.projectId)
    if (!isCurrent()) return
    scheduleFitView(120)
    const msgLines = [
      `新增设备 ${rep.created_count} 台（已自动入画布 ${rep.auto_placed_count ?? rep.created_count} 台），增量更新 ${rep.updated_count} 台。`,
      rep.u_conflict_count > 0 ? `检测到 ${rep.u_conflict_count} 台设备存在机柜 U 位冲突。` : '',
      rep.chassis_pending > 0 ? `提示：有 ${rep.chassis_pending} 台框式设备待配置板卡。` : '',
      rep.row_errors?.length ? `跳过/提示 (${rep.row_errors.length})：${rep.row_errors.slice(0, 3).join('；')}` : ''
    ].filter(Boolean)
    const hasWarn = Boolean(rep.row_errors?.length || rep.u_conflict_count > 0)
    notification[hasWarn ? 'warning' : 'success']({
      title: 'Excel 增量合并导入完成',
      content: msgLines.join('\n'),
      duration: hasWarn ? 9000 : 6000
    })
  } catch (e: any) {
    if (isCurrent()) message.error(e.message)
  } finally {
    committingExcelImport.value = false
  }
}

async function onLocateHealthIssue(issue: HealthCheckIssue) {
  if (issue.object_type === 'device') {
    const dev = store.devices.find((d) => d.id === issue.object_id)
    if (dev) {
      await store.openInspector(dev.id, 'info')
      if (store.activeView === 'topology' && dev.on_canvas) {
        topoStudioRef.value?.focusDevice(dev.id)
      }
    }
  } else if (issue.object_type === 'link') {
    const lnk = store.links.find((l) => l.id === issue.object_id)
    if (lnk) {
      await store.navigateToView('links', { linkSubTab: 'links', focusDeviceId: lnk.src_device_id })
    }
  } else if (issue.object_type === 'rack') {
    await store.navigateToView('racks', { highlightCabinetId: issue.object_id })
  } else {
    await store.navigateToView('settings', { settingsTab: 'space' })
  }
}

async function dispatchHealthFix(issue: HealthCheckIssue, list: HealthCheckIssue[], index: number) {
  switch (issue.fix_action) {
    case 'open_network_ipam':
      store.closeHealthPanel()
      await store.navigateToView('network', { networkTab: 'ipam', focusPrefixId: issue.object_id })
      break
    case 'open_network_vlans':
      store.closeHealthPanel()
      await store.navigateToView('network', { networkTab: 'vlans', focusVlanId: issue.object_id })
      break
    case 'open_network_interfaces':
    case 'edit_link_l2l3':
      store.closeHealthPanel()
      await store.navigateToView('network', { networkTab: 'interfaces' })
      break
    case 'trace_vlan_canvas':
      store.closeHealthPanel()
      await store.navigateToView('topology', { canvasViewMode: 'l2_vlan', traceVlanId: issue.object_id })
      break
    case 'open_racks':
      store.closeHealthPanel()
      await store.navigateToView('racks', {
        highlightCabinetId: issue.object_type === 'rack' ? issue.object_id : undefined
      })
      break
    case 'config_chassis': {
      const dev = store.devices.find((d) => d.id === issue.object_id)
      if (dev) {
        store.setHealthCursor(list, index)
        await store.openInspector(dev.id, 'chassis', { fromHealthCursor: true })
      }
      break
    }
    case 'edit_device': {
      const dev = store.devices.find((d) => d.id === issue.object_id)
      const fallbackLink = dev ? null : store.links.find((l) => l.id === issue.object_id)
      const targetDevId = dev?.id || fallbackLink?.src_device_id
      if (targetDevId) {
        store.setHealthCursor(list, index)
        await store.openInspector(targetDevId, 'info', { fromHealthCursor: true })
      }
      break
    }
    case 'project_settings':
      store.closeHealthPanel()
      await store.navigateToView('settings', { settingsTab: 'space' })
      break
    case 'place_canvas': {
      const dev = store.devices.find((d) => d.id === issue.object_id)
      store.closeHealthPanel()
      const ok = await store.navigateToView('topology')
      if (ok && dev) {
        if (!dev.on_canvas) {
          await placeExistingDeviceSmart(dev)
        }
        await nextTick()
        topoStudioRef.value?.focusDevice(dev.id)
      }
      break
    }
    case 'filter_missing_length':
      store.closeHealthPanel()
      await store.navigateToView('links', {
        linkSubTab: 'links',
        onlyMissingLength: true
      })
      break
    case 'edit_link': {
      if (issue.object_type === 'device') {
        const dev = store.devices.find((d) => d.id === issue.object_id)
        if (dev) {
          store.openPortPanel(dev.id)
        }
      } else {
        store.closeHealthPanel()
        await store.navigateToView('links', {
          linkSubTab: 'links',
          openEditLinkId: issue.object_id
        })
      }
      break
    }
    case 'manual':
    default: {
      if (issue.rule_id === 'R-20') {
        store.closeHealthPanel()
        await store.navigateToView('links', {
          linkSubTab: 'oob',
          deviceFilterId: issue.object_id
        })
      } else if (issue.object_type === 'device') {
        const dev = store.devices.find((d) => d.id === issue.object_id)
        if (dev) {
          store.setHealthCursor(list, index)
          await store.openInspector(dev.id, 'info', { fromHealthCursor: true })
          if (store.activeView === 'topology' && dev.on_canvas) {
            topoStudioRef.value?.focusDevice(dev.id)
          }
        }
      } else if (issue.object_type === 'link') {
        store.closeHealthPanel()
        await store.navigateToView('links', {
          linkSubTab: 'links',
          openEditLinkId: issue.object_id
        })
      } else if (issue.object_type === 'rack') {
        store.closeHealthPanel()
        await store.navigateToView('racks', { highlightCabinetId: issue.object_id })
      } else {
        store.closeHealthPanel()
        await store.navigateToView('settings', { settingsTab: 'space' })
      }
      break
    }
  }
}

async function onFixHealthIssue(issue: HealthCheckIssue, list?: HealthCheckIssue[], index?: number) {
  const activeList = list && list.length > 0 ? list : [issue]
  const activeIndex = typeof index === 'number' ? index : 0
  await dispatchHealthFix(issue, activeList, activeIndex)
}

async function stepHealthCursor(delta: number) {
  const list = store.healthCursorIssues
  if (list.length === 0) return
  const nextIdx = Math.max(0, Math.min(store.healthCursorIndex + delta, list.length - 1))
  if (nextIdx === store.healthCursorIndex) return
  const nextIssue = list[nextIdx]
  if (!nextIssue) return
  await dispatchHealthFix(nextIssue, list, nextIdx)
}

async function saveAndNextHealthCursor() {
  if (inspectorPanelRef.value && store.inspectorTab === 'info') {
    const saved = await inspectorPanelRef.value.saveDeviceInfo()
    if (!saved) return
  }
  const list = store.healthCursorIssues
  if (store.healthCursorIndex + 1 < list.length) {
    await stepHealthCursor(1)
    return
  }
  if (store.currentProject) {
    try {
      store.healthReport = await api.runHealthCheck(store.currentProject.id)
    } catch {
      // ignore background refresh errors
    }
  }
  message.success('已完成本轮自检队列全部问题处理')
  await store.returnToHealthList()
}

function handleShutdown() {
  dialog.info({
    title: '安全退出服务',
    content: '确定安全关闭本地 LingTopo 服务进程吗？',
    positiveText: '确认退出',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        await topoStudioRef.value?.flushPendingSaves?.()
        await api.shutdownSystem()
        message.success('服务已安全退出')
      } catch (e: any) {
        message.error(e.message)
      }
    }
  })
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
  height: 44px;
  min-height: 44px;
  background: #0f172a;
  color: #f8fafc;
  padding: 0 12px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  border-bottom: 1px solid #1e293b;
  z-index: 20;
}
.ws-left,
.ws-right-group {
  display: flex;
  align-items: center;
  gap: 5px;
}
.top-divider {
  width: 1px;
  height: 16px;
  background: rgba(148, 163, 184, 0.25);
  margin: 0 2px;
}
.top-ghost-btn {
  color: #e2e8f0 !important;
  font-size: 12px;
}
.top-ghost-btn:hover {
  background: rgba(255, 255, 255, 0.1) !important;
  color: #ffffff !important;
}
.top-ghost-btn.is-active {
  background: rgba(37, 99, 235, 0.35) !important;
  color: #ffffff !important;
}
.health-cursor-banner {
  height: 32px;
  min-height: 32px;
  padding: 0 10px;
  background: #eff6ff;
  border-bottom: 1px solid #bfdbfe;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}
.hcb-left {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}
.hcb-pos {
  font-size: 11.5px;
  font-weight: 700;
  color: #1d4ed8;
}
.hcb-rule {
  font-size: 11px;
  padding: 0 5px;
  border-radius: 4px;
  background: #dbeafe;
  color: #1e40af;
  font-weight: 600;
}
.hcb-actions {
  display: flex;
  align-items: center;
  gap: 2px;
}
.top-ghost-btn.accent {
  color: #93c5fd !important;
}
.top-exit-btn {
  color: #f87171 !important;
}
.proj-switcher {
  display: flex;
  align-items: center;
  gap: 6px;
  background: rgba(255, 255, 255, 0.08);
  padding: 1px 6px 1px 8px;
  border-radius: 6px;
  border: 1px solid rgba(148, 163, 184, 0.2);
  transition: border-color 0.15s ease, background-color 0.15s ease;
}
.proj-switcher:hover,
.proj-switcher:focus-within {
  border-color: rgba(96, 165, 250, 0.6);
  background: rgba(255, 255, 255, 0.12);
}
.proj-icon {
  color: #60a5fa;
  flex-shrink: 0;
}
.proj-select {
  width: 190px;
}
.proj-select :deep(.n-base-selection) {
  background: transparent !important;
  --n-color: transparent !important;
  --n-color-active: transparent !important;
  --n-border: none !important;
  --n-border-hover: none !important;
  --n-border-active: none !important;
  --n-border-focus: none !important;
  --n-box-shadow-active: none !important;
  --n-box-shadow-focus: none !important;
  --n-text-color: #f8fafc !important;
  --n-arrow-color: #cbd5e1 !important;
}
.proj-meta-chip {
  font-size: 11px;
  color: #94a3b8;
  padding: 2px 6px;
  background: rgba(255, 255, 255, 0.06);
  border-radius: 4px;
}
.shell-body {
  flex: 1;
  display: flex;
  min-height: 0;
  overflow: hidden;
}
.activity-rail {
  width: 64px;
  min-width: 64px;
  background: #1e293b;
  border-right: 1px solid #0f172a;
  display: flex;
  flex-direction: column;
  padding: 8px 4px;
  gap: 6px;
}
.rail-btn {
  border: none;
  background: transparent;
  color: #94a3b8;
  border-radius: 8px;
  padding: 8px 2px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 4px;
  cursor: pointer;
  transition: all 0.14s;
}
.rail-btn:hover {
  background: rgba(255, 255, 255, 0.08);
  color: #f8fafc;
}
.rail-btn.active {
  background: #2563eb;
  color: #ffffff;
}
.rail-ico-wrap {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: center;
}
.rail-badge {
  position: absolute;
  top: -5px;
  right: -12px;
  background: #334155;
  color: #e2e8f0;
  font-size: 9.5px;
  padding: 0 4px;
  border-radius: 999px;
  line-height: 14px;
}
.rail-btn.active .rail-badge {
  background: rgba(255, 255, 255, 0.25);
  color: #ffffff;
}
.rail-lbl {
  font-size: 11px;
  font-weight: 500;
  line-height: 1;
}
.main-stage {
  flex: 1;
  position: relative;
  display: flex;
  overflow: hidden;
  min-width: 0;
  min-height: 0;
}
.topo-keepalive-host.is-active {
  flex: 1;
  min-width: 0;
  display: flex;
  height: 100%;
}
.topo-keepalive-host.is-hidden {
  display: none;
}
.topo-keepalive-host.is-offscreen {
  position: fixed;
  left: -10000px;
  top: 0;
  width: 1440px;
  height: 900px;
  visibility: hidden;
  display: flex;
  pointer-events: none;
  z-index: -1;
}
.insp-color-row {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  padding: 2px;
}
.insp-color-dot {
  width: 20px;
  height: 20px;
  border-radius: 50%;
  border: 1.5px solid #cbd5e1;
  cursor: pointer;
}
.insp-color-dot.active {
  border-color: #2563eb;
  box-shadow: 0 0 0 2px rgba(37, 99, 235, 0.25);
}
.modal-footer-end {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>
