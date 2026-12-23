<template>
  <n-modal
    :show="modelValue && !!linkSession"
    preset="card"
    :title="editLink ? '编辑物理端口连线' : showPortSelectors ? '创建物理端口连线' : '填写物理连线信息'"
    :style="{ width: showPortSelectors ? 'min(1160px, 94vw)' : 'min(820px, 90vw)' }"
    :mask-closable="false"
    @update:show="closeLinkSession"
  >
    <div class="link-modal-body">
      <!-- Compact Pre-Selected Endpoint Summary (when ports already picked on canvas) -->
      <div v-if="!showPortSelectors && srcDevice && dstDevice" class="preselected-endpoints">
        <div class="pre-ep">
          <span class="ep-badge src">源端</span>
          <div class="ep-info">
            <div class="ep-host mono">{{ srcDevice.hostname }}</div>
            <div class="ep-sub">{{ srcDevice.region || '-' }} / {{ srcDevice.room || '未设机房' }} / {{ srcDevice.cabinet || '未设机柜' }}</div>
          </div>
          <n-tag type="info" size="small" :bordered="false" class="mono">
            {{ primarySrcPort?.port_name || '-' }} ({{ primarySrcPort?.port_rate || '-' }})
          </n-tag>
          <n-dropdown
            v-if="primarySrcPort && primarySrcPort.supported_rates && primarySrcPort.supported_rates.length > 1"
            trigger="click"
            :options="rateDropdownOptions(primarySrcPort)"
            @select="(r: string) => handleSwitchPortRate(primarySrcPort!, r)"
          >
            <span class="rate-switch-btn">切速率 ▾</span>
          </n-dropdown>
        </div>

        <ArrowLeftRight :size="18" class="pre-arrow" />

        <div class="pre-ep">
          <span class="ep-badge dst">对端</span>
          <div class="ep-info">
            <div class="ep-host mono">{{ dstDevice.hostname }}</div>
            <div class="ep-sub">{{ dstDevice.region || '-' }} / {{ dstDevice.room || '未设机房' }} / {{ dstDevice.cabinet || '未设机柜' }}</div>
          </div>
          <n-tag type="success" size="small" :bordered="false" class="mono">
            {{ primaryDstPort?.port_name || '-' }} ({{ primaryDstPort?.port_rate || '-' }})
          </n-tag>
          <n-dropdown
            v-if="primaryDstPort && primaryDstPort.supported_rates && primaryDstPort.supported_rates.length > 1"
            trigger="click"
            :options="rateDropdownOptions(primaryDstPort)"
            @select="(r: string) => handleSwitchPortRate(primaryDstPort!, r)"
          >
            <span class="rate-switch-btn">切速率 ▾</span>
          </n-dropdown>
        </div>

        <n-button text type="primary" size="small" @click="showPortSelectors = true">
          重选 / 批量多选端口 ▾
        </n-button>
      </div>

      <!-- 2-Column Endpoint Port Selectors -->
      <n-grid v-if="showPortSelectors" :cols="2" :x-gap="16">
        <n-gi>
          <div class="endpoint-box">
            <div class="ep-header">
              <strong>源端设备 (Source)</strong>
              <n-select
                v-model:value="srcDeviceId"
                :options="deviceOptions"
                filterable
                size="small"
                style="width: 250px"
                @update:value="onSrcDeviceSelectChange"
              />
            </div>
            <div v-if="srcDevice" class="ep-loc">
              位置：{{ srcDevice.region || '-' }} / {{ srcDevice.room || '未设机房' }} / {{ srcDevice.cabinet || '未设机柜' }} {{ srcDevice.u_range_text }}
            </div>
            <n-input
              v-model:value="srcPortKeyword"
              size="small"
              placeholder="筛选源端口 (如 10GE / 100GE / port)..."
              clearable
              style="margin: 8px 0"
            />
            <div class="port-range-bar">
              <n-input
                v-model:value="srcRangeExpr"
                size="tiny"
                placeholder="区间勾选 如 1-4 或 10GE1/0/1-4"
                style="flex: 1"
                @keyup.enter="applyRangeSelect('src')"
              />
              <n-button size="tiny" secondary @click="applyRangeSelect('src')">区间选中</n-button>
              <n-button size="tiny" quaternary @click="selectedSrcPortIds = []">清空</n-button>
            </div>
            <div class="port-list">
              <div
                v-for="(p, pIdx) in filteredSrcPorts"
                :key="p.id"
                class="port-item"
                :class="{
                  selected: selectedSrcPortIds.includes(p.id),
                  disabled: isPortDisabled(p, editLink?.id)
                }"
                @click="(ev: MouseEvent) => toggleSrcPort(p, pIdx, ev)"
              >
                <div class="port-main">
                  <n-checkbox
                    :checked="selectedSrcPortIds.includes(p.id)"
                    :disabled="isPortDisabled(p, editLink?.id)"
                    @click.stop
                    @update:checked="toggleSrcPort(p)"
                  />
                  <span class="port-name mono">{{ p.port_name }}</span>
                  <n-tag size="tiny" :bordered="false">{{ p.connector }} · {{ p.port_rate }}</n-tag>
                  <n-dropdown
                    v-if="p.supported_rates && p.supported_rates.length > 1"
                    trigger="click"
                    :options="rateDropdownOptions(p)"
                    @select="(r: string) => handleSwitchPortRate(p, r)"
                  >
                    <span class="rate-switch-btn" @click.stop>切速率 ▾</span>
                  </n-dropdown>
                </div>
                <span v-if="p.occupied_link_id && p.occupied_link_id !== editLink?.id" class="occ-badge">
                  已占: {{ p.peer_summary }}
                </span>
              </div>
            </div>
          </div>
        </n-gi>

        <n-gi>
          <div class="endpoint-box">
            <div class="ep-header">
              <strong>目的端设备 (Destination)</strong>
              <n-select
                v-model:value="dstDeviceId"
                :options="deviceOptions"
                filterable
                size="small"
                style="width: 250px"
                @update:value="onDstDeviceSelectChange"
              />
            </div>
            <div v-if="dstDevice" class="ep-loc">
              位置：{{ dstDevice.region || '-' }} / {{ dstDevice.room || '未设机房' }} / {{ dstDevice.cabinet || '未设机柜' }} {{ dstDevice.u_range_text }}
            </div>
            <n-input
              v-model:value="dstPortKeyword"
              size="small"
              placeholder="筛选目的端口..."
              clearable
              style="margin: 8px 0"
            />
            <div class="port-range-bar">
              <n-input
                v-model:value="dstRangeExpr"
                size="tiny"
                placeholder="区间勾选 如 1-4 或 10GE1/0/1-4"
                style="flex: 1"
                @keyup.enter="applyRangeSelect('dst')"
              />
              <n-button size="tiny" secondary @click="applyRangeSelect('dst')">区间选中</n-button>
              <n-button size="tiny" quaternary @click="selectedDstPortIds = []">清空</n-button>
            </div>
            <div class="port-list">
              <div
                v-for="(p, pIdx) in filteredDstPorts"
                :key="p.id"
                class="port-item"
                :class="{
                  selected: selectedDstPortIds.includes(p.id),
                  disabled: isPortDisabled(p, editLink?.id)
                }"
                @click="(ev: MouseEvent) => toggleDstPort(p, pIdx, ev)"
              >
                <div class="port-main">
                  <n-checkbox
                    :checked="selectedDstPortIds.includes(p.id)"
                    :disabled="isPortDisabled(p, editLink?.id)"
                    @click.stop
                    @update:checked="toggleDstPort(p)"
                  />
                  <span class="port-name mono">{{ p.port_name }}</span>
                  <n-tag size="tiny" :bordered="false">{{ p.connector }} · {{ p.port_rate }}</n-tag>
                  <n-dropdown
                    v-if="p.supported_rates && p.supported_rates.length > 1"
                    trigger="click"
                    :options="rateDropdownOptions(p)"
                    @select="(r: string) => handleSwitchPortRate(p, r)"
                  >
                    <span class="rate-switch-btn" @click.stop>切速率 ▾</span>
                  </n-dropdown>
                </div>
                <span v-if="p.occupied_link_id && p.occupied_link_id !== editLink?.id" class="occ-badge">
                  已占: {{ p.peer_summary }}
                </span>
              </div>
            </div>
          </div>
        </n-gi>
      </n-grid>

      <!-- C2 Eth-Trunk / Quick Batch Assistant & Last-Used Recall -->
      <div v-if="!editLink" class="trunk-assistant-strip">
        <div class="ta-left">
          <span class="ta-title">快捷连线助手：</span>
          <n-button-group size="tiny">
            <n-button @click="quickPickFreePairs(2)">选2对空闲口</n-button>
            <n-button @click="quickPickFreePairs(4)">选4对空闲口</n-button>
            <n-button @click="quickPickFreePairs(8)">选8对空闲口</n-button>
          </n-button-group>
          <n-checkbox v-model:checked="crossOrderPair" size="small">交叉配对 (逆序)</n-checkbox>
          <n-button size="tiny" secondary type="primary" @click="applySuggestedTrunk">
            填入建议聚合号 ({{ suggestedEthTrunk }})
          </n-button>
        </div>
        <n-button v-if="hasLastSavedParts" size="tiny" secondary type="info" @click="recallLastLinkParts">
          沿用上次部件与线长
        </n-button>
      </div>

      <!-- Real-time Space Derivation, Multi-Pair Rate Check & Media Consistency Strip -->
      <div class="space-preview-strip">
        <div class="space-left">
          <span>布线空间：</span>
          <n-tag :type="spacePreview.tagType" size="small" :bordered="false">{{ spacePreview.label }}</n-tag>
          <span class="space-meta">
            跨机房 = <strong>{{ spacePreview.isCrossRoom }}</strong> ｜ 跨机柜 = <strong>{{ spacePreview.isCrossCab }}</strong>
          </span>
        </div>
        <div class="pair-count tabular-nums">
          已选源端 <strong>{{ selectedSrcPortIds.length }}</strong> 端口 ⟷ 目的端 <strong>{{ selectedDstPortIds.length }}</strong> 端口
        </div>
      </div>

      <div v-if="pairRateDiagnostic.errors.length" class="diag-banner err">
        {{ pairRateDiagnostic.errors.join('；') }}
      </div>
      <div v-else-if="pairRateDiagnostic.warns.length" class="diag-banner warn">
        {{ pairRateDiagnostic.warns.join('；') }}
      </div>
      <div v-if="mediaConsistencyError" class="diag-banner err">
        介质核查拦截：{{ mediaConsistencyError }}
      </div>

      <!-- Link Usage, Group, Transceivers & Custom Length -->
      <n-form :model="form" label-placement="top" style="margin-top: 14px" @submit.prevent>
        <n-grid :cols="3" :x-gap="14">
          <n-form-item-gi label="链路用途" required>
            <n-select v-model:value="form.link_usage" :options="usageOptions" @update:value="onUsageChanged" />
          </n-form-item-gi>
          <n-form-item-gi label="逻辑组 / 聚合号">
            <n-select
              v-model:value="form.link_group"
              :options="linkGroupOptions"
              filterable
              tag
              clearable
              placeholder="如 Eth-Trunk1 / Bond0 (可手输)"
            />
          </n-form-item-gi>
          <n-form-item-gi label="可用部件方案" required>
            <n-select
              v-model:value="selectedPartIdx"
              :options="partSelectOptions"
              @update:value="applyPartOption"
            />
          </n-form-item-gi>
        </n-grid>

        <div v-if="needsStandaloneOptic && store.projectOpticScopeRestricted && opticCandidates.length === 0" class="diag-banner warn" style="margin-bottom: 10px">
          当前项目已限定光模块范围，且当前端口没有可用的已启用光模块。请前往「项目设置 → 设备与光模块」启用对应模块，或改选 DAC / AOC / 堆叠线 / 网线等电缆方案。
        </div>

        <n-grid v-if="needsStandaloneOptic" :cols="2" :x-gap="14">
          <n-form-item-gi label="源端模块型号">
            <n-select
              v-model:value="form.src_optic_type"
              :options="opticCandidates.map((m) => ({ label: m, value: m }))"
              filterable
              :tag="!store.projectOpticScopeRestricted"
              :clearable="store.projectOpticScopeRestricted"
              :placeholder="store.projectOpticScopeRestricted ? '仅限项目已启用光模块' : '选择或输入光模块型号'"
              @update:value="onSrcOpticChanged"
            />
          </n-form-item-gi>
          <n-form-item-gi label="目的模块型号">
            <n-select
              v-model:value="form.dst_optic_type"
              :options="opticCandidates.map((m) => ({ label: m, value: m }))"
              filterable
              :tag="!store.projectOpticScopeRestricted"
              :clearable="store.projectOpticScopeRestricted"
              :placeholder="store.projectOpticScopeRestricted ? '仅限项目已启用光模块' : '选择或输入光模块型号'"
            />
          </n-form-item-gi>
        </n-grid>

        <n-grid :cols="3" :x-gap="14">
          <n-form-item-gi label="光纤 / 线缆类型" required>
            <n-select
              v-model:value="form.fiber_type"
              :options="cableCandidates.map((c) => ({ label: c, value: c }))"
              filterable
              :tag="!isFiberRestricted"
              :placeholder="isFiberRestricted ? '仅限匹配项目光模块的标准光纤' : '选择或输入线缆类型'"
            />
          </n-form-item-gi>
          <n-form-item-gi label="线缆长度 (米)">
            <n-input v-model:value="cableLengthInput" clearable placeholder="选填(米)，留空待后续补充" />
          </n-form-item-gi>
          <n-form-item-gi label="备注">
            <n-input v-model:value="form.remark" placeholder="选填链路用途说明" />
          </n-form-item-gi>
          <n-form-item-gi label="链路标签">
            <n-select
              v-model:value="form.tags"
              multiple
              filterable
              tag
              clearable
              :options="linkTagOptions"
              placeholder="选择或输入链路标签（回车创建）"
            />
          </n-form-item-gi>
        </n-grid>
      </n-form>
    </div>

    <template #footer>
      <div class="modal-footer-end">
        <n-button @click="$emit('update:modelValue', false)">取消</n-button>
        <n-button type="primary" :loading="saving" @click="submitLinks">
          {{ editLink ? '保存连线修改' : `确认创建连线 (${Math.max(1, selectedSrcPortIds.length)} 条)` }}
        </n-button>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, reactive, computed, shallowRef, watch } from 'vue'
import {
  NModal,
  NButton,
  NButtonGroup,
  NTag,
  NSelect,
  NInput,
  NCheckbox,
  NDropdown,
  NForm,
  NFormItemGi,
  NGrid,
  NGi,
  useMessage,
  useDialog
} from 'naive-ui'
import { ArrowLeftRight } from 'lucide-vue-next'
import { useWorkspaceStore, type WorkspaceProjectContext } from '@/stores/workspace'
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
const message = useMessage()
const dialog = useDialog()

interface LinkSession {
  context: WorkspaceProjectContext
  project: NonNullable<typeof store.currentProject>
  editLink: ProjectLink | null
  generation: number
}
const linkSession = shallowRef<LinkSession | null>(null)
let modalGeneration = 0
let srcLoadSequence = 0
let dstLoadSequence = 0
let submitSequence = 0

function ownsLinkSession(session: LinkSession): boolean {
  return linkSession.value === session && session.generation === modalGeneration && props.modelValue &&
    store.currentProject === session.project && store.isProjectContextCurrent(session.context) &&
    (props.editLink || null) === session.editLink
}

function closeLinkSession() {
  linkSession.value = null
  ++modalGeneration
  ++srcLoadSequence
  ++dstLoadSequence
  ++submitSequence
  saving.value = false
  emit('update:modelValue', false)
}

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
const srcRangeExpr = ref('')
const dstRangeExpr = ref('')
const crossOrderPair = ref(false)
const lastSrcIdx = ref<number | null>(null)
const lastDstIdx = ref<number | null>(null)

const LAST_PARTS_KEY = 'lingtopo_last_link_parts_v1'
const hasLastSavedParts = ref((() => {
  if (typeof window === 'undefined') return false
  try {
    return Boolean(window.localStorage.getItem(LAST_PARTS_KEY))
  } catch {
    return false
  }
})())

const selectedPartIdx = ref(0)
const cableLengthInput = ref('')

const form = reactive<{
  part_category: string
  src_optic_type: string
  dst_optic_type: string
  fiber_type: string
  link_group: string | null
  link_usage: LinkUsageType
  remark: string
  tags: string[]
}>({
  part_category: 'optic_fiber',
  src_optic_type: '',
  dst_optic_type: '',
  fiber_type: '',
  link_group: null,
  link_usage: 'normal',
  remark: '',
  tags: []
})

const linkTagOptions = computed(() => {
  const seen = new Map<string, string>()
  for (const link of store.links) {
    for (const raw of link.tags || []) {
      const tag = raw.trim()
      if (!tag) continue
      const key = tag.toLowerCase()
      if (!seen.has(key)) seen.set(key, tag)
    }
  }
  return [...seen.values()].sort((a, b) => a.localeCompare(b, 'zh-CN')).map((tag) => ({ label: tag, value: tag }))
})

const deviceOptions = computed(() =>
  store.devices.map((d) => ({
    label: `${d.hostname} (${d.model})`,
    value: d.id
  }))
)

const usageOptions = [
  { label: '常规业务互联 (normal)', value: 'normal' },
  { label: '★ peer-link (M-LAG核心链路)', value: 'peer-link' },
  { label: '★ dad (双主检测心跳线)', value: 'dad' },
  { label: '★ stack-link (交换机堆叠线)', value: 'stack-link' },
  { label: '带外管理网连线 (mgmt)', value: 'mgmt' },
  { label: 'Console 串口线 (console)', value: 'console' }
]

const suggestedEthTrunk = computed(() => {
  const usedNums = new Set<number>()
  for (const l of store.links) {
    const m = (l.link_group || '').match(/Eth-Trunk(\d+)/i)
    if (m) usedNums.add(Number(m[1]))
  }
  for (let i = 1; i <= 128; i++) {
    if (!usedNums.has(i)) return `Eth-Trunk${i}`
  }
  return 'Eth-Trunk1'
})

const linkGroupOptions = computed(() => [
  { label: `${suggestedEthTrunk.value} (推荐空闲聚合号)`, value: suggestedEthTrunk.value },
  { label: 'Eth-Trunk1', value: 'Eth-Trunk1' },
  { label: 'Eth-Trunk2', value: 'Eth-Trunk2' },
  { label: 'Eth-Trunk10', value: 'Eth-Trunk10' },
  { label: 'M-LAG-PeerLink', value: 'M-LAG-PeerLink' },
  { label: 'Bond0', value: 'Bond0' },
  { label: 'Stack-1', value: 'Stack-1' }
])

function rateDropdownOptions(p: DeviceInterface) {
  return (p.supported_rates || []).map((r) => ({ label: `切换为 ${r}`, key: r }))
}

const srcDevice = computed(() => store.devices.find((d) => d.id === srcDeviceId.value) || null)
const dstDevice = computed(() => store.devices.find((d) => d.id === dstDeviceId.value) || null)

const filteredSrcPorts = computed(() => {
  const kw = srcPortKeyword.value.trim().toLowerCase()
  return kw
    ? srcPorts.value.filter((p) => p.port_name.toLowerCase().includes(kw) || p.port_rate.toLowerCase().includes(kw))
    : srcPorts.value
})

const filteredDstPorts = computed(() => {
  const kw = dstPortKeyword.value.trim().toLowerCase()
  return kw
    ? dstPorts.value.filter((p) => p.port_name.toLowerCase().includes(kw) || p.port_rate.toLowerCase().includes(kw))
    : dstPorts.value
})

const spacePreview = computed(() => {
  const s = srcDevice.value
  const d = dstDevice.value
  if (!s || !d || !s.room?.trim() || !d.room?.trim() || !s.cabinet?.trim() || !d.cabinet?.trim()) {
    return { type: 'unknown', label: '位置待定', isCrossRoom: '待定', isCrossCab: '待定', tagType: 'default' as const }
  }
  const diffRegion = s.region?.trim() && d.region?.trim() && s.region.trim() !== d.region.trim()
  if (diffRegion || s.room.trim() !== d.room.trim()) {
    return { type: 'cross_room', label: '跨机房互联', isCrossRoom: '是', isCrossCab: '否', tagType: 'error' as const }
  }
  if (s.cabinet.trim() !== d.cabinet.trim()) {
    return { type: 'cross_cabinet', label: '同机房跨机柜', isCrossRoom: '否', isCrossCab: '是', tagType: 'warning' as const }
  }
  return { type: 'intra_cabinet', label: '同机柜内互联', isCrossRoom: '否', isCrossCab: '否', tagType: 'success' as const }
})

const primarySrcPort = computed(() => srcPorts.value.find((p) => p.id === selectedSrcPortIds.value[0]) || null)
const primaryDstPort = computed(() => dstPorts.value.find((p) => p.id === selectedDstPortIds.value[0]) || null)

const pairRateDiagnostic = computed(() => {
  const errors: string[] = []
  const warns: string[] = []
  const count = Math.min(selectedSrcPortIds.value.length, selectedDstPortIds.value.length)
  for (let i = 0; i < count; i++) {
    const sp = srcPorts.value.find((p) => p.id === selectedSrcPortIds.value[i])
    const dp = dstPorts.value.find((p) => p.id === selectedDstPortIds.value[i])
    if (!sp || !dp || sp.port_rate === dp.port_rate) continue
    const sSup = sp.supported_rates?.length ? sp.supported_rates : [sp.port_rate]
    const dSup = dp.supported_rates?.length ? dp.supported_rates : [dp.port_rate]
    const common = sSup.filter((r) => dSup.includes(r))
    if (common.length === 0) {
      errors.push(`第 ${i + 1} 对端口 ${sp.port_name}(${sp.port_rate}) ↔ ${dp.port_name}(${dp.port_rate}) 无共同支持速率`)
    } else {
      warns.push(`第 ${i + 1} 对 ${sp.port_name}(${sp.port_rate}) ↔ ${dp.port_name}(${dp.port_rate}) 将协商为共同速率`)
    }
  }
  return { errors, warns }
})

const mediaConsistencyError = computed(() => {
  if (form.part_category !== 'optic_fiber') return ''
  const sOpt = store.opticModuleMap[form.src_optic_type] || store.opticModuleMap[form.src_optic_type.split('(')[0].trim()]
  const dOpt = store.opticModuleMap[form.dst_optic_type] || store.opticModuleMap[form.dst_optic_type.split('(')[0].trim()]
  const ft = store.fiberTypeMap[form.fiber_type]

  if (sOpt && dOpt) {
    if (sOpt.fiber_mode === 'BiDi' || dOpt.fiber_mode === 'BiDi') {
      if (sOpt.fiber_mode !== 'BiDi' || dOpt.fiber_mode !== 'BiDi' || !sOpt.pair_group || sOpt.pair_group !== dOpt.pair_group || sOpt.interop_group === dOpt.interop_group) {
        return `两端 BiDi 光模块 [${sOpt.model}] 与 [${dOpt.model}] 波长/配对组不匹配`
      }
    } else if (sOpt.interop_group !== dOpt.interop_group) {
      return `两端光模块互通组不一致：${sOpt.interop_group} vs ${dOpt.interop_group}`
    }
  }
  if (sOpt && ft) {
    if (sOpt.fiber_mode === 'MM' && ft.fiber_mode !== 'MM') return `多模光模块 [${sOpt.model}] 不可搭配 [${ft.name}]`
    if ((sOpt.fiber_mode === 'SM' || sOpt.fiber_mode === 'BiDi') && ft.fiber_mode !== 'SM') return `单模光模块 [${sOpt.model}] 不可搭配 [${ft.name}]`
    if (sOpt.optical_interface === 'LC' && ft.optical_interface.startsWith('MPO')) return `LC 光口模块 [${sOpt.model}] 不可搭配 MPO 光纤`
    if (sOpt.optical_interface.startsWith('MPO') && ft.optical_interface === 'LC') return `MPO 光口模块 [${sOpt.model}] 不可搭配 LC 光纤`
  }
  return ''
})

function onSrcOpticChanged(val: string) {
  if (!form.dst_optic_type || form.part_category === 'optic_fiber') {
    const om = store.opticModuleMap[val] || store.opticModuleMap[val?.split('(')[0].trim()]
    if (om && om.fiber_mode === 'BiDi' && om.pair_group) {
      const peer = store.projectOpticModules.find((x) => x.pair_group === om.pair_group && x.interop_group !== om.interop_group)
      if (peer) form.dst_optic_type = peer.model
    } else if (!form.dst_optic_type || store.opticModuleMap[form.dst_optic_type]) {
      form.dst_optic_type = val
    }
    if (om) {
      const wantMode = om.fiber_mode === 'BiDi' ? 'SM' : om.fiber_mode
      const matchFiber = cableCandidates.value.find((c) => {
        const ft = store.fiberTypeMap[c]
        return ft && ft.fiber_mode === wantMode && ft.optical_interface === om.optical_interface
      }) || cableCandidates.value[0]
      if (matchFiber) {
        form.fiber_type = matchFiber
      } else if (isFiberRestricted.value) {
        form.fiber_type = ''
      }
    }
  }
}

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
      optic_models: [
        '10G-SFP+-SR (多模)',
        '10G-SFP+-LR (单模10km)',
        '100G-QSFP28-SR4 (MPO多模)',
        '100G-QSFP28-LR4 (LC单模10km)'
      ],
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

const partSelectOptions = computed(() =>
  availablePartOptions.value.map((opt, idx) => ({ label: opt.label, value: idx }))
)

function connectorFamilyAndRank(conn: string): [string, number] {
  const u = (conn || '').toUpperCase().trim()
  if (u.includes('OSFP800')) return ['OSFP', 800]
  if (u.includes('QSFP-DD') || u.includes('QSFP112')) return ['QSFP', 400]
  if (u.includes('QSFP56')) return ['QSFP', 200]
  if (u.includes('QSFP28')) return ['QSFP', 100]
  if (u.includes('QSFP+')) return ['QSFP', 40]
  if (u.includes('DSFP')) return ['SFP', 100]
  if (u.includes('SFP56')) return ['SFP', 50]
  if (u.includes('SFP28')) return ['SFP', 25]
  if (u.includes('SFP+')) return ['SFP', 10]
  if (u.includes('ESFP') || u === 'SFP' || u.includes('RJ45/SFP')) return ['SFP', 1]
  if (u.includes('CFP2')) return ['CFP2', 160]
  return ['', 0]
}

function isOpticCompatibleWithPort(port: DeviceInterface | null, opticModel: string, partCategory: string): boolean {
  const om = store.opticModuleMap[opticModel] || store.opticModuleMap[opticModel.split('(')[0].trim()]
  if (!om) return !store.projectOpticScopeRestricted
  if (partCategory === 'optic_fiber' && om.fiber_mode === 'Copper') return false
  if (partCategory === 'copper_module' && om.fiber_mode !== 'Copper') return false
  if (!port) return true
  const portConn = (port.connector || '').trim()
  if (portConn && om.connector && portConn.toLowerCase() !== om.connector.toLowerCase()) {
    if (!(portConn.toUpperCase().includes('SFP') && om.connector.toUpperCase().includes('SFP'))) {
      return false
    }
    const [pFam, pRank] = connectorFamilyAndRank(portConn)
    const [oFam, oRank] = connectorFamilyAndRank(om.connector)
    if (!pFam || pFam !== oFam || oRank > pRank) return false
  }
  const supported = port.supported_rates?.length ? port.supported_rates : port.port_rate ? [port.port_rate] : []
  if (om.rate && supported.length > 0 && !supported.some((r) => r.toLowerCase() === om.rate.toLowerCase())) {
    return false
  }
  return true
}

const currentPartOpt = computed(() => availablePartOptions.value[selectedPartIdx.value] || availablePartOptions.value[0])
const needsStandaloneOptic = computed(
  () => form.part_category === 'optic_fiber' || form.part_category === 'copper_module'
)
const isFiberRestricted = computed(
  () => store.projectOpticScopeRestricted && form.part_category === 'optic_fiber'
)

const opticCandidates = computed(() => {
  const raw = currentPartOpt.value?.optic_models || []
  const seen = new Set<string>()
  const out: string[] = []
  const add = (m: string) => {
    const clean = (m || '').trim()
    if (!clean || seen.has(clean)) return
    if (store.projectOpticScopeRestricted && !store.isOpticModelAllowedInProject(clean)) return
    seen.add(clean)
    out.push(clean)
  }
  for (const m of raw) add(m)
  if (needsStandaloneOptic.value) {
    const p = primarySrcPort.value || srcPorts.value[0] || null
    for (const om of store.projectOpticModules) {
      if (isOpticCompatibleWithPort(p, om.model, form.part_category)) {
        add(om.model)
      }
    }
  }
  return out
})

const cableCandidates = computed(() => {
  const base = currentPartOpt.value?.cable_types || ['LC-LC OM3多模双芯光纤', 'LC-LC OS2单模双芯光纤', 'Cat6非屏蔽网线']
  // Cables (rj45_cable, dac, aoc, stack_cable, console_cable, copper_module) are never restricted.
  if (!isFiberRestricted.value) {
    return base
  }
  const seen = new Set<string>()
  const out: string[] = []
  const selOptic = (form.src_optic_type || '').trim()
  const add = (name: string) => {
    if (!name || seen.has(name)) return
    const ft = store.fiberTypeMap[name]
    if (!ft || (ft.fiber_mode !== 'MM' && ft.fiber_mode !== 'SM')) return
    if (!store.isOpticalFiberAllowedInProject(name, selOptic || undefined)) return
    seen.add(name)
    out.push(name)
  }
  for (const c of base) add(c)
  for (const ft of store.fiberTypes) {
    if (ft.fiber_mode === 'MM' || ft.fiber_mode === 'SM') {
      add(ft.name)
    }
  }
  return out
})

function applyPartOption() {
  const opt = currentPartOpt.value
  if (!opt) return
  form.part_category = opt.part_category
  const isCrossRoom = spacePreview.value.type === 'cross_room'
  if (needsStandaloneOptic.value) {
    const pool = opticCandidates.value
    if (pool.length > 0) {
      let pick = pool[0]
      if (isCrossRoom) {
        const sm = pool.find((m) => m.includes('LR') || m.includes('LX') || m.includes('单模'))
        if (sm) pick = sm
      }
      form.src_optic_type = pick
      form.dst_optic_type = pick
      const om = store.opticModuleMap[pick] || store.opticModuleMap[pick.split('(')[0].trim()]
      if (om && om.fiber_mode === 'BiDi' && om.pair_group) {
        const peer = store.projectOpticModules.find((x) => x.pair_group === om.pair_group && x.interop_group !== om.interop_group)
        if (peer) form.dst_optic_type = peer.model
      }
    } else {
      form.src_optic_type = ''
      form.dst_optic_type = ''
    }
  } else {
    form.src_optic_type = ''
    form.dst_optic_type = ''
  }
  const cPool = isFiberRestricted.value ? cableCandidates.value : (opt.cable_types || [])
  if (cPool.length > 0) {
    let cPick = cPool[0]
    if (isCrossRoom) {
      const os2 = cPool.find((c) => c.includes('OS2') || c.includes('单模'))
      if (os2) cPick = os2
    }
    form.fiber_type = cPick
  } else if (isFiberRestricted.value) {
    form.fiber_type = ''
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

function parseRangeExpression(expr: string, portList: DeviceInterface[]): string[] {
  const clean = expr.trim()
  if (!clean) return []
  // Match optional prefix + start-end, e.g. "1-4" or "10GE1/0/1-4"
  const m = clean.match(/^(.*?)(\d+)\s*[-~至]\s*(?:.*?(\d+))$/)
  if (!m) return []
  const prefix = m[1].toLowerCase()
  const a = Number(m[2])
  const b = Number(m[3])
  const lo = Math.min(a, b)
  const hi = Math.max(a, b)
  const out: string[] = []
  for (const p of portList) {
    if (isPortDisabled(p, props.editLink?.id)) continue
    const lowerName = p.port_name.toLowerCase()
    if (prefix && !lowerName.includes(prefix)) continue
    const tailMatch = p.port_name.match(/(\d+)$/)
    if (!tailMatch) continue
    const num = Number(tailMatch[1])
    if (num >= lo && num <= hi) out.push(p.id)
  }
  return out
}

function applyRangeSelect(side: 'src' | 'dst') {
  const expr = side === 'src' ? srcRangeExpr.value : dstRangeExpr.value
  const list = side === 'src' ? filteredSrcPorts.value : filteredDstPorts.value
  const picked = parseRangeExpression(expr, list)
  if (picked.length === 0) {
    message.warning(`未匹配到区间 [${expr}] 内的空闲端口`)
    return
  }
  if (side === 'src') {
    const first = selectedSrcPortIds.value.length === 0
    selectedSrcPortIds.value = picked
    if (first) {
      selectedPartIdx.value = 0
      applyPartOption()
    }
  } else {
    selectedDstPortIds.value = picked
  }
  message.success(`已区间选中 ${picked.length} 个空闲端口`)
}

function quickPickFreePairs(count: number) {
  const freeSrc = filteredSrcPorts.value.filter((p) => !isPortDisabled(p, props.editLink?.id))
  const freeDst = filteredDstPorts.value.filter((p) => !isPortDisabled(p, props.editLink?.id))
  const n = Math.min(count, freeSrc.length, freeDst.length)
  if (n === 0) {
    message.warning('当前筛选下无可用空闲端口配对')
    return
  }
  selectedSrcPortIds.value = freeSrc.slice(0, n).map((p) => p.id)
  selectedDstPortIds.value = freeDst.slice(0, n).map((p) => p.id)
  selectedPartIdx.value = 0
  applyPartOption()
  message.success(`已自动选中 ${n} 对空闲端口`)
}

function applySuggestedTrunk() {
  form.link_group = suggestedEthTrunk.value
}

function saveLastLinkParts(parsedLength: number | null, parts: Pick<typeof form, 'part_category' | 'src_optic_type' | 'dst_optic_type' | 'fiber_type' | 'link_usage'>) {
  if (typeof window === 'undefined') return
  try {
    window.localStorage.setItem(
      LAST_PARTS_KEY,
      JSON.stringify({
        ...parts,
        cable_length: parsedLength
      })
    )
    hasLastSavedParts.value = true
  } catch {
    // ignore storage errors
  }
}

function recallLastLinkParts() {
  if (typeof window === 'undefined') return
  try {
    const raw = window.localStorage.getItem(LAST_PARTS_KEY)
    if (!raw) return
    const last = JSON.parse(raw)
    if (last.link_usage) form.link_usage = last.link_usage
    const idx = availablePartOptions.value.findIndex((o) => o.part_category === last.part_category)
    if (idx >= 0) selectedPartIdx.value = idx
    if (last.part_category) form.part_category = last.part_category
    if (store.projectOpticScopeRestricted && (form.part_category === 'optic_fiber' || form.part_category === 'copper_module')) {
      form.src_optic_type = last.src_optic_type && store.isOpticModelAllowedInProject(last.src_optic_type) ? last.src_optic_type : (opticCandidates.value[0] || '')
      form.dst_optic_type = last.dst_optic_type && store.isOpticModelAllowedInProject(last.dst_optic_type) ? last.dst_optic_type : (opticCandidates.value[0] || '')
    } else {
      form.src_optic_type = last.src_optic_type || ''
      form.dst_optic_type = last.dst_optic_type || ''
    }
    if (isFiberRestricted.value) {
      form.fiber_type = last.fiber_type && store.isOpticalFiberAllowedInProject(last.fiber_type, form.src_optic_type)
        ? last.fiber_type
        : (cableCandidates.value[0] || '')
    } else if (last.fiber_type) {
      form.fiber_type = last.fiber_type
    }
    if (last.cable_length !== null && last.cable_length !== undefined) {
      cableLengthInput.value = String(last.cable_length)
    }
    message.success('已套用上次连线的部件、线缆与长度配置')
  } catch {
    // ignore malformed json
  }
}

function toggleSrcPort(p: DeviceInterface, rowIdx?: number, ev?: MouseEvent) {
  if (isPortDisabled(p, props.editLink?.id)) return
  if (props.editLink) {
    selectedSrcPortIds.value = [p.id]
    return
  }
  if (ev?.shiftKey && lastSrcIdx.value !== null && rowIdx !== undefined) {
    const lo = Math.min(lastSrcIdx.value, rowIdx)
    const hi = Math.max(lastSrcIdx.value, rowIdx)
    const slice = filteredSrcPorts.value
      .slice(lo, hi + 1)
      .filter((x) => !isPortDisabled(x, props.editLink?.id))
      .map((x) => x.id)
    const cur = new Set(selectedSrcPortIds.value)
    slice.forEach((id) => cur.add(id))
    const first = selectedSrcPortIds.value.length === 0
    selectedSrcPortIds.value = Array.from(cur)
    if (first && selectedSrcPortIds.value.length > 0) {
      selectedPartIdx.value = 0
      applyPartOption()
    }
    return
  }
  if (rowIdx !== undefined) lastSrcIdx.value = rowIdx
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

function toggleDstPort(p: DeviceInterface, rowIdx?: number, ev?: MouseEvent) {
  if (isPortDisabled(p, props.editLink?.id)) return
  if (props.editLink) {
    selectedDstPortIds.value = [p.id]
    return
  }
  if (ev?.shiftKey && lastDstIdx.value !== null && rowIdx !== undefined) {
    const lo = Math.min(lastDstIdx.value, rowIdx)
    const hi = Math.max(lastDstIdx.value, rowIdx)
    const slice = filteredDstPorts.value
      .slice(lo, hi + 1)
      .filter((x) => !isPortDisabled(x, props.editLink?.id))
      .map((x) => x.id)
    const cur = new Set(selectedDstPortIds.value)
    slice.forEach((id) => cur.add(id))
    selectedDstPortIds.value = Array.from(cur)
    return
  }
  if (rowIdx !== undefined) lastDstIdx.value = rowIdx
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
  const sequence = ++srcLoadSequence
  const session = linkSession.value
  const deviceId = srcDeviceId.value
  srcPorts.value = []
  if (!session || !ownsLinkSession(session) || !deviceId) return
  try {
    const rows = await api.listDeviceInterfaces(session.context.projectId, deviceId)
    if (ownsLinkSession(session) && sequence === srcLoadSequence && srcDeviceId.value === deviceId) srcPorts.value = rows
  } catch (error: any) {
    if (ownsLinkSession(session) && sequence === srcLoadSequence) message.error(error.message)
  }
}

async function loadDstInterfaces() {
  const sequence = ++dstLoadSequence
  const session = linkSession.value
  const deviceId = dstDeviceId.value
  dstPorts.value = []
  if (!session || !ownsLinkSession(session) || !deviceId) return
  try {
    const rows = await api.listDeviceInterfaces(session.context.projectId, deviceId)
    if (ownsLinkSession(session) && sequence === dstLoadSequence && dstDeviceId.value === deviceId) dstPorts.value = rows
  } catch (error: any) {
    if (ownsLinkSession(session) && sequence === dstLoadSequence) message.error(error.message)
  }
}

async function handleSwitchPortRate(p: DeviceInterface, rate: string) {
  const session = linkSession.value
  if (!session || !ownsLinkSession(session)) return
  const pid = session.context.projectId
  const runSwitch = async (confirmLinked: boolean) => {
    if (!ownsLinkSession(session)) return
    const res = await api.switchInterfaceRate(pid, p.id, rate, confirmLinked)
    if (!ownsLinkSession(session)) return
    p.port_rate = rate
    await store.reloadProjectAll(pid)
    if (!ownsLinkSession(session)) return
    message.success(`接口 ${p.port_name} 速率已切换为 ${rate}`)
    if (res?.warnings?.length) {
      message.warning(`速率变更提示：${res.warnings[0]}`)
    }
  }
  try {
    await runSwitch(false)
  } catch (e: any) {
    if (!ownsLinkSession(session)) return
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
            if (ownsLinkSession(session)) message.error(err2.message)
          }
        }
      })
      return
    }
    message.error(e.message)
  }
}

watch(
  [() => props.modelValue, () => props.editLink],
  async ([visible, editLink]) => {
    linkSession.value = null
    ++modalGeneration
    ++srcLoadSequence
    ++dstLoadSequence
    ++submitSequence
    saving.value = false
    if (!visible) return
    const context = store.captureProjectContext()
    const project = store.currentProject
    if (!context || !project) { closeLinkSession(); return }
    const session: LinkSession = { context, project, editLink: editLink || null, generation: modalGeneration }
    linkSession.value = session
    selectedSrcPortIds.value = []
    selectedDstPortIds.value = []
    srcPortKeyword.value = ''
    dstPortKeyword.value = ''

    if (props.editLink) {
      showPortSelectors.value = true
      const lnk = props.editLink
      srcDeviceId.value = lnk.src_device_id
      dstDeviceId.value = lnk.dst_device_id
      await Promise.all([loadSrcInterfaces(), loadDstInterfaces()])
      if (!ownsLinkSession(session) || srcDeviceId.value !== lnk.src_device_id || dstDeviceId.value !== lnk.dst_device_id) return
      selectedSrcPortIds.value = [lnk.src_interface_id]
      selectedDstPortIds.value = [lnk.dst_interface_id]
      form.part_category = lnk.part_category
      form.src_optic_type = lnk.src_optic_type
      form.dst_optic_type = lnk.dst_optic_type
      form.fiber_type = lnk.fiber_type
      form.link_group = lnk.link_group || null
      form.link_usage = lnk.link_usage
      form.remark = lnk.remark
      form.tags = [...(lnk.tags || [])]
      cableLengthInput.value =
        lnk.cable_length !== null && lnk.cable_length !== undefined ? String(lnk.cable_length) : ''
      const matchIdx = availablePartOptions.value.findIndex((o) => o.part_category === lnk.part_category)
      selectedPartIdx.value = matchIdx >= 0 ? matchIdx : 0
    } else {
      srcDeviceId.value = props.initialSrcDeviceId || store.devices[0]?.id || ''
      dstDeviceId.value = props.initialDstDeviceId || store.devices[1]?.id || store.devices[0]?.id || ''
      const initialSrc = srcDeviceId.value
      const initialDst = dstDeviceId.value
      await Promise.all([loadSrcInterfaces(), loadDstInterfaces()])
      if (!ownsLinkSession(session) || srcDeviceId.value !== initialSrc || dstDeviceId.value !== initialDst) return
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
      form.link_group = null
      form.remark = ''
      form.tags = []
      cableLengthInput.value = ''
      selectedPartIdx.value = 0
      applyPartOption()
    }
  },
  { immediate: true, flush: 'sync' }
)

watch(
  [() => store.projectEpoch, () => store.currentProject?.id, () => store.loadingProject],
  () => { const session = linkSession.value; if (session && !ownsLinkSession(session)) closeLinkSession() },
  { flush: 'sync' }
)

function linkFormSignature(): string {
  return JSON.stringify([srcDeviceId.value, dstDeviceId.value, selectedSrcPortIds.value, selectedDstPortIds.value,
    form, cableLengthInput.value, crossOrderPair.value])
}
let formRevision = 0
watch(linkFormSignature, () => { ++formRevision }, { flush: 'sync' })

async function submitLinks() {
  const session = linkSession.value
  if (!session || !ownsLinkSession(session) || saving.value) return
  if (selectedSrcPortIds.value.length === 0 || selectedDstPortIds.value.length === 0) {
    message.warning('请在左右两侧选择源端口与目的端口')
    return
  }
  if (selectedSrcPortIds.value.length !== selectedDstPortIds.value.length) {
    message.warning(
      `源端口已选 ${selectedSrcPortIds.value.length} 个，目的端口已选 ${selectedDstPortIds.value.length} 个，两侧数量须一致以便一对一配对连线`
    )
    return
  }

  if (!form.part_category) {
    message.warning('请选择部件类别（根据端口封装自动推荐）')
    return
  }
  if (isFiberRestricted.value) {
    if (!form.src_optic_type || !store.isOpticModelAllowedInProject(form.src_optic_type)) {
      message.warning('源端光模块未在当前项目允许范围内，请重新选择或前往「项目设置 → 设备与光模块」启用')
      return
    }
    if (!form.dst_optic_type || !store.isOpticModelAllowedInProject(form.dst_optic_type)) {
      message.warning('目的端光模块未在当前项目允许范围内，请重新选择或前往「项目设置 → 设备与光模块」启用')
      return
    }
    if (!form.fiber_type || !store.isOpticalFiberAllowedInProject(form.fiber_type, form.src_optic_type)) {
      message.warning('所选光纤类型与当前项目允许的光模块不匹配，请重新选择')
      return
    }
  } else if (store.projectOpticScopeRestricted && form.part_category === 'copper_module') {
    if (form.src_optic_type && !store.isOpticModelAllowedInProject(form.src_optic_type)) {
      message.warning('源端模块未在当前项目允许范围内，请重新选择')
      return
    }
    if (form.dst_optic_type && !store.isOpticModelAllowedInProject(form.dst_optic_type)) {
      message.warning('目的端模块未在当前项目允许范围内，请重新选择')
      return
    }
  }
  if (!form.fiber_type) {
    message.warning(`请选择当前部件类别对应的${form.part_category === 'rj45_cable' || form.part_category === 'console_cable' ? '线缆' : '光纤/线缆'}类型`)
    return
  }

  if (pairRateDiagnostic.value.errors.length > 0) {
    message.error(pairRateDiagnostic.value.errors[0])
    return
  }

  let parsedLength: number | null = null
  if (cableLengthInput.value.trim() !== '') {
    const n = Number(cableLengthInput.value.trim())
    if (Number.isNaN(n) || n <= 0) {
      message.warning('线缆长度请输入大于 0 的数字（留空则暂不设置）')
      return
    }
    parsedLength = n
  }

  const destinationIds = crossOrderPair.value ? [...selectedDstPortIds.value].reverse() : [...selectedDstPortIds.value]
  const batch = selectedSrcPortIds.value.map((srcId, index) => ({
    src_device_id: srcDeviceId.value,
    src_interface_id: srcId,
    dst_device_id: dstDeviceId.value,
    dst_interface_id: destinationIds[index],
    part_category: form.part_category,
    src_optic_type: needsStandaloneOptic.value ? form.src_optic_type : '',
    dst_optic_type: needsStandaloneOptic.value ? form.dst_optic_type : '',
    fiber_type: form.fiber_type,
    cable_length: parsedLength,
    link_group: form.link_group || '',
    link_usage: form.link_usage,
    remark: form.remark,
    tags: [...form.tags]
  }))
  const request: LinkSubmission = {
    session, sequence: ++submitSequence, revision: formRevision, signature: linkFormSignature(),
    linkId: session.editLink?.id || null, batch, parsedLength,
    parts: { part_category: form.part_category, src_optic_type: form.src_optic_type,
      dst_optic_type: form.dst_optic_type, fiber_type: form.fiber_type, link_usage: form.link_usage }
  }
  await executeSubmitLinks(request, false)
}

type LinkSubmission = {
  session: LinkSession; sequence: number; revision: number; signature: string; linkId: string | null
  batch: Parameters<typeof api.createLinks>[1]
  parsedLength: number | null
  parts: Pick<typeof form, 'part_category' | 'src_optic_type' | 'dst_optic_type' | 'fiber_type' | 'link_usage'>
}

function ownsSubmission(request: LinkSubmission): boolean {
  return ownsLinkSession(request.session) && request.sequence === submitSequence &&
    request.revision === formRevision && request.signature === linkFormSignature()
}

async function executeSubmitLinks(request: LinkSubmission, forceOverride: boolean) {
  if (!ownsSubmission(request)) return
  saving.value = true
  try {
    if (request.linkId) {
      await api.updateLink(request.session.context.projectId, request.linkId, { ...request.batch[0], force_override: forceOverride })
    } else {
      await api.createLinks(request.session.context.projectId, request.batch.map((item) => ({ ...item, force_override: forceOverride })))
    }
    if (!ownsSubmission(request)) return
    if (!request.linkId) saveLastLinkParts(request.parsedLength, request.parts)
    await store.reloadByScopes(request.session.context.projectId, ['devices', 'links', 'bom', 'health'])
    if (!ownsSubmission(request)) return
    message.success(request.linkId ? '物理连线已更新' : `成功创建 ${request.batch.length} 条物理连线`)
    emit('saved')
    closeLinkSession()
  } catch (e: any) {
    if (!ownsSubmission(request)) return
    const errText = e?.message || '保存连线失败'
    if (errText.includes('未在当前项目允许') || errText.includes('受项目选型限制')) {
      message.error(errText)
    } else if (!forceOverride && (errText.includes('介质/模块校验') || errText.includes('互通组') || errText.includes('BiDi'))) {
      let consumed = false
      dialog.warning({
        title: '介质与模块一致性校验不通过',
        content: `${errText}\n\n若现场确有特殊转接/衰耗方案，可选择「人工确认并强制保存」；系统会记录绑定当前连线配置与校验错误的结构化确认证据。`,
        positiveText: '人工确认并强制保存',
        negativeText: '返回修改',
        onPositiveClick: () => {
          if (consumed || !ownsSubmission(request)) return
          consumed = true
          return executeSubmitLinks(request, true)
        }
      })
    } else {
      message.error(errText)
    }
  } finally {
    if (linkSession.value === request.session && request.sequence === submitSequence) saving.value = false
  }
}
</script>

<style scoped>
.port-range-bar {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-bottom: 6px;
}

.trunk-assistant-strip {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 10px;
  padding: 8px 12px;
  background: #f8fafc;
  border: 1px dashed #cbd5e1;
  border-radius: 8px;
  font-size: 12px;
}

.ta-left {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.ta-title {
  font-weight: 700;
  color: #1e3a8a;
}

.preselected-endpoints {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 14px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 10px;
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
  padding: 2px 7px;
  border-radius: 5px;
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

.pre-arrow {
  color: #64748b;
}

.endpoint-box {
  border: 1px solid #e2e8f0;
  border-radius: 10px;
  padding: 12px;
  background: #f8fafc;
}

.ep-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
}

.ep-loc {
  font-size: 12px;
  color: #64748b;
  margin-top: 5px;
}

.port-list {
  height: 260px;
  overflow-y: auto;
  background: #ffffff;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  padding: 4px;
}

.port-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 5px 8px;
  border-radius: 6px;
  cursor: pointer;
  font-size: 12.5px;
  transition: background 0.12s;
}

.port-item:hover:not(.disabled) {
  background: #eff6ff;
}

.port-item.selected {
  background: #dbeafe;
  font-weight: 600;
}

.port-item.disabled {
  opacity: 0.5;
  cursor: not-allowed;
  background: #f8fafc;
}

.port-main {
  display: flex;
  align-items: center;
  gap: 8px;
}

.rate-switch-btn {
  font-size: 11px;
  color: #2563eb;
  cursor: pointer;
  padding: 1px 5px;
  border-radius: 4px;
}

.rate-switch-btn:hover {
  background: #eff6ff;
}

.occ-badge {
  font-size: 11px;
  color: #dc2626;
}

.space-preview-strip {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-top: 12px;
  padding: 9px 14px;
  background: #f1f5f9;
  border-radius: 8px;
  font-size: 12.5px;
  flex-wrap: wrap;
  gap: 8px;
}

.space-left {
  display: flex;
  align-items: center;
  gap: 8px;
}

.space-meta {
  color: #475569;
  margin-left: 6px;
}

.rate-warn {
  color: #b45309;
  font-size: 12px;
  font-weight: 600;
}

.pair-count {
  font-size: 12.5px;
  color: #1d4ed8;
}

.diag-banner {
  margin-top: 8px;
  padding: 7px 12px;
  border-radius: 6px;
  font-size: 12px;
  line-height: 1.45;
}

.diag-banner.warn {
  background: #fffbeb;
  border: 1px solid #fde68a;
  color: #b45309;
}

.diag-banner.err {
  background: #fef2f2;
  border: 1px solid #fecaca;
  color: #dc2626;
  font-weight: 600;
}
</style>
