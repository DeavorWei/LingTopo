<template>
  <n-modal
    :show="modelValue"
    :mask-closable="true"
    transform-origin="center"
    @update:show="$emit('update:modelValue', $event)"
  >
    <div class="cmd-palette-card" @keydown.stop="onKeyDown">
      <div class="cmd-search-bar">
        <Search :size="16" class="cmd-search-ico" />
        <input
          ref="inputRef"
          v-model="query"
          class="cmd-input"
          placeholder="全局速跳：输入主机名、管理 IP、SN、型号、机柜或端口号..."
        />
        <span class="cmd-esc-hint">Esc</span>
      </div>

      <div v-if="results.length === 0" class="cmd-empty">
        未找到匹配「{{ query }}」的设备、机柜或连线
      </div>
      <div v-else class="cmd-list">
        <div
          v-for="(item, idx) in results"
          :key="item.key"
          class="cmd-item"
          :class="{ active: idx === activeIdx }"
          @mouseenter="activeIdx = idx"
          @click="executeItem(item)"
        >
          <span class="cmd-kind-pill" :class="item.kind">{{ item.kindLabel }}</span>
          <div class="cmd-main">
            <div class="cmd-title">{{ item.title }}</div>
            <div class="cmd-sub">{{ item.subtitle }}</div>
          </div>
          <span class="cmd-action-hint">{{ item.actionHint }}</span>
        </div>
      </div>

      <div class="cmd-footer">
        <span>↑↓ 选择</span>
        <span>Enter 确认跳转</span>
        <span>最多展示前 30 条命中结果</span>
      </div>
    </div>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, computed, watch, nextTick } from 'vue'
import { NModal } from 'naive-ui'
import { Search } from 'lucide-vue-next'
import { useWorkspaceStore, type WorkspaceViewKey } from '@/stores/workspace'
import type { ProjectCabinet, ProjectDevice, ProjectLink } from '@/types/models'

interface PaletteItem {
  key: string
  kind: 'device' | 'rack' | 'link' | 'view'
  kindLabel: string
  title: string
  subtitle: string
  actionHint: string
  device?: ProjectDevice
  rack?: ProjectCabinet
  link?: ProjectLink
  view?: WorkspaceViewKey
}

const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'navigate', view: WorkspaceViewKey, payload?: any): void
}>()

const store = useWorkspaceStore()
const inputRef = ref<HTMLInputElement | null>(null)
const query = ref('')
const activeIdx = ref(0)

watch(
  () => props.modelValue,
  async (open) => {
    if (!open) return
    query.value = ''
    activeIdx.value = 0
    await nextTick()
    inputRef.value?.focus()
  },
  { immediate: true }
)

const viewShortcuts: { view: WorkspaceViewKey; title: string; subtitle: string }[] = [
  { view: 'topology', title: '切换视图：1. 拓扑画布', subtitle: 'Alt+1 · 物理拓扑编排与预览' },
  { view: 'devices', title: '切换视图：2. 设备管理台账', subtitle: 'Alt+2 · 全视口设备清单、筛选与六大批量操作' },
  { view: 'links', title: '切换视图：3. 连线与端口', subtitle: 'Alt+3 · 物理端口连线矩阵与带外覆盖' },
  { view: 'network', title: '打开视图：4. 网络规划', subtitle: 'Alt+4 · VLAN、IPAM 与二三层网络规划' },
  { view: 'racks', title: '打开视图：5. 机柜排布', subtitle: 'Alt+5 · 机柜 U 位立面布置' },
  { view: 'bom', title: '打开视图：6. 物料 BOM', subtitle: 'Alt+6 · 光模块、线缆与采购统计' },
  { view: 'export', title: '打开视图：7. 交付与出图中心', subtitle: 'Alt+7 · 一键交付包、LLD 台账、拓扑/机柜出图与历史归档' },
  { view: 'settings', title: '打开视图：8. 项目设置', subtitle: 'Alt+8 · 区域机房、默认机柜与自检规则' }
]

const results = computed<PaletteItem[]>(() => {
  const kw = query.value.trim().toLowerCase()
  const out: PaletteItem[] = []

  if (!kw) {
    for (const vs of viewShortcuts) {
      out.push({
        key: `view_${vs.view}`,
        kind: 'view',
        kindLabel: '视图',
        title: vs.title,
        subtitle: vs.subtitle,
        actionHint: '切换',
        view: vs.view
      })
    }
    for (const d of store.devices.slice(0, 12)) {
      out.push({
        key: `dev_${d.id}`,
        kind: 'device',
        kindLabel: d.category,
        title: d.hostname,
        subtitle: `${d.model} · ${d.mgmt_ip || '未配IP'} · ${d.room || '未设机房'}${d.cabinet ? `/${d.cabinet}` : ''}`,
        actionHint: '打开详情',
        device: d
      })
    }
    return out.slice(0, 30)
  }

  for (const d of store.devices) {
    const hay = `${d.hostname} ${d.mgmt_ip} ${d.serial_no} ${d.model} ${d.room} ${d.cabinet} ${d.role} ${d.tier}`.toLowerCase()
    if (hay.includes(kw)) {
      out.push({
        key: `dev_${d.id}`,
        kind: 'device',
        kindLabel: '设备',
        title: `${d.hostname} (${d.model})`,
        subtitle: `IP: ${d.mgmt_ip || '-'} | 位置: ${d.room || '-'}/${d.cabinet || '-'} ${d.u_range_text || ''}`,
        actionHint: '编辑详情',
        device: d
      })
    }
    if (out.length >= 30) return out
  }

  for (const rk of store.racks) {
    const hay = `${rk.region} ${rk.room} ${rk.cabinet} ${rk.remark}`.toLowerCase()
    if (hay.includes(kw)) {
      out.push({
        key: `rack_${rk.id}`,
        kind: 'rack',
        kindLabel: '机柜',
        title: `${rk.room} / ${rk.cabinet} (${rk.total_u}U)`,
        subtitle: `区域: ${rk.region} · 已装 ${rk.device_count} 台 (${rk.used_u}U)`,
        actionHint: '机柜视图',
        rack: rk
      })
    }
    if (out.length >= 30) return out
  }

  for (const lnk of store.links) {
    const hay = `${lnk.src_hostname} ${lnk.src_port_name} ${lnk.dst_hostname} ${lnk.dst_port_name} ${lnk.fiber_type} ${lnk.link_group}`.toLowerCase()
    if (hay.includes(kw)) {
      out.push({
        key: `lnk_${lnk.id}`,
        kind: 'link',
        kindLabel: '连线',
        title: `${lnk.src_hostname}:${lnk.src_port_name} ↔ ${lnk.dst_hostname}:${lnk.dst_port_name}`,
        subtitle: `${lnk.link_usage} · ${lnk.fiber_type || '未填线缆'} · ${lnk.cable_length !== null ? `${lnk.cable_length}m` : '未填长'}`,
        actionHint: '定位连线',
        link: lnk
      })
    }
    if (out.length >= 30) return out
  }

  for (const vs of viewShortcuts) {
    if (vs.title.toLowerCase().includes(kw) || vs.subtitle.toLowerCase().includes(kw)) {
      out.push({
        key: `view_${vs.view}`,
        kind: 'view',
        kindLabel: '视图',
        title: vs.title,
        subtitle: vs.subtitle,
        actionHint: '切换',
        view: vs.view
      })
    }
    if (out.length >= 30) break
  }

  return out
})

watch(results, (list) => {
  if (activeIdx.value >= list.length) activeIdx.value = 0
})

function onKeyDown(ev: KeyboardEvent) {
  if (ev.key === 'ArrowDown') {
    ev.preventDefault()
    if (results.value.length > 0) activeIdx.value = (activeIdx.value + 1) % results.value.length
  } else if (ev.key === 'ArrowUp') {
    ev.preventDefault()
    if (results.value.length > 0) activeIdx.value = (activeIdx.value - 1 + results.value.length) % results.value.length
  } else if (ev.key === 'Enter') {
    ev.preventDefault()
    const item = results.value[activeIdx.value]
    if (item) void executeItem(item)
  } else if (ev.key === 'Escape') {
    ev.preventDefault()
    emit('update:modelValue', false)
  }
}

async function executeItem(item: PaletteItem) {
  emit('update:modelValue', false)
  if (item.kind === 'device' && item.device) {
    const targetView = store.activeView === 'topology' && item.device.on_canvas ? 'topology' : 'devices'
    if (targetView !== store.activeView) {
      await store.navigateToView(targetView, {
        openInspectorDeviceId: item.device.id,
        inspectorTab: 'info',
        focusDeviceId: item.device.id
      })
    } else {
      await store.openInspector(item.device.id, 'info')
      if (targetView === 'topology') emit('navigate', 'topology', { focusDeviceId: item.device.id })
    }
    return
  }
  if (item.kind === 'rack' && item.rack) {
    emit('navigate', 'racks', { rackRoom: item.rack.room, highlightCabinetId: item.rack.id })
    return
  }
  if (item.kind === 'link' && item.link) {
    emit('navigate', 'links', { linkSubTab: 'links', openEditLinkId: item.link.id })
    return
  }
  if (item.kind === 'view' && item.view) {
    emit('navigate', item.view)
  }
}
</script>

<style scoped>
.cmd-palette-card {
  width: min(620px, 94vw);
  background: #ffffff;
  border-radius: 12px;
  border: 1px solid #cbd5e1;
  box-shadow: 0 22px 48px rgba(15, 23, 42, 0.28);
  overflow: hidden;
  display: flex;
  flex-direction: column;
}
.cmd-search-bar {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 12px 16px;
  border-bottom: 1px solid #e2e8f0;
}
.cmd-search-ico {
  color: #64748b;
  flex-shrink: 0;
}
.cmd-input {
  flex: 1;
  border: none;
  outline: none;
  font-size: 14px;
  color: #0f172a;
}
.cmd-esc-hint {
  font-size: 11px;
  color: #64748b;
  background: #f1f5f9;
  padding: 2px 6px;
  border-radius: 4px;
  border: 1px solid #cbd5e1;
}
.cmd-list {
  max-height: 360px;
  overflow-y: auto;
  padding: 6px;
}
.cmd-empty {
  padding: 32px 16px;
  text-align: center;
  color: #64748b;
  font-size: 13px;
}
.cmd-item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 10px;
  border-radius: 8px;
  cursor: pointer;
}
.cmd-item.active {
  background: #eff6ff;
}
.cmd-kind-pill {
  font-size: 11px;
  font-weight: 700;
  padding: 2px 7px;
  border-radius: 4px;
  background: #f1f5f9;
  color: #334155;
  flex-shrink: 0;
}
.cmd-kind-pill.device {
  background: #dbeafe;
  color: #1d4ed8;
}
.cmd-kind-pill.rack {
  background: #dcfce7;
  color: #15803d;
}
.cmd-kind-pill.link {
  background: #fef3c7;
  color: #b45309;
}
.cmd-main {
  flex: 1;
  min-width: 0;
}
.cmd-title {
  font-size: 13px;
  font-weight: 600;
  color: #0f172a;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.cmd-sub {
  font-size: 11.5px;
  color: #64748b;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.cmd-action-hint {
  font-size: 11px;
  color: #64748b;
  flex-shrink: 0;
}
.cmd-footer {
  padding: 6px 14px;
  background: #f8fafc;
  border-top: 1px solid #e2e8f0;
  display: flex;
  gap: 16px;
  font-size: 11px;
  color: #64748b;
}
</style>
