<template>
  <aside
    v-if="store.inspectorVisible && store.inspectorDevice"
    class="inspector-panel"
    :class="mode === 'docked' ? 'is-docked' : 'is-overlay'"
    :style="{ width: `${panelWidth}px`, minWidth: `${panelWidth}px` }"
  >
    <slot name="top-banner" />
    <div class="insp-inner-shell">
      <div class="insp-header">
        <div class="insp-title-group">
          <span class="insp-badge">{{ store.inspectorDevice.category }}</span>
          <strong class="insp-title-host mono">{{ store.inspectorDevice.hostname }}</strong>
          <n-tag v-if="isDirty" size="tiny" type="warning" :bordered="false">未保存</n-tag>
        </div>
        <n-button quaternary circle size="tiny" title="关闭面板 (Esc)" @click="requestClose">
          <template #icon><X :size="15" /></template>
        </n-button>
      </div>

      <div class="insp-body-scroll">
        <div v-if="conflictFields.length > 0" class="conflict-banner">
          <div class="conflict-title">
            <AlertTriangle :size="14" />
            <span>以下字段在其他窗口有更新：<strong>{{ conflictLabelsText }}</strong></span>
          </div>
          <div class="conflict-actions">
            <n-button size="tiny" type="warning" secondary @click="adoptRemoteConflicts">采用远端最新</n-button>
            <n-button size="tiny" tertiary @click="keepLocalConflicts">保留我的输入</n-button>
          </div>
        </div>

        <n-tabs
          :value="store.inspectorTab"
          type="line"
          size="small"
          class="insp-tabs"
          @update:value="onTabChange"
        >
          <n-tab-pane name="info" tab="属性与位置">
            <div class="insp-summary-card">
              <div class="insp-model">{{ store.inspectorDevice.vendor }} · {{ store.inspectorDevice.model }}</div>
              <div class="insp-stat-row">
                <span class="insp-stat-lbl">端口占用</span>
                <span class="insp-stat-val tabular-nums">
                  {{ store.inspectorDevice.used_ports }} / {{ store.inspectorDevice.total_ports }}
                </span>
              </div>
              <n-progress
                type="line"
                :percentage="portUsagePercent"
                :show-indicator="false"
                :height="5"
                :border-radius="4"
                color="#2563EB"
                rail-color="#E2E8F0"
              />
              <div v-if="store.inspectorDevice.u_conflict" class="insp-conflict-alert">
                <AlertTriangle :size="14" />
                <span>{{ store.inspectorDevice.u_conflict_detail || '检测到机柜 U 位冲突' }}</span>
              </div>
            </div>

            <n-form :model="draft" label-placement="top" size="small" class="insp-form">
              <div class="insp-section-title">基础标识</div>
              <n-grid :cols="mode === 'overlay' ? 2 : 1" :x-gap="10">
                <n-form-item-gi label="设备名称" required>
                  <n-input v-model:value="draft.hostname" placeholder="唯一主机名" />
                </n-form-item-gi>
                <n-form-item-gi label="管理 IP">
                  <n-input v-model:value="draft.mgmt_ip" placeholder="选填，如 10.0.0.1" />
                </n-form-item-gi>
              </n-grid>
              <n-grid :cols="2" :x-gap="10">
                <n-form-item-gi label="设备角色">
                  <n-select
                    :value="draft.role || null"
                    :options="roleOptions"
                    filterable
                    tag
                    clearable
                    placeholder="角色"
                    @update:value="(v) => (draft.role = v || '')"
                  />
                </n-form-item-gi>
                <n-form-item-gi label="网络层级">
                  <n-select
                    :value="draft.tier || null"
                    :options="tierOptions"
                    filterable
                    tag
                    clearable
                    placeholder="层级"
                    @update:value="(v) => (draft.tier = v || '')"
                  />
                </n-form-item-gi>
                <n-form-item-gi label="设备状态">
                  <n-select v-model:value="draft.status" :options="statusOptions" />
                </n-form-item-gi>
                <n-form-item-gi label="序列号 (SN)">
                  <n-input v-model:value="draft.serial_no" placeholder="选填 SN" />
                </n-form-item-gi>
              </n-grid>
              <n-form-item label="设备标签">
                <device-tag-input v-model="draft.tags" :options="tagOptions" :disabled="saving" />
              </n-form-item>
              <n-form-item label="节点画布底色">
                <div class="insp-color-row">
                  <button
                    v-for="p in NODE_COLOR_PRESETS"
                    :key="p.label"
                    type="button"
                    class="insp-color-dot"
                    :class="{ active: (draft.canvas_color || '').toLowerCase() === p.value }"
                    :style="{ background: p.preview }"
                    :title="p.label"
                    @click="draft.canvas_color = p.value"
                  />
                </div>
              </n-form-item>

              <div class="insp-section-title">物理空间与 U 位</div>
              <n-grid :cols="mode === 'overlay' ? 2 : 1" :x-gap="10">
                <n-form-item-gi label="所属区域">
                  <n-select
                    :value="draft.region || null"
                    :options="regionOptions"
                    filterable
                    tag
                    clearable
                    placeholder="选择或输入区域"
                    @update:value="(v) => (draft.region = v || '')"
                  />
                </n-form-item-gi>
                <n-form-item-gi label="所属机房">
                  <n-select
                    :value="draft.room || null"
                    :options="roomOptions"
                    filterable
                    tag
                    clearable
                    placeholder="选择或输入机房"
                    @update:value="(v) => (draft.room = v || '')"
                  />
                </n-form-item-gi>
              </n-grid>
              <n-form-item label="机柜编号">
                <div style="width: 100%">
                  <n-select
                    :value="draft.cabinet || null"
                    :options="cabinetOptions"
                    filterable
                    tag
                    clearable
                    placeholder="选择或输入新机柜"
                    @update:value="(v) => (draft.cabinet = v || '')"
                  />
                  <div v-if="cabinetHintText" class="cabinet-hint" :class="{ isnew: isNewTypedCabinet }">
                    {{ cabinetHintText }}
                  </div>
                </div>
              </n-form-item>

              <n-grid :cols="2" :x-gap="10">
                <n-form-item-gi label="起始 U 位">
                  <n-input-number
                    v-model:value="draft.u_start"
                    :min="1"
                    :max="activeCabinetMaxU"
                    placeholder="未填"
                    clearable
                    style="width: 100%"
                  />
                </n-form-item-gi>
                <n-form-item-gi label="占用 U 高">
                  <n-input-number v-model:value="draft.u_height" :min="1" :max="48" style="width: 100%" />
                </n-form-item-gi>
                <n-form-item-gi label="安装槽位" :span="2">
                  <n-select v-model:value="draft.rack_slot" :options="rackSlotOptions" />
                </n-form-item-gi>
                <n-form-item-gi label="功耗 (W)">
                  <n-input-number v-model:value="draft.power_w" :min="0" :max="50000" style="width: 100%" />
                </n-form-item-gi>
                <n-form-item-gi label="重量 (kg)">
                  <n-input-number
                    v-model:value="draft.weight_kg"
                    :min="0"
                    :max="2000"
                    :step="0.5"
                    style="width: 100%"
                  />
                </n-form-item-gi>
              </n-grid>

              <n-form-item label="备注" :show-feedback="false">
                <n-input v-model:value="draft.remark" placeholder="选填设备说明" />
              </n-form-item>
            </n-form>
          </n-tab-pane>

          <n-tab-pane v-if="store.inspectorDevice.form_factor === 'chassis'" name="chassis" tab="槽位板卡">
            <div class="chassis-inline-box">
              <div class="batch-fill-mini">
                <n-select
                  v-model:value="batchCardId"
                  :options="linecardOptions"
                  placeholder="选择业务板卡型号"
                  size="small"
                  style="flex: 1; min-width: 140px"
                />
                <n-button size="small" type="primary" secondary :disabled="!batchCardId" @click="applyBatchToEmptySlots">
                  填满空槽
                </n-button>
                <n-button size="small" secondary :disabled="!batchCardId" @click="applyBatchToAllSlots">
                  覆盖全部
                </n-button>
              </div>
              <div class="slot-list-inline">
                <div v-for="sr in slotRows" :key="sr.slot_no" class="slot-item-row">
                  <div class="slot-item-head">
                    <strong class="mono">Slot {{ sr.slot_no }}</strong>
                    <span class="slot-item-ports">
                      {{ sr.card_template_id ? getSlotPortPreview(sr.slot_no, sr.card_template_id) : '空槽位' }}
                    </span>
                  </div>
                  <n-select
                    v-model:value="sr.card_template_id"
                    :options="linecardOptions"
                    clearable
                    size="small"
                    placeholder="-- 空槽位 --"
                  />
                </div>
              </div>
              <div class="summary-bar-inline tabular-nums">
                已配 <strong>{{ configuredSlotCount }}</strong> 槽位，共 <strong>{{ totalGeneratedPorts }}</strong> 个端口
              </div>
              <n-button type="primary" block size="small" :loading="savingChassis" @click="saveChassisConfig">
                保存板卡配置并展开端口
              </n-button>
            </div>
          </n-tab-pane>

          <n-tab-pane name="ports" tab="端口面板">
            <div class="ports-inline-box">
              <div class="ports-filter-row">
                <n-radio-group v-model:value="portStatusFilter" size="small">
                  <n-radio-button value="all">全部 ({{ ports.length }})</n-radio-button>
                  <n-radio-button value="free">空闲 ({{ freePortCount }})</n-radio-button>
                  <n-radio-button value="occupied">已占 ({{ occupiedPortCount }})</n-radio-button>
                </n-radio-group>
                <n-input v-model:value="portKeyword" size="small" clearable placeholder="搜索端口/对端..." style="width: 150px" />
              </div>

              <div v-if="loadingPorts" class="panel-loading">加载端口数据中...</div>
              <div v-else-if="portGroups.length === 0" class="panel-empty">暂无匹配端口</div>
              <div v-else class="chassis-faceplate">
                <div v-for="grp in portGroups" :key="grp.key" class="slot-module">
                  <div class="slot-hdr">
                    <span>{{ grp.title }}</span>
                    <span class="slot-sub">{{ grp.free }} 空闲 / {{ grp.items.length }} 口</span>
                  </div>
                  <div class="port-matrix">
                    <div v-for="rowIdx in [0, 1]" :key="rowIdx" class="port-matrix-row">
                      <div
                        v-for="p in grp.rows[rowIdx]"
                        :key="p.id"
                        class="port-cell"
                        :class="[portStatusClass(p), { active: activePort?.id === p.id }]"
                        :title="portTooltip(p)"
                        @click="activePort = p"
                      >
                        <div class="port-num">{{ shortPortIndex(p.port_name) }}</div>
                        <div class="port-socket" :class="p.connector === 'RJ45' ? 'rj45' : 'sfp'">
                          <span class="socket-notch"></span>
                        </div>
                        <div class="port-rate">{{ p.port_rate }}</div>
                      </div>
                    </div>
                  </div>
                </div>
              </div>

              <div v-if="activePort" class="port-detail-card">
                <div class="detail-line">
                  <strong class="mono">{{ activePort.port_name }}</strong>
                  <n-tag size="tiny" :bordered="false">{{ activePort.connector }}</n-tag>
                  <n-tag size="tiny" type="primary" :bordered="false">{{ activePort.port_rate }}</n-tag>
                </div>
                <div v-if="activePortLink" class="peer-desc">
                  对端：<strong>{{ activePortPeerName }}</strong>（{{ activePortLink.link_usage }} · {{ activePortLink.fiber_type || '未填线缆' }}）
                </div>
                <div v-else class="peer-free-desc">端口空闲，可直接发起物理连线</div>
                <div class="detail-btns">
                  <n-dropdown
                    v-if="(activePort.supported_rates?.length || 0) > 1"
                    trigger="click"
                    :options="activePort.supported_rates.map((r) => ({ label: `切换速率 ${r}`, key: r }))"
                    @select="(r: string) => switchPortRate(activePort!, r)"
                  >
                    <n-button size="tiny" secondary>切速率 ({{ activePort.port_rate }})</n-button>
                  </n-dropdown>
                  <n-button
                    v-if="!activePort.occupied_link_id"
                    size="tiny"
                    type="primary"
                    @click="$emit('connect-from-port', { deviceId: store.inspectorDevice!.id, interfaceId: activePort.id })"
                  >
                    发起连线
                  </n-button>
                  <template v-else-if="activePortLink">
                    <n-button size="tiny" secondary type="primary" @click="$emit('edit-link', activePortLink)">
                      编辑连线
                    </n-button>
                    <n-button size="tiny" secondary @click="jumpToPeerDevice">定位对端</n-button>
                  </template>
                </div>
              </div>
            </div>
          </n-tab-pane>
        </n-tabs>
      </div>

      <div v-if="store.inspectorTab === 'info'" class="insp-footer">
        <n-button type="primary" block size="small" :loading="saving" @click="saveDeviceInfo">
          <template #icon><Save :size="14" /></template>
          保存设备属性
        </n-button>
        <div class="insp-secondary-actions">
          <n-button size="tiny" secondary @click="$emit('change-template', store.inspectorDevice!)">
            更换机型
          </n-button>
          <n-button
            v-if="!store.inspectorDevice.on_canvas && store.inspectorDevice.chassis_ready"
            size="tiny"
            secondary
            type="success"
            @click="$emit('place-canvas', store.inspectorDevice!)"
          >
            放入画布
          </n-button>
          <n-button
            v-else-if="store.inspectorDevice.on_canvas"
            size="tiny"
            secondary
            @click="$emit('remove-from-canvas', store.inspectorDevice!)"
          >
            移出画布
          </n-button>
          <n-button size="tiny" quaternary type="error" :loading="deleting" @click="deleteDeviceDirect">
            删除设备
          </n-button>
        </div>
      </div>
    </div>
  </aside>

  <!-- Unsaved Changes 3-Choice Guard Modal -->
  <n-modal
    :show="unsavedModalVisible"
    preset="card"
    title="存在未保存的设备修改"
    style="width: min(440px, 92vw)"
    :mask-closable="false"
    @update:show="(v: boolean) => { if (!v) void resolveLeaveGuard('cancel') }"
  >
    <div style="font-size: 13px; color: #334155; line-height: 1.6">
      当前设备 <strong>{{ store.inspectorDevice?.hostname }}</strong> 有 <strong>{{ dirtyFields.length }}</strong> 项字段（{{ dirtyLabelsText }}）尚未保存，是否先保存？
    </div>
    <template #footer>
      <div style="display: flex; justify-content: flex-end; gap: 8px">
        <n-button size="small" @click="resolveLeaveGuard('cancel')">取消</n-button>
        <n-button size="small" type="error" secondary @click="resolveLeaveGuard('discard')">放弃修改</n-button>
        <n-button size="small" type="primary" :loading="saving" @click="resolveLeaveGuard('save')">保存并继续</n-button>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch, onMounted, onBeforeUnmount, h } from 'vue'
import {
  NModal,
  NTabs,
  NTabPane,
  NForm,
  NFormItem,
  NFormItemGi,
  NGrid,
  NInput,
  NInputNumber,
  NSelect,
  NProgress,
  NTag,
  NButton,
  NRadioGroup,
  NRadioButton,
  NDropdown,
  useMessage,
  useDialog,
  useNotification
} from 'naive-ui'
import { X, Save, AlertTriangle } from 'lucide-vue-next'
import { useWorkspaceStore, type InspectorTabKey } from '@/stores/workspace'
import { api } from '@/api/client'
import { NODE_COLOR_PRESETS } from '@/utils/canvas_theme'
import DeviceTagInput from './DeviceTagInput.vue'
import { normalizeDeviceTags, projectTagOptions } from '@/utils/device_tags'
import {
  INSPECTOR_FIELD_LABELS,
  cloneInspectorSnapshot,
  computeDirtyFields,
  extractInspectorSnapshot,
  reconcileRemoteDeviceUpdate,
  type DeviceInspectorFormModel,
  type InspectorTrackedField
} from '@/utils/device_inspector_diff'
import type { DeviceInterface, DeviceStatus, ProjectDevice, ProjectLink } from '@/types/models'

const props = withDefaults(
  defineProps<{
    mode: 'docked' | 'overlay'
    widthOverride?: number
  }>(),
  {
    mode: 'docked'
  }
)

const emit = defineEmits<{
  (e: 'change-template', dev: ProjectDevice): void
  (e: 'place-canvas', dev: ProjectDevice): void
  (e: 'remove-from-canvas', dev: ProjectDevice): void
  (e: 'connect-from-port', payload: { deviceId: string; interfaceId: string }): void
  (e: 'edit-link', link: ProjectLink): void
  (e: 'focus-device', deviceId: string): void
}>()

const store = useWorkspaceStore()
const message = useMessage()
const dialog = useDialog()
const notification = useNotification()

const saving = ref(false)
const deleting = ref(false)
const savingChassis = ref(false)

interface SlotRow {
  slot_no: string
  card_template_id: string | null
}
const slotRows = ref<SlotRow[]>([])
const batchCardId = ref<string | null>(null)
const loadingPorts = ref(false)
const ports = ref<DeviceInterface[]>([])
let portsRequestSequence = 0
const portStatusFilter = ref<'all' | 'free' | 'occupied'>('all')
const portKeyword = ref('')
const activePort = ref<DeviceInterface | null>(null)

const loadedDeviceId = ref<string>('')
const baseSnap = ref<DeviceInspectorFormModel>(
  extractInspectorSnapshot({
    id: '',
    hostname: '',
    template_id: '',
    vendor: '',
    category: 'Switch',
    form_factor: 'fixed',
    model: '',
    role: '',
    tier: '',
    status: 'new',
    serial_no: '',
    region: '',
    room: '',
    cabinet: '',
    u_start: null,
    u_height: 1,
    rack_slot: 'full',
    u_range_text: '',
    power_w: 0,
    weight_kg: 0,
    mgmt_ip: '',
    chassis_ready: true,
    on_canvas: false,
    canvas_x: 0,
    canvas_y: 0,
    canvas_color: '',
    remark: '',
    total_ports: 0,
    used_ports: 0,
    cards_summary: '',
    chassis_cards: [],
    lpu_slots: [],
    u_conflict: false,
    u_conflict_detail: '',
    created_at: '',
    updated_at: ''
  })
)
const draft = reactive<DeviceInspectorFormModel>(cloneInspectorSnapshot(baseSnap.value))
const rackSlotOptions = [
  { label: '整槽 (full)', value: 'full' },
  { label: '左半槽 (left)', value: 'left' },
  { label: '右半槽 (right)', value: 'right' }
]
const conflictFields = ref<InspectorTrackedField[]>([])
let inspectorSession = 0
let inspectorDisposed = false
type InspectorContext = {
  project: NonNullable<ReturnType<typeof store.captureProjectContext>>
  deviceId: string
  session: number
}
const unsavedModalVisible = ref(false)
let pendingLeavePromise: Promise<boolean> | null = null
let leavePromiseResolver: ((ok: boolean) => void) | null = null
let pendingLeaveContext: InspectorContext | null = null

function settlePendingLeave(ok: boolean) {
  const resolver = leavePromiseResolver
  unsavedModalVisible.value = false
  pendingLeavePromise = null
  leavePromiseResolver = null
  pendingLeaveContext = null
  resolver?.(ok)
}

function captureInspectorContext(): InspectorContext | null {
  const project = store.captureProjectContext()
  const deviceId = store.inspectorDevice?.id
  if (inspectorDisposed || !project || !deviceId || !store.inspectorVisible) return null
  return { project, deviceId, session: inspectorSession }
}

function isInspectorContextCurrent(owner: InspectorContext): boolean {
  return !inspectorDisposed && inspectorSession === owner.session && store.inspectorVisible &&
    store.inspectorDevice?.id === owner.deviceId && store.isProjectContextCurrent(owner.project)
}

function invalidateInspectorSession() {
  inspectorSession++
  portsRequestSequence++
  settlePendingLeave(false)
  saving.value = false
  deleting.value = false
  savingChassis.value = false
  loadingPorts.value = false
  loadedDeviceId.value = ''
  ports.value = []
  activePort.value = null
  slotRows.value = []
  batchCardId.value = null
}

watch(
  () => [store.currentProject?.id, store.loadingProject, store.inspectorVisible, store.inspectorDeviceId] as const,
  invalidateInspectorSession,
  { flush: 'sync' }
)

const panelWidth = computed(() => {
  if (props.widthOverride && props.widthOverride > 0) return props.widthOverride
  if (props.mode === 'docked') {
    return store.inspectorTab === 'ports' ? 520 : 360
  }
  return store.inspectorTab === 'ports' ? 620 : 460
})

const dirtyFields = computed(() => computeDirtyFields(baseSnap.value, draft))
const isDirty = computed(() => dirtyFields.value.length > 0)
const dirtyLabelsText = computed(() => dirtyFields.value.map((f) => INSPECTOR_FIELD_LABELS[f]).join('、'))
const conflictLabelsText = computed(() => conflictFields.value.map((f) => INSPECTOR_FIELD_LABELS[f]).join('、'))

const portUsagePercent = computed(() => {
  const dev = store.inspectorDevice
  if (!dev || !dev.total_ports) return 0
  return Math.min(100, Math.round((dev.used_ports / dev.total_ports) * 100))
})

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
const tagOptions = computed(() => projectTagOptions(store.devices))

const normalizedDraftRegion = computed(() => (draft.region || '').trim() || '默认区域')
const racksInCurrentRoom = computed(() => {
  const rm = (draft.room || '').trim()
  return store.racks.filter((rk) => (!rm || rk.room.trim() === rm) && rk.region.trim() === normalizedDraftRegion.value)
})

const cabinetOptions = computed(() => {
  const seen = new Set<string>()
  const opts: { label: string; value: string }[] = []
  for (const rk of racksInCurrentRoom.value) {
    const c = rk.cabinet.trim()
    if (!c || seen.has(c)) continue
    seen.add(c)
    opts.push({ label: `${c} (${rk.total_u}U)`, value: c })
  }
  for (const c of store.uniqueCabinets) {
    if (!seen.has(c)) {
      seen.add(c)
      opts.push({ label: c, value: c })
    }
  }
  return opts
})

const matchedCabinetRack = computed(() => {
  const cab = (draft.cabinet || '').trim()
  const rm = (draft.room || '').trim()
  if (!cab || !rm) return null
  return (
    store.racks.find(
      (rk) =>
        rk.cabinet.trim() === cab &&
        rk.room.trim() === rm &&
        (rk.region.trim() || '默认区域') === normalizedDraftRegion.value
    ) || null
  )
})

const activeCabinetMaxU = computed(() => matchedCabinetRack.value?.total_u || store.projectSettings.default_rack_u || 42)
const isNewTypedCabinet = computed(() => Boolean((draft.cabinet || '').trim() && (draft.room || '').trim() && !matchedCabinetRack.value))
const cabinetHintText = computed(() => {
  const cab = (draft.cabinet || '').trim()
  const rm = (draft.room || '').trim()
  if (!cab) return ''
  if (!rm) return '请先选择所属机房后再放置到机柜'
  if (matchedCabinetRack.value) {
    return `已匹配机柜 ${cab}（总高 ${matchedCabinetRack.value.total_u}U，已用 ${matchedCabinetRack.value.used_u}U）`
  }
  return `+ 保存时将自动新建机柜 "${cab}"（默认 ${store.projectSettings.default_rack_u || 42}U）`
})

watch(
  () => draft.room,
  (rm) => {
    const mapped = rm ? store.roomRegionMap[rm.trim()] : ''
    if (mapped && !draft.region.trim()) {
      draft.region = mapped
    }
  }
)

function applySnapshotToDraftAndBase(snap: DeviceInspectorFormModel) {
  baseSnap.value = cloneInspectorSnapshot(snap)
  Object.assign(draft, cloneInspectorSnapshot(snap))
}

watch(
  () => [store.inspectorVisible, store.inspectorDevice, store.currentProject?.id, store.loadingProject] as const,
  ([visible, dev, , loading]) => {
    if (!visible || !dev || loading) {
      loadedDeviceId.value = ''
      conflictFields.value = []
      return
    }
    if (dev.id !== loadedDeviceId.value) {
      loadedDeviceId.value = dev.id
      conflictFields.value = []
      applySnapshotToDraftAndBase(extractInspectorSnapshot(dev))
      initChassisSlots(dev)
      if (store.inspectorTab === 'ports') void loadPorts()
      return
    }
    const reconciled = reconcileRemoteDeviceUpdate(baseSnap.value, draft, dev)
    baseSnap.value = reconciled.nextBase
    Object.assign(draft, reconciled.nextDraft)
    if (reconciled.conflictFields.length > 0) {
      const merged = new Set([...conflictFields.value, ...reconciled.conflictFields])
      conflictFields.value = Array.from(merged)
    }
  },
  { immediate: true }
)

function adoptRemoteConflicts() {
  for (const field of conflictFields.value) {
    if (field === 'tags') draft.tags = [...baseSnap.value.tags]
    else (draft as any)[field] = (baseSnap.value as any)[field]
  }
  conflictFields.value = []
}

function keepLocalConflicts() {
  conflictFields.value = []
}

function onTabChange(val: InspectorTabKey) {
  store.inspectorTab = val
  if (val === 'ports' && store.inspectorDevice) {
    void loadPorts()
  }
}

async function saveDeviceInfo(): Promise<boolean> {
  const owner = captureInspectorContext()
  if (!owner || saving.value) return false
  const isCurrent = () => isInspectorContextCurrent(owner)
  if (!draft.hostname.trim()) {
    message.warning('设备名称不能为空')
    return false
  }
  let tags: string[]
  try { tags = normalizeDeviceTags(draft.tags) } catch (cause) {
    message.warning(cause instanceof Error ? cause.message : '标签格式不正确')
    return false
  }
  saving.value = true
  try {
    const res = await api.updateDevice(owner.project.projectId, owner.deviceId, {
      tags,
      hostname: draft.hostname.trim(),
      role: draft.role.trim(),
      tier: draft.tier.trim(),
      status: draft.status,
      serial_no: draft.serial_no.trim(),
      canvas_color: draft.canvas_color.trim(),
      region: draft.region.trim(),
      room: draft.room.trim(),
      cabinet: draft.cabinet.trim(),
      u_start: draft.u_start ?? null,
      u_height: Number(draft.u_height) || 1,
      rack_slot: draft.rack_slot,
      power_w: Number(draft.power_w) || 0,
      weight_kg: Number(draft.weight_kg) || 0,
      mgmt_ip: draft.mgmt_ip.trim(),
      remark: draft.remark.trim()
    })
    if (!isCurrent()) return false
    if (res.device) {
      applySnapshotToDraftAndBase(extractInspectorSnapshot(res.device))
      conflictFields.value = []
    }
    await store.reloadProjectAll(owner.project.projectId)
    if (!isCurrent()) return false
    message.success('设备信息已保存，关联连线空间与 BOM 已重算')
    if (res.media_warnings?.length) {
      notification.warning({
        title: '跨机房介质核查提醒',
        content: res.media_warnings.join('；'),
        duration: 8000
      })
    }
    return true
  } catch (e: any) {
    if (isCurrent()) message.error(e.message)
    return false
  } finally {
    if (isCurrent()) saving.value = false
  }
}

async function deleteDeviceDirect() {
  const owner = captureInspectorContext()
  const hostname = store.inspectorDevice?.hostname
  if (!owner || deleting.value) return
  let closedSession: number | null = null
  const isCurrent = () => closedSession === null
    ? isInspectorContextCurrent(owner)
    : !inspectorDisposed && inspectorSession === closedSession && !store.inspectorVisible &&
      store.inspectorDeviceId === null && store.isProjectContextCurrent(owner.project)
  deleting.value = true
  try {
    const res = await api.deleteDevice(owner.project.projectId, owner.deviceId)
    if (!isCurrent()) return
    // Forced close is synchronous; retain only the session it closes itself.
    const closing = store.closeInspector(true)
    closedSession = inspectorSession
    if (!await closing || !isCurrent()) return
    await store.reloadProjectAll(owner.project.projectId)
    if (!isCurrent()) return
    let undoStarted = false
    const notif = notification.success({
      title: `已删除 ${res.hostname || hostname}`,
      content: res.deleted_link_count > 0 ? `已清理 ${res.deleted_link_count} 条关联连线，移入回收站。` : '设备已移入回收站。',
      duration: 6000,
      keepAliveOnHover: true,
      action: res.recycle_id
        ? () =>
            h(
              NButton,
              {
                text: true,
                type: 'primary',
                onClick: async () => {
                  if (undoStarted || !isCurrent()) return
                  undoStarted = true
                  notif.destroy()
                  try {
                    await api.restoreRecycleBinItem(owner.project.projectId, res.recycle_id)
                    if (!isCurrent()) return
                    await store.reloadProjectAll(owner.project.projectId)
                    if (isCurrent()) message.success(`已撤销删除并恢复 [${hostname}]`)
                  } catch (e: any) {
                    if (isCurrent()) message.error(e.message)
                  }
                }
              },
              { default: () => '立即撤销' }
            )
        : undefined
    })
  } catch (e: any) {
    if (isCurrent()) message.error(e.message)
  } finally {
    if (isCurrent()) deleting.value = false
  }
}

// --- Unsaved Changes Leave Guard (concurrent-safe) ---
function leaveGuardFn(): Promise<boolean> {
  const owner = captureInspectorContext()
  if (!owner) return Promise.resolve(false)
  if (!isDirty.value) return Promise.resolve(true)
  if (pendingLeavePromise) return pendingLeavePromise
  pendingLeaveContext = owner
  unsavedModalVisible.value = true
  pendingLeavePromise = new Promise<boolean>((resolve) => {
    leavePromiseResolver = resolve
  })
  return pendingLeavePromise
}

async function resolveLeaveGuard(choice: 'save' | 'discard' | 'cancel') {
  const owner = pendingLeaveContext
  const resolver = leavePromiseResolver
  if (!owner || !resolver) return
  const finish = (ok: boolean) => {
    if (leavePromiseResolver === resolver && pendingLeaveContext === owner) settlePendingLeave(ok)
  }
  if (!isInspectorContextCurrent(owner) || choice === 'cancel') {
    finish(false)
    return
  }
  if (choice === 'discard') {
    applySnapshotToDraftAndBase(baseSnap.value)
    conflictFields.value = []
    finish(true)
    return
  }
  const ok = await saveDeviceInfo()
  if (!isInspectorContextCurrent(owner)) finish(false)
  else if (ok) finish(true)
}

async function requestClose() {
  await store.closeInspector()
}

function onEscKey(ev: KeyboardEvent) {
  if (ev.key === 'Escape' && props.mode === 'overlay' && store.inspectorVisible && !unsavedModalVisible.value) {
    ev.preventDefault()
    void store.closeInspector()
  }
}

onMounted(() => {
  store.registerInspectorLeaveGuard(leaveGuardFn)
  window.addEventListener('keydown', onEscKey)
})

onBeforeUnmount(() => {
  inspectorDisposed = true
  invalidateInspectorSession()
  store.registerInspectorLeaveGuard(null)
  window.removeEventListener('keydown', onEscKey)
})

// --- Inline Chassis Slots ---
const linecardOptions = computed(() =>
  store.linecards.map((c) => ({ label: `${c.card_model} (${c.total_ports}口)`, value: c.id }))
)
const cardMap = computed(() => {
  const m: Record<string, (typeof store.linecards)[number]> = {}
  for (const c of store.linecards) m[c.id] = c
  return m
})
const configuredSlotCount = computed(() => slotRows.value.filter((r) => Boolean(r.card_template_id)).length)
const totalGeneratedPorts = computed(() => {
  let sum = 0
  for (const r of slotRows.value) {
    if (r.card_template_id && cardMap.value[r.card_template_id]) {
      sum += cardMap.value[r.card_template_id].total_ports
    }
  }
  return sum
})

function initChassisSlots(dev: ProjectDevice) {
  const slots = dev.lpu_slots && dev.lpu_slots.length > 0 ? dev.lpu_slots : ['1', '2', '3', '4']
  const existingMap: Record<string, string> = {}
  for (const cc of dev.chassis_cards || []) {
    existingMap[cc.slot_no] = cc.card_template_id
  }
  slotRows.value = slots.map((s) => ({
    slot_no: s,
    card_template_id: existingMap[s] || null
  }))
  batchCardId.value = store.linecards[0]?.id || null
}

function getSlotPortPreview(slotNo: string, cardId: string): string {
  const card = cardMap.value[cardId]
  if (!card || !card.port_groups?.length) return '-'
  return card.port_groups
    .map((g) => {
      const pfx = g.prefix.includes('{slot}') ? g.prefix.replace('{slot}', slotNo) : `Slot${slotNo}-${g.prefix}`
      return `${pfx}${g.start_index}~${g.start_index + g.count - 1}`
    })
    .join(', ')
}

function applyBatchToEmptySlots() {
  if (!batchCardId.value) return
  for (const r of slotRows.value) {
    if (!r.card_template_id) r.card_template_id = batchCardId.value
  }
}

function applyBatchToAllSlots() {
  if (!batchCardId.value) return
  for (const r of slotRows.value) {
    r.card_template_id = batchCardId.value
  }
}

async function saveChassisConfig() {
  const owner = captureInspectorContext()
  if (!owner || savingChassis.value) return
  savingChassis.value = true
  try {
    const slots = slotRows.value
      .filter((r) => Boolean(r.card_template_id))
      .map((r) => ({ slot_no: r.slot_no, card_template_id: r.card_template_id! }))
    const updated = await api.configureChassisCards(owner.project.projectId, owner.deviceId, slots)
    if (!isInspectorContextCurrent(owner)) return
    await store.reloadProjectAll(owner.project.projectId)
    if (!isInspectorContextCurrent(owner)) return
    initChassisSlots(updated)
    message.success(`框式设备 [${updated.hostname}] 板卡配置完成，共 ${updated.total_ports} 个物理端口可用`)
  } catch (e: any) {
    if (isInspectorContextCurrent(owner)) message.error(e.message)
  } finally {
    if (isInspectorContextCurrent(owner)) savingChassis.value = false
  }
}

// --- Inline Port Faceplate Matrix ---
const freePortCount = computed(() => ports.value.filter((p) => !p.occupied_link_id).length)
const occupiedPortCount = computed(() => ports.value.filter((p) => Boolean(p.occupied_link_id)).length)
const linkById = computed(() => {
  const m: Record<string, ProjectLink> = {}
  for (const l of store.links) m[l.id] = l
  return m
})
const activePortLink = computed(() => {
  if (!activePort.value?.occupied_link_id) return null
  return linkById.value[activePort.value.occupied_link_id] || null
})
const activePortPeerName = computed(() => {
  const lnk = activePortLink.value
  const dev = store.inspectorDevice
  if (!lnk || !dev) return ''
  return lnk.src_device_id === dev.id
    ? `${lnk.dst_hostname}:${lnk.dst_port_name}`
    : `${lnk.src_hostname}:${lnk.src_port_name}`
})

async function loadPorts() {
  const owner = captureInspectorContext()
  if (!owner) return
  const request = ++portsRequestSequence
  const isCurrent = () => isInspectorContextCurrent(owner) && request === portsRequestSequence
  loadingPorts.value = true
  activePort.value = null
  try {
    const result = await api.listDeviceInterfaces(owner.project.projectId, owner.deviceId)
    if (!isCurrent()) return
    ports.value = result || []
    if (ports.value.length > 0) activePort.value = ports.value[0]
  } catch (e: any) {
    if (isCurrent()) message.error(`加载端口列表失败: ${e.message}`)
  } finally {
    if (isCurrent()) loadingPorts.value = false
  }
}

watch(
  () => [store.inspectorTab, store.links.length] as const,
  ([tab]) => {
    if (tab === 'ports' && store.inspectorVisible && store.inspectorDevice) {
      void loadPorts()
    }
  }
)

const filteredPorts = computed(() => {
  const kw = portKeyword.value.trim().toLowerCase()
  return ports.value.filter((p) => {
    if (portStatusFilter.value === 'free' && p.occupied_link_id) return false
    if (portStatusFilter.value === 'occupied' && !p.occupied_link_id) return false
    if (!kw) return true
    return (
      p.port_name.toLowerCase().includes(kw) ||
      p.port_rate.toLowerCase().includes(kw) ||
      (p.peer_summary || '').toLowerCase().includes(kw)
    )
  })
})

const portGroups = computed(() => {
  const map = new Map<string, DeviceInterface[]>()
  for (const p of filteredPorts.value) {
    const key = p.slot_no ? `Slot ${p.slot_no}` : p.interface_spec_code || '默认面板'
    const arr = map.get(key) || []
    arr.push(p)
    map.set(key, arr)
  }
  const out: { key: string; title: string; free: number; items: DeviceInterface[]; rows: [DeviceInterface[], DeviceInterface[]] }[] = []
  for (const [key, items] of map.entries()) {
    const top: DeviceInterface[] = []
    const bottom: DeviceInterface[] = []
    items.forEach((p, idx) => {
      if (idx % 2 === 0) top.push(p)
      else bottom.push(p)
    })
    out.push({
      key,
      title: key,
      free: items.filter((x) => !x.occupied_link_id).length,
      items,
      rows: [top, bottom]
    })
  }
  return out
})

function portStatusClass(p: DeviceInterface): string {
  if (!p.occupied_link_id) return 'st-free'
  const lnk = linkById.value[p.occupied_link_id]
  if (!lnk) return 'st-normal'
  if (lnk.link_usage === 'peer-link') return 'st-peer'
  if (lnk.link_usage === 'dad') return 'st-dad'
  if (lnk.link_usage === 'stack-link') return 'st-stack'
  if (lnk.link_usage === 'mgmt' || lnk.link_usage === 'console') return 'st-mgmt'
  return 'st-normal'
}

function shortPortIndex(portName: string): string {
  const m = portName.match(/(\d+)$/)
  return m ? m[1] : portName.slice(0, 6)
}

function portTooltip(p: DeviceInterface): string {
  if (!p.occupied_link_id) return `${p.port_name} (${p.connector} · ${p.port_rate}) - 空闲`
  return `${p.port_name} (${p.port_rate}) → ${p.peer_summary || '已连线'}`
}

async function switchPortRate(p: DeviceInterface, rate: string) {
  const owner = captureInspectorContext()
  if (!owner || p.device_id !== owner.deviceId || !ports.value.some((port) => port.id === p.id && port.device_id === owner.deviceId)) return
  const interfaceId = p.id
  const portName = p.port_name
  const runSwitch = async (confirmLinked: boolean) => {
    if (!isInspectorContextCurrent(owner)) return
    const res = await api.switchInterfaceRate(owner.project.projectId, interfaceId, rate, confirmLinked)
    if (!isInspectorContextCurrent(owner)) return
    await Promise.all([loadPorts(), store.reloadProjectAll(owner.project.projectId)])
    if (!isInspectorContextCurrent(owner)) return
    message.success(`${portName} 已切换为 ${rate}`)
    if (res?.warnings?.length) {
      message.warning(`速率变更提示：${res.warnings[0]}`)
    }
  }
  try {
    await runSwitch(false)
  } catch (e: any) {
    if (!isInspectorContextCurrent(owner)) return
    if (e?.status === 409 && e?.data?.requires_confirm) {
      dialog.warning({
        title: '已连线端口速率切换保护',
        content: e.message,
        positiveText: '确认切换并复核链路',
        negativeText: '取消',
        onPositiveClick: async () => {
          if (!isInspectorContextCurrent(owner)) return
          try {
            await runSwitch(true)
          } catch (err2: any) {
            if (isInspectorContextCurrent(owner)) message.error(err2.message)
          }
        }
      })
      return
    }
    message.error(e.message)
  }
}

function jumpToPeerDevice() {
  const lnk = activePortLink.value
  const dev = store.inspectorDevice
  if (!lnk || !dev) return
  const peerId = lnk.src_device_id === dev.id ? lnk.dst_device_id : lnk.src_device_id
  emit('focus-device', peerId)
  void store.openInspector(peerId, 'info')
}

defineExpose({
  saveDeviceInfo,
  isDirty
})
</script>

<style scoped>
.inspector-panel {
  background: #ffffff;
  border-left: 1px solid #cbd5e1;
  display: flex;
  flex-direction: column;
  height: 100%;
  overflow: hidden;
  transition: width 0.16s ease;
}
.inspector-panel.is-overlay {
  position: absolute;
  top: 0;
  right: 0;
  bottom: 0;
  z-index: 45;
  box-shadow: -10px 0 28px rgba(15, 23, 42, 0.14);
}
.insp-inner-shell {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
  background: #ffffff;
}
.insp-header {
  height: 44px;
  min-height: 44px;
  padding: 0 12px;
  border-bottom: 1px solid #e2e8f0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.insp-title-group {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}
.insp-badge {
  background: #dbeafe;
  color: #1d4ed8;
  font-size: 11px;
  font-weight: 700;
  padding: 1px 6px;
  border-radius: 4px;
  flex-shrink: 0;
}
.insp-title-host {
  font-size: 13px;
  color: #0f172a;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.insp-body-scroll {
  flex: 1;
  overflow-y: auto;
  padding: 10px 12px;
}
.conflict-banner {
  background: #fffbeb;
  border: 1px solid #fcd34d;
  border-radius: 6px;
  padding: 8px 10px;
  margin-bottom: 10px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.conflict-title {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  font-size: 12px;
  color: #92400e;
}
.conflict-actions {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
}
.insp-tabs :deep(.n-tabs-nav) {
  margin-bottom: 8px;
}
.insp-summary-card {
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  padding: 10px;
  margin-bottom: 12px;
}
.insp-model {
  font-size: 12px;
  font-weight: 600;
  color: #334155;
  margin-bottom: 6px;
}
.insp-stat-row {
  display: flex;
  justify-content: space-between;
  font-size: 12px;
  margin-bottom: 4px;
}
.insp-stat-lbl {
  color: #64748b;
}
.insp-stat-val {
  font-weight: 700;
  color: #0f172a;
}
.insp-conflict-alert {
  margin-top: 8px;
  background: #fef2f2;
  color: #dc2626;
  border: 1px solid #fecaca;
  border-radius: 6px;
  padding: 5px 8px;
  font-size: 11.5px;
  display: flex;
  align-items: center;
  gap: 6px;
}
.insp-section-title {
  font-size: 11.5px;
  font-weight: 700;
  color: #475569;
  margin: 10px 0 6px;
  padding-bottom: 3px;
  border-bottom: 1px dashed #e2e8f0;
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
.cabinet-hint {
  margin-top: 4px;
  font-size: 11px;
  color: #64748b;
}
.cabinet-hint.isnew {
  color: #0284c7;
  font-weight: 600;
}
.insp-footer {
  border-top: 1px solid #e2e8f0;
  padding: 10px 12px;
  background: #f8fafc;
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.insp-secondary-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  justify-content: space-between;
}
.chassis-inline-box,
.ports-inline-box {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.batch-fill-mini {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 6px;
  padding: 8px;
}
.slot-list-inline {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.slot-item-row {
  background: #ffffff;
  border: 1px solid #e2e8f0;
  border-radius: 6px;
  padding: 8px;
}
.slot-item-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 4px;
  font-size: 12px;
}
.slot-item-ports {
  font-size: 11px;
  color: #64748b;
}
.summary-bar-inline {
  font-size: 12px;
  color: #334155;
  text-align: right;
}
.ports-filter-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.chassis-faceplate {
  background: #1e293b;
  border-radius: 8px;
  padding: 10px;
  max-height: 400px;
  overflow: auto;
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.slot-module {
  background: #0f172a;
  border: 1px solid #334155;
  border-radius: 6px;
  padding: 8px 10px;
}
.slot-hdr {
  display: flex;
  justify-content: space-between;
  color: #e2e8f0;
  font-size: 11.5px;
  font-weight: 700;
  margin-bottom: 6px;
}
.slot-sub {
  font-weight: 400;
  color: #94a3b8;
}
.port-matrix {
  display: flex;
  flex-direction: column;
  gap: 5px;
  overflow-x: auto;
  padding: 3px;
}
.port-matrix-row {
  display: flex;
  gap: 4px;
}
.port-cell {
  width: 32px;
  min-width: 32px;
  padding: 3px 2px;
  border-radius: 4px;
  border: 1.5px solid #334155;
  background: #1e293b;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 2px;
  cursor: pointer;
}
.port-cell:hover {
  border-color: #93c5fd;
}
.port-cell.active {
  border-color: #f59e0b !important;
  box-shadow: 0 0 0 2px rgba(245, 158, 11, 0.35);
}
.port-num {
  font-size: 9px;
  color: #cbd5e1;
  font-family: var(--lt-font);
}
.port-socket {
  width: 20px;
  height: 12px;
  border-radius: 2px;
  background: #334155;
  position: relative;
}
.port-cell.st-normal .port-socket {
  background: #2563eb;
}
.port-cell.st-peer .port-socket {
  background: #7e22ce;
}
.port-cell.st-dad .port-socket {
  background: #d97706;
}
.port-cell.st-stack .port-socket {
  background: #059669;
}
.port-cell.st-mgmt .port-socket {
  background: #64748b;
}
.socket-notch {
  position: absolute;
  top: 2px;
  left: 5px;
  right: 5px;
  height: 2px;
  background: rgba(15, 23, 42, 0.55);
}
.port-rate {
  font-size: 8px;
  color: #94a3b8;
  font-family: var(--lt-font);
}
.port-detail-card {
  background: #f8fafc;
  border: 1px solid #cbd5e1;
  border-radius: 6px;
  padding: 8px 10px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 12px;
}
.detail-line {
  display: flex;
  align-items: center;
  gap: 6px;
}
.peer-desc {
  color: #1e293b;
}
.peer-free-desc {
  color: #64748b;
}
.detail-btns {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.panel-loading,
.panel-empty {
  padding: 24px;
  text-align: center;
  color: #64748b;
  font-size: 12px;
}
</style>
