<template>
  <div class="l2l3-hud-wrap" @mousedown.stop @click.stop>
    <div class="l2l3-mode-group">
      <button type="button" class="mode-btn" :class="{ active: state.viewMode === 'physical' }" title="物理连线视角 (Shift+1)" @click="setMode('physical')">L1 物理</button>
      <button type="button" class="mode-btn" :class="{ active: state.viewMode === 'l2_vlan' }" title="二层 VLAN 透视视角 (Shift+2)" @click="setMode('l2_vlan')">L2 VLAN</button>
      <button type="button" class="mode-btn" :class="{ active: state.viewMode === 'l3_ip' }" title="三层 IP 与 VRF 视角 (Shift+3)" @click="setMode('l3_ip')">L3 IP/VRF</button>
    </div>

    <template v-if="state.viewMode === 'l2_vlan'">
      <n-select
        v-model:value="state.focusVlanId"
        size="tiny"
        clearable
        filterable
        :options="vlanOptions"
        placeholder="全景 / 选 VLAN 透视"
        style="width: 170px"
        @update:value="onVlanChange"
      />
      <span v-if="vlanTrace" class="trace-chip" :class="vlanTrace.fault_links.length > 0 || vlanTrace.island_count > 1 ? 'warn' : 'ok'">
        {{ vlanTrace.carrying_links.length }}通 · {{ vlanTrace.fault_links.length }}断层 · {{ vlanTrace.island_count }}域
      </span>
      <n-checkbox v-if="vlanTrace" v-model:checked="state.l2OnlyRelated" size="small" @update:checked="emitOverlay">仅看相关</n-checkbox>
    </template>

    <template v-if="state.viewMode === 'l3_ip'">
      <n-select
        v-model:value="state.focusVrfId"
        size="tiny"
        clearable
        filterable
        :options="vrfOptions"
        placeholder="全部 VRF"
        style="width: 130px"
        @update:value="emitOverlay"
      />
      <button type="button" class="mini-toggle" @click="toggleIpMode">
        {{ state.l3IpLabelMode === 'full' ? '完整 IP' : '简写 .x' }}
      </button>
      <n-checkbox v-model:checked="state.l3HidePureL2" size="small" @update:checked="emitOverlay">隐纯二层</n-checkbox>
      <n-select
        :value="null"
        size="tiny"
        filterable
        :options="pinSubnetOptions"
        placeholder="贴子网气泡..."
        style="width: 135px"
        @update:value="onPinSubnet"
      />
      <button v-if="state.pinnedSubnets.length" type="button" class="mini-toggle clear" @click="clearPins">清气泡 ({{ state.pinnedSubnets.length }})</button>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, watch } from 'vue'
import { NSelect, NCheckbox, useMessage } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import { networkApi } from '@/api/network'
import type { CanvasL2L3Prefs } from '@/utils/canvas_l2l3_overlay'
import type { CanvasViewMode, VLANTraceResult } from '@/types/models'

const props = defineProps<{
  state: CanvasL2L3Prefs
  vlanTrace: VLANTraceResult | null
}>()

const emit = defineEmits<{
  (e: 'update:vlanTrace', v: VLANTraceResult | null): void
  (e: 'change'): void
  (e: 'pin-subnet', prefixId: string): void
  (e: 'clear-pins'): void
}>()

const store = useWorkspaceStore()
const message = useMessage()
let vlanRequestSeq = 0
watch([() => store.currentProject?.id, () => props.state.viewMode], () => {
  vlanRequestSeq++
}, { flush: 'sync' })

const vlanOptions = computed(() =>
  store.vlans.map((v) => ({ label: `V${v.vlan_id} · ${v.display_name || v.name}`, value: v.id }))
)
const vrfOptions = computed(() =>
  store.vrfs.map((v) => ({ label: v.name, value: v.id }))
)
const pinSubnetOptions = computed(() =>
  store.ipPrefixes
    .filter((p) => p.node_type === 'subnet' && !props.state.pinnedSubnets.some((pin) => pin.prefixId === p.id))
    .map((p) => ({ label: `${p.cidr}${p.name ? ' · ' + p.name : ''}`, value: p.id }))
)

function emitOverlay() {
  emit('change')
}

async function setMode(mode: CanvasViewMode) {
  props.state.viewMode = mode
  if (mode === 'l2_vlan' && props.state.focusVlanId) {
    await onVlanChange(props.state.focusVlanId)
    return
  }
  emit('change')
}

async function onVlanChange(vlanRefId: string | null) {
  const seq = ++vlanRequestSeq
  const pid = store.currentProject?.id
  const isCurrent = () => seq === vlanRequestSeq && store.currentProject?.id === pid &&
    props.state.viewMode === 'l2_vlan' && props.state.focusVlanId === (vlanRefId || '')
  props.state.focusVlanId = vlanRefId || ''
  if (!vlanRefId) {
    emit('update:vlanTrace', null)
    emit('change')
    return
  }
  if (!pid || props.state.viewMode !== 'l2_vlan') return
  emit('update:vlanTrace', null)
  try {
    const tr = await networkApi.traceVLAN(pid, vlanRefId)
    if (!isCurrent()) return
    emit('update:vlanTrace', tr)
    emit('change')
  } catch (e: any) {
    if (isCurrent()) message.error(e?.message || 'VLAN 路径追踪失败')
  }
}

function toggleIpMode() {
  props.state.l3IpLabelMode = props.state.l3IpLabelMode === 'full' ? 'short' : 'full'
  emit('change')
}

function onPinSubnet(prefixId: string | null) {
  if (!prefixId) return
  emit('pin-subnet', prefixId)
}

function clearPins() {
  emit('clear-pins')
}

function onKey(ev: KeyboardEvent) {
  if (store.activeView !== 'topology') return
  if (document.querySelector('.n-modal-mask')) return
  if (!ev.shiftKey || ev.ctrlKey || ev.metaKey || ev.altKey) return
  const target = ev.target as HTMLElement | null
  const tag = target?.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target?.isContentEditable) return
  if (ev.key === '1' || ev.key === '!') void setMode('physical')
  else if (ev.key === '2' || ev.key === '@') void setMode('l2_vlan')
  else if (ev.key === '3' || ev.key === '#') void setMode('l3_ip')
}

watch(() => store.pendingIntent, async () => {
  const intent = store.pendingIntent
  if (!intent) return
  if (intent.canvasViewMode || intent.focusVrfId || intent.traceVlanId) {
    store.consumeViewIntent()
  }
  if (intent.canvasViewMode) {
    props.state.viewMode = intent.canvasViewMode
  }
  if (intent.focusVrfId) {
    props.state.viewMode = 'l3_ip'
    props.state.focusVrfId = intent.focusVrfId
  }
  if (intent.traceVlanId) {
    props.state.viewMode = 'l2_vlan'
    await onVlanChange(intent.traceVlanId)
  } else if (intent.canvasViewMode || intent.focusVrfId) {
    emit('change')
  }
}, { immediate: true })

onMounted(() => window.addEventListener('keydown', onKey))
onBeforeUnmount(() => {
  vlanRequestSeq++
  window.removeEventListener('keydown', onKey)
})
</script>

<style scoped>
.l2l3-hud-wrap {
  display: inline-flex; align-items: center; gap: 6px; padding: 3px 6px;
  border-radius: 8px; background: rgba(255, 255, 255, 0.92);
  border: 1px solid rgba(148, 163, 184, 0.35); box-shadow: 0 2px 8px rgba(15, 23, 42, 0.06);
  pointer-events: auto; flex-wrap: wrap;
}
.l2l3-mode-group { display: inline-flex; border-radius: 6px; background: rgba(148, 163, 184, 0.14); padding: 2px; gap: 2px; }
.mode-btn {
  border: none; background: transparent; color: #475569; font-size: 11px; font-weight: 600;
  padding: 2px 8px; border-radius: 4px; cursor: pointer; transition: all 0.12s ease;
}
.mode-btn.active { background: #2563eb; color: #fff; box-shadow: 0 1px 3px rgba(37, 99, 235, 0.3); }
.trace-chip { font-size: 11px; font-weight: 600; padding: 1px 6px; border-radius: 999px; }
.trace-chip.ok { background: rgba(16, 185, 129, 0.15); color: #065f46; }
.trace-chip.warn { background: rgba(239, 68, 68, 0.15); color: #991b1b; }
.mini-toggle {
  border: 1px solid rgba(148, 163, 184, 0.4); background: #fff; color: #334155;
  font-size: 11px; padding: 2px 7px; border-radius: 4px; cursor: pointer;
}
.mini-toggle.clear { color: #dc2626; border-color: rgba(220, 38, 38, 0.35); }
</style>
