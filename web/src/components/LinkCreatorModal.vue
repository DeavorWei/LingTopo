<template>
  <el-dialog
    :model-value="modelValue"
    @update:model-value="$emit('update:modelValue', $event)"
    :title="editLink ? '编辑物理端口连线' : (showPortSelectors ? '创建物理端口连线 (支持多口成对批量连线)' : '填写物理连线信息')"
    :width="showPortSelectors ? '940px' : '680px'"
    top="4vh"
    destroy-on-close
  >
    <div class="link-modal-body">
      <!-- Compact Pre-Selected Endpoint Summary (when ports already picked on topology canvas) -->
      <div v-if="!showPortSelectors && srcDevice && dstDevice" class="preselected-endpoints">
        <div class="pre-ep">
          <span class="ep-badge src">源端</span>
          <div class="ep-info">
            <div class="ep-host">{{ srcDevice.hostname }}</div>
            <div class="ep-sub">{{ srcDevice.region || '-' }} / {{ srcDevice.room || '未设机房' }} / {{ srcDevice.cabinet || '未设机柜' }}</div>
          </div>
          <el-tag type="primary" effect="dark" size="small" class="ep-port-tag">
            {{ primarySrcPort?.port_name || '-' }} ({{ primarySrcPort?.port_rate || '-' }})
          </el-tag>
          <el-dropdown
            v-if="primarySrcPort && primarySrcPort.supported_rates && primarySrcPort.supported_rates.length > 1"
            trigger="click"
            @command="(r: string) => handleSwitchPortRate(primarySrcPort!, r)"
          >
            <span class="rate-switch-btn">切速率▾</span>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item v-for="r in primarySrcPort.supported_rates" :key="r" :command="r">
                  切换为 {{ r }}
                </el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </div>

        <div class="pre-arrow">⟷</div>

        <div class="pre-ep">
          <span class="ep-badge dst">对端</span>
          <div class="ep-info">
            <div class="ep-host">{{ dstDevice.hostname }}</div>
            <div class="ep-sub">{{ dstDevice.region || '-' }} / {{ dstDevice.room || '未设机房' }} / {{ dstDevice.cabinet || '未设机柜' }}</div>
          </div>
          <el-tag type="success" effect="dark" size="small" class="ep-port-tag">
            {{ primaryDstPort?.port_name || '-' }} ({{ primaryDstPort?.port_rate || '-' }})
          </el-tag>
          <el-dropdown
            v-if="primaryDstPort && primaryDstPort.supported_rates && primaryDstPort.supported_rates.length > 1"
            trigger="click"
            @command="(r: string) => handleSwitchPortRate(primaryDstPort!, r)"
          >
            <span class="rate-switch-btn">切速率▾</span>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item v-for="r in primaryDstPort.supported_rates" :key="r" :command="r">
                  切换为 {{ r }}
                </el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </div>

        <el-button link type="primary" size="small" @click="showPortSelectors = true">
          重选 / 批量多选端口 ▾
        </el-button>
      </div>

      <!-- Top Endpoint Device Selectors -->
      <el-row v-if="showPortSelectors" :gutter="16">
        <el-col :span="12">
          <div class="endpoint-box">
            <div class="ep-header">
              <strong>源端设备 (Source)</strong>
              <el-select v-model="srcDeviceId" filterable size="small" style="width: 250px" @change="onSrcDeviceSelectChange">
                <el-option
                  v-for="d in store.devices"
                  :key="d.id"
                  :label="`${d.hostname} (${d.model})`"
                  :value="d.id"
                />
              </el-select>
            </div>
            <div v-if="srcDevice" class="ep-loc">
              位置：{{ srcDevice.region || '-' }} / {{ srcDevice.room || '未设机房' }} / {{ srcDevice.cabinet || '未设机柜' }} {{ srcDevice.u_range_text }}
            </div>
            <el-input v-model="srcPortKeyword" size="small" placeholder="筛选源端口 (如 10GE / 100GE / port)..." clearable style="margin: 6px 0" />
            <div class="port-list">
              <div
                v-for="p in filteredSrcPorts"
                :key="p.id"
                class="port-item"
                :class="{
                  selected: selectedSrcPortIds.includes(p.id),
                  disabled: isPortDisabled(p, editLink?.id)
                }"
                @click="toggleSrcPort(p)"
              >
                <div class="port-main">
                  <el-checkbox
                    :model-value="selectedSrcPortIds.includes(p.id)"
                    :disabled="isPortDisabled(p, editLink?.id)"
                    @click.stop
                    @change="toggleSrcPort(p)"
                  />
                  <span class="port-name">{{ p.port_name }}</span>
                  <el-tag size="small" effect="plain">{{ p.connector }} · {{ p.port_rate }}</el-tag>
                  <el-dropdown
                    v-if="p.supported_rates && p.supported_rates.length > 1"
                    trigger="click"
                    @command="(r: string) => handleSwitchPortRate(p, r)"
                  >
                    <span class="rate-switch-btn" @click.stop>切速率▾</span>
                    <template #dropdown>
                      <el-dropdown-menu>
                        <el-dropdown-item v-for="r in p.supported_rates" :key="r" :command="r">
                          切换为 {{ r }}
                        </el-dropdown-item>
                      </el-dropdown-menu>
                    </template>
                  </el-dropdown>
                </div>
                <span v-if="p.occupied_link_id && p.occupied_link_id !== editLink?.id" class="occ-badge">
                  已占: {{ p.peer_summary }}
                </span>
              </div>
            </div>
          </div>
        </el-col>

        <el-col :span="12">
          <div class="endpoint-box">
            <div class="ep-header">
              <strong>目的端设备 (Destination)</strong>
              <el-select v-model="dstDeviceId" filterable size="small" style="width: 250px" @change="onDstDeviceSelectChange">
                <el-option
                  v-for="d in store.devices"
                  :key="d.id"
                  :label="`${d.hostname} (${d.model})`"
                  :value="d.id"
                />
              </el-select>
            </div>
            <div v-if="dstDevice" class="ep-loc">
              位置：{{ dstDevice.region || '-' }} / {{ dstDevice.room || '未设机房' }} / {{ dstDevice.cabinet || '未设机柜' }} {{ dstDevice.u_range_text }}
            </div>
            <el-input v-model="dstPortKeyword" size="small" placeholder="筛选目的端口..." clearable style="margin: 6px 0" />
            <div class="port-list">
              <div
                v-for="p in filteredDstPorts"
                :key="p.id"
                class="port-item"
                :class="{
                  selected: selectedDstPortIds.includes(p.id),
                  disabled: isPortDisabled(p, editLink?.id)
                }"
                @click="toggleDstPort(p)"
              >
                <div class="port-main">
                  <el-checkbox
                    :model-value="selectedDstPortIds.includes(p.id)"
                    :disabled="isPortDisabled(p, editLink?.id)"
                    @click.stop
                    @change="toggleDstPort(p)"
                  />
                  <span class="port-name">{{ p.port_name }}</span>
                  <el-tag size="small" effect="plain">{{ p.connector }} · {{ p.port_rate }}</el-tag>
                  <el-dropdown
                    v-if="p.supported_rates && p.supported_rates.length > 1"
                    trigger="click"
                    @command="(r: string) => handleSwitchPortRate(p, r)"
                  >
                    <span class="rate-switch-btn" @click.stop>切速率▾</span>
                    <template #dropdown>
                      <el-dropdown-menu>
                        <el-dropdown-item v-for="r in p.supported_rates" :key="r" :command="r">
                          切换为 {{ r }}
                        </el-dropdown-item>
                      </el-dropdown-menu>
                    </template>
                  </el-dropdown>
                </div>
                <span v-if="p.occupied_link_id && p.occupied_link_id !== editLink?.id" class="occ-badge">
                  已占: {{ p.peer_summary }}
                </span>
              </div>
            </div>
          </div>
        </el-col>
      </el-row>

      <!-- Real-time Space Derivation & Rate Warning Strip -->
      <div class="space-preview-strip">
        <div>
          <span>实时空间推导（互斥口径）：</span>
          <el-tag :type="spacePreview.tagType" size="small">{{ spacePreview.label }}</el-tag>
          <span style="margin-left: 12px; font-size: 12px; color: #475569">
            跨机房=<strong>{{ spacePreview.isCrossRoom }}</strong> ｜ 跨机柜=<strong>{{ spacePreview.isCrossCab }}</strong>
          </span>
        </div>
        <div v-if="rateWarning" class="rate-warn">{{ rateWarning }}</div>
        <div v-else class="pair-count">
          已选源端口 <strong>{{ selectedSrcPortIds.length }}</strong> 个 <-> 目的端口 <strong>{{ selectedDstPortIds.length }}</strong> 个
        </div>
      </div>

      <!-- Link Usage, Group, Transceivers & Custom Length -->
      <el-form :model="form" label-width="110px" size="default" style="margin-top: 12px" @submit.prevent>
        <el-row :gutter="16">
          <el-col :span="8">
            <el-form-item label="链路用途" required>
              <el-select v-model="form.link_usage" style="width: 100%" @change="onUsageChanged">
                <el-option label="常规业务互联 (normal)" value="normal" />
                <el-option label="★ peer-link (M-LAG核心链路)" value="peer-link" />
                <el-option label="★ dad (双主检测心跳线)" value="dad" />
                <el-option label="★ stack-link (交换机堆叠线)" value="stack-link" />
                <el-option label="带外管理网连线 (mgmt)" value="mgmt" />
                <el-option label="Console 串口线 (console)" value="console" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="逻辑组/聚合号">
              <el-select
                v-model="form.link_group"
                filterable
                allow-create
                clearable
                default-first-option
                placeholder="如 Eth-Trunk1 / Bond0 (可手输)"
                style="width: 100%"
              >
                <el-option label="Eth-Trunk1" value="Eth-Trunk1" />
                <el-option label="Eth-Trunk2" value="Eth-Trunk2" />
                <el-option label="Eth-Trunk10" value="Eth-Trunk10" />
                <el-option label="M-LAG-PeerLink" value="M-LAG-PeerLink" />
                <el-option label="Bond0" value="Bond0" />
                <el-option label="Stack-1" value="Stack-1" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="可用部件方案" required>
              <el-select v-model="selectedPartIdx" style="width: 100%" @change="applyPartOption">
                <el-option
                  v-for="(opt, idx) in availablePartOptions"
                  :key="idx"
                  :label="opt.label"
                  :value="idx"
                />
              </el-select>
            </el-form-item>
          </el-col>
        </el-row>

        <el-row v-if="needsStandaloneOptic" :gutter="16">
          <el-col :span="12">
            <el-form-item label="源端模块型号">
              <el-select v-model="form.src_optic_type" filterable allow-create default-first-option style="width: 100%">
                <el-option v-for="m in opticCandidates" :key="m" :label="m" :value="m" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="目的模块型号">
              <el-select v-model="form.dst_optic_type" filterable allow-create default-first-option style="width: 100%">
                <el-option v-for="m in opticCandidates" :key="m" :label="m" :value="m" />
              </el-select>
            </el-form-item>
          </el-col>
        </el-row>

        <el-row :gutter="16">
          <el-col :span="10">
            <el-form-item label="光纤/线缆类型" required>
              <el-select v-model="form.fiber_type" filterable allow-create default-first-option style="width: 100%">
                <el-option v-for="c in cableCandidates" :key="c" :label="c" :value="c" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="7">
            <el-form-item label="线缆长度(米)">
              <el-input
                v-model="cableLengthInput"
                clearable
                placeholder="选填(不默认赋值，可批量改)"
              />
            </el-form-item>
          </el-col>
          <el-col :span="7">
            <el-form-item label="备注">
              <el-input v-model="form.remark" placeholder="选填链路用途说明" />
            </el-form-item>
          </el-col>
        </el-row>
      </el-form>
    </div>

    <template #footer>
      <el-button @click="$emit('update:modelValue', false)">取消</el-button>
      <el-button type="primary" :loading="saving" @click="submitLinks">
        {{ editLink ? '保存连线修改' : `确认创建连线 (${Math.max(1, selectedSrcPortIds.length)} 条)` }}
      </el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { AllowedPartOption, DeviceInterface, LinkUsageType, ProjectLink } from '@/types/models'

const props = defineProps<{
  modelValue: boolean
  initialSrcDeviceId?: string
  initialSrcInterfaceId?: string
  initialDstDeviceId?: string
  initialDstInterfaceId?: string
  editLink?: ProjectLink | null
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'saved'): void
}>()

const store = useWorkspaceStore()
const saving = ref(false)
const showPortSelectors = ref(true)

const srcDeviceId = ref('')
const dstDeviceId = ref('')
const srcPorts = ref<DeviceInterface[]>([])
const dstPorts = ref<DeviceInterface[]>([])
const srcPortKeyword = ref('')
const dstPortKeyword = ref('')
const selectedSrcPortIds = ref<string[]>([])
const selectedDstPortIds = ref<string[]>([])

const selectedPartIdx = ref(0)
const cableLengthInput = ref('')

const form = reactive<{
  part_category: string
  src_optic_type: string
  dst_optic_type: string
  fiber_type: string
  link_group: string
  link_usage: LinkUsageType
  remark: string
}>({
  part_category: 'optic_fiber',
  src_optic_type: '',
  dst_optic_type: '',
  fiber_type: '',
  link_group: '',
  link_usage: 'normal',
  remark: ''
})

const srcDevice = computed(() => store.devices.find((d) => d.id === srcDeviceId.value) || null)
const dstDevice = computed(() => store.devices.find((d) => d.id === dstDeviceId.value) || null)

const filteredSrcPorts = computed(() => {
  const kw = srcPortKeyword.value.trim().toLowerCase()
  return kw ? srcPorts.value.filter((p) => p.port_name.toLowerCase().includes(kw) || p.port_rate.toLowerCase().includes(kw)) : srcPorts.value
})

const filteredDstPorts = computed(() => {
  const kw = dstPortKeyword.value.trim().toLowerCase()
  return kw ? dstPorts.value.filter((p) => p.port_name.toLowerCase().includes(kw) || p.port_rate.toLowerCase().includes(kw)) : dstPorts.value
})

const spacePreview = computed(() => {
  const s = srcDevice.value
  const d = dstDevice.value
  if (!s || !d || !s.room?.trim() || !d.room?.trim() || !s.cabinet?.trim() || !d.cabinet?.trim()) {
    return { type: 'unknown', label: '位置待定', isCrossRoom: '待定', isCrossCab: '待定', tagType: 'info' as const }
  }
  const diffRegion = s.region?.trim() && d.region?.trim() && s.region.trim() !== d.region.trim()
  if (diffRegion || s.room.trim() !== d.room.trim()) {
    return { type: 'cross_room', label: '跨机房互联', isCrossRoom: '是', isCrossCab: '否', tagType: 'danger' as const }
  }
  if (s.cabinet.trim() !== d.cabinet.trim()) {
    return { type: 'cross_cabinet', label: '同机房跨机柜', isCrossRoom: '否', isCrossCab: '是', tagType: 'warning' as const }
  }
  return { type: 'intra_cabinet', label: '同机柜内互联', isCrossRoom: '否', isCrossCab: '否', tagType: 'success' as const }
})

const primarySrcPort = computed(() => srcPorts.value.find((p) => p.id === selectedSrcPortIds.value[0]) || null)
const primaryDstPort = computed(() => dstPorts.value.find((p) => p.id === selectedDstPortIds.value[0]) || null)

const rateWarning = computed(() => {
  if (!primarySrcPort.value || !primaryDstPort.value) return ''
  if (primarySrcPort.value.port_rate !== primaryDstPort.value.port_rate) {
    return `注意：源口速率 (${primarySrcPort.value.port_rate}) 与目口速率 (${primaryDstPort.value.port_rate}) 不一致，请确认降速兼容或点击口旁 [切速率]`
  }
  return ''
})

const availablePartOptions = computed<AllowedPartOption[]>(() => {
  const p = primarySrcPort.value || srcPorts.value[0]
  if (p && p.interface_spec_code && store.interfaceSpecMap[p.interface_spec_code]?.allowed_parts?.length) {
    return store.interfaceSpecMap[p.interface_spec_code].allowed_parts
  }
  return [
    {
      part_category: 'optic_fiber',
      label: '光模块 + 光纤跳线',
      rate: p?.port_rate || '10G',
      optic_models: ['10G-SFP+-SR (多模)', '10G-SFP+-LR (单模10km)', '100G-QSFP28-SR4 (MPO多模)', '100G-QSFP28-LR4 (LC单模10km)'],
      cable_types: ['LC-LC OM3多模双芯光纤', 'LC-LC OS2单模双芯光纤', 'MPO-MPO OM4多模光纤(8/12芯)']
    },
    {
      part_category: 'rj45_cable',
      label: '电口 + 以太网网线',
      rate: '1G',
      optic_models: null,
      cable_types: ['Cat6非屏蔽网线', 'Cat6A屏蔽网线']
    },
    {
      part_category: 'dac',
      label: 'DAC 高速直连铜缆',
      rate: '10G',
      optic_models: null,
      cable_types: ['SFP+高速电缆(DAC)', 'QSFP28高速电缆(DAC)']
    }
  ]
})

const currentPartOpt = computed(() => availablePartOptions.value[selectedPartIdx.value] || availablePartOptions.value[0])
const needsStandaloneOptic = computed(() =>
  form.part_category === 'optic_fiber' || form.part_category === 'copper_module'
)
const opticCandidates = computed(() => currentPartOpt.value?.optic_models || [])
const cableCandidates = computed(() => currentPartOpt.value?.cable_types || ['LC-LC OM3多模双芯光纤', 'LC-LC OS2单模双芯光纤', 'Cat6非屏蔽网线'])

function applyPartOption() {
  const opt = currentPartOpt.value
  if (!opt) return
  form.part_category = opt.part_category
  const isCrossRoom = spacePreview.value.type === 'cross_room'
  if (opt.optic_models && opt.optic_models.length > 0) {
    let pick = opt.optic_models[0]
    if (isCrossRoom) {
      const sm = opt.optic_models.find((m) => m.includes('LR') || m.includes('LX') || m.includes('单模'))
      if (sm) pick = sm
    }
    form.src_optic_type = pick
    form.dst_optic_type = pick
  } else {
    form.src_optic_type = ''
    form.dst_optic_type = ''
  }
  if (opt.cable_types && opt.cable_types.length > 0) {
    let cPick = opt.cable_types[0]
    if (isCrossRoom) {
      const os2 = opt.cable_types.find((c) => c.includes('OS2') || c.includes('单模'))
      if (os2) cPick = os2
    }
    form.fiber_type = cPick
  }
}

function onUsageChanged() {
  if (form.link_usage === 'stack-link') {
    const stackIdx = availablePartOptions.value.findIndex((o) => o.part_category === 'stack_cable')
    if (stackIdx >= 0) {
      selectedPartIdx.value = stackIdx
      applyPartOption()
    }
  } else if (form.link_usage === 'peer-link' && !form.link_group) {
    form.link_group = 'M-LAG-PeerLink'
  }
}

function isPortDisabled(p: DeviceInterface, allowLinkId?: string): boolean {
  return !!p.occupied_link_id && p.occupied_link_id !== allowLinkId
}

function toggleSrcPort(p: DeviceInterface) {
  if (isPortDisabled(p, props.editLink?.id)) return
  if (props.editLink) {
    selectedSrcPortIds.value = [p.id]
    return
  }
  const idx = selectedSrcPortIds.value.indexOf(p.id)
  if (idx >= 0) {
    selectedSrcPortIds.value.splice(idx, 1)
  } else {
    const first = selectedSrcPortIds.value.length === 0
    selectedSrcPortIds.value.push(p.id)
    if (first) {
      selectedPartIdx.value = 0
      applyPartOption()
    }
  }
}

function toggleDstPort(p: DeviceInterface) {
  if (isPortDisabled(p, props.editLink?.id)) return
  if (props.editLink) {
    selectedDstPortIds.value = [p.id]
    return
  }
  const idx = selectedDstPortIds.value.indexOf(p.id)
  if (idx >= 0) {
    selectedDstPortIds.value.splice(idx, 1)
  } else {
    selectedDstPortIds.value.push(p.id)
  }
}

async function onSrcDeviceSelectChange() {
  selectedSrcPortIds.value = []
  await loadSrcInterfaces()
}

async function onDstDeviceSelectChange() {
  selectedDstPortIds.value = []
  await loadDstInterfaces()
}

async function loadSrcInterfaces() {
  if (!store.currentProject || !srcDeviceId.value) {
    srcPorts.value = []
    return
  }
  srcPorts.value = await api.listDeviceInterfaces(store.currentProject.id, srcDeviceId.value)
}

async function loadDstInterfaces() {
  if (!store.currentProject || !dstDeviceId.value) {
    dstPorts.value = []
    return
  }
  dstPorts.value = await api.listDeviceInterfaces(store.currentProject.id, dstDeviceId.value)
}

async function handleSwitchPortRate(p: DeviceInterface, rate: string) {
  if (!store.currentProject) return
  try {
    await api.switchInterfaceRate(store.currentProject.id, p.id, rate)
    p.port_rate = rate
    ElMessage.success(`接口 ${p.port_name} 速率已切换为 ${rate}`)
  } catch (e: any) {
    ElMessage.error(e.message)
  }
}

watch(
  () => props.modelValue,
  async (visible) => {
    if (!visible || !store.currentProject) return
    srcPortKeyword.value = ''
    dstPortKeyword.value = ''

    if (props.editLink) {
      showPortSelectors.value = true
      const lnk = props.editLink
      srcDeviceId.value = lnk.src_device_id
      dstDeviceId.value = lnk.dst_device_id
      await Promise.all([loadSrcInterfaces(), loadDstInterfaces()])
      selectedSrcPortIds.value = [lnk.src_interface_id]
      selectedDstPortIds.value = [lnk.dst_interface_id]
      form.part_category = lnk.part_category
      form.src_optic_type = lnk.src_optic_type
      form.dst_optic_type = lnk.dst_optic_type
      form.fiber_type = lnk.fiber_type
      form.link_group = lnk.link_group
      form.link_usage = lnk.link_usage
      form.remark = lnk.remark
      cableLengthInput.value = lnk.cable_length !== null && lnk.cable_length !== undefined ? String(lnk.cable_length) : ''
      const matchIdx = availablePartOptions.value.findIndex((o) => o.part_category === lnk.part_category)
      selectedPartIdx.value = matchIdx >= 0 ? matchIdx : 0
    } else {
      srcDeviceId.value = props.initialSrcDeviceId || store.devices[0]?.id || ''
      dstDeviceId.value = props.initialDstDeviceId || store.devices[1]?.id || store.devices[0]?.id || ''
      await Promise.all([loadSrcInterfaces(), loadDstInterfaces()])
      if (props.initialSrcInterfaceId && props.initialDstInterfaceId) {
        selectedSrcPortIds.value = [props.initialSrcInterfaceId]
        selectedDstPortIds.value = [props.initialDstInterfaceId]
        showPortSelectors.value = false
      } else {
        selectedSrcPortIds.value = []
        selectedDstPortIds.value = []
        showPortSelectors.value = true
      }
      form.link_usage = 'normal'
      form.link_group = ''
      form.remark = ''
      // Strictly empty cable length by default! Never auto-assign length!
      cableLengthInput.value = ''
      selectedPartIdx.value = 0
      applyPartOption()
    }
  }
)

async function submitLinks() {
  if (!store.currentProject) return
  if (selectedSrcPortIds.value.length === 0 || selectedDstPortIds.value.length === 0) {
    ElMessage.warning('请在左右两侧选择源端口与目的端口')
    return
  }
  if (selectedSrcPortIds.value.length !== selectedDstPortIds.value.length) {
    ElMessage.warning(`源端口已选 ${selectedSrcPortIds.value.length} 个，目的端口已选 ${selectedDstPortIds.value.length} 个，两侧数量须一致以便一对一配对连线`)
    return
  }

  let parsedLength: number | null = null
  if (cableLengthInput.value.trim() !== '') {
    const n = Number(cableLengthInput.value.trim())
    if (Number.isNaN(n) || n <= 0) {
      ElMessage.warning('线缆长度请输入大于 0 的数字（留空则暂不设置）')
      return
    }
    parsedLength = n
  }

  saving.value = true
  try {
    if (props.editLink) {
      await api.updateLink(store.currentProject.id, props.editLink.id, {
        src_device_id: srcDeviceId.value,
        src_interface_id: selectedSrcPortIds.value[0],
        dst_device_id: dstDeviceId.value,
        dst_interface_id: selectedDstPortIds.value[0],
        part_category: form.part_category,
        src_optic_type: needsStandaloneOptic.value ? form.src_optic_type : '',
        dst_optic_type: needsStandaloneOptic.value ? form.dst_optic_type : '',
        fiber_type: form.fiber_type,
        cable_length: parsedLength,
        link_group: form.link_group,
        link_usage: form.link_usage,
        remark: form.remark
      })
      ElMessage.success('物理连线已更新')
    } else {
      const batch = selectedSrcPortIds.value.map((sIf, idx) => ({
        src_device_id: srcDeviceId.value,
        src_interface_id: sIf,
        dst_device_id: dstDeviceId.value,
        dst_interface_id: selectedDstPortIds.value[idx],
        part_category: form.part_category,
        src_optic_type: needsStandaloneOptic.value ? form.src_optic_type : '',
        dst_optic_type: needsStandaloneOptic.value ? form.dst_optic_type : '',
        fiber_type: form.fiber_type,
        cable_length: parsedLength,
        link_group: form.link_group,
        link_usage: form.link_usage,
        remark: form.remark
      }))
      await api.createLinks(store.currentProject.id, batch)
      ElMessage.success(`成功创建 ${batch.length} 条物理连线`)
    }
    await store.reloadProjectAll()
    emit('saved')
    emit('update:modelValue', false)
  } catch (e: any) {
    ElMessage.error(e.message)
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.preselected-endpoints {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 10px 12px;
  background: #f8fafc;
  border: 1px solid #cbd5e1;
  border-radius: 6px;
  flex-wrap: wrap;
}
.pre-ep {
  display: flex;
  align-items: center;
  gap: 8px;
}
.ep-badge {
  font-size: 11px;
  font-weight: 700;
  padding: 2px 6px;
  border-radius: 4px;
  color: #ffffff;
}
.ep-badge.src {
  background: #2563eb;
}
.ep-badge.dst {
  background: #059669;
}
.ep-info {
  display: flex;
  flex-direction: column;
}
.ep-host {
  font-size: 13px;
  font-weight: 700;
  color: #0f172a;
}
.ep-sub {
  font-size: 11px;
  color: #64748b;
}
.ep-port-tag {
  font-family: Consolas, monospace;
  font-weight: 700;
}
.pre-arrow {
  font-size: 16px;
  font-weight: 700;
  color: #64748b;
}
.endpoint-box {
  border: 1px solid #cbd5e1;
  border-radius: 6px;
  padding: 10px;
  background: #f8fafc;
}
.ep-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.ep-loc {
  font-size: 12px;
  color: #64748b;
  margin-top: 4px;
}
.port-list {
  height: 210px;
  overflow-y: auto;
  background: #ffffff;
  border: 1px solid #e2e8f0;
  border-radius: 4px;
  padding: 4px;
}
.port-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 5px 8px;
  border-radius: 4px;
  cursor: pointer;
  font-size: 12.5px;
  border-bottom: 1px solid #f8fafc;
}
.port-item:hover:not(.disabled) {
  background: #eff6ff;
}
.port-item.selected {
  background: #dbeafe;
  font-weight: 600;
}
.port-item.disabled {
  opacity: 0.55;
  cursor: not-allowed;
  background: #f1f5f9;
}
.port-main {
  display: flex;
  align-items: center;
  gap: 8px;
}
.port-name {
  font-family: Consolas, monospace;
}
.rate-switch-btn {
  font-size: 11px;
  color: #2563eb;
  cursor: pointer;
  padding: 1px 4px;
}
.occ-badge {
  font-size: 11px;
  color: #dc2626;
}
.space-preview-strip {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-top: 10px;
  padding: 8px 12px;
  background: #f1f5f9;
  border-radius: 6px;
  font-size: 13px;
}
.rate-warn {
  color: #b45309;
  font-size: 12px;
  font-weight: 600;
}
.pair-count {
  font-size: 12.5px;
  color: #1e40af;
}
</style>
