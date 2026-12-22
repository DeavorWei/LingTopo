<template>
  <div class="ip-grid-wrap">
    <div v-if="!canRender" class="grid-hint">
      点阵视图支持 IPv4 /24 及更小子网（当前网段 {{ prefix.cidr }} 主机数超过 256，请先拆分或使用明细表）。
    </div>
    <template v-else>
      <div class="grid-legend">
        <span class="leg"><i class="dot free"></i>空闲</span>
        <span class="leg"><i class="dot host"></i>接口/主机</span>
        <span class="leg"><i class="dot gw"></i>网关/VIP</span>
        <span class="leg"><i class="dot mgmt"></i>设备管理</span>
        <span class="leg"><i class="dot reserved"></i>预留/DHCP</span>
        <span class="leg"><i class="dot edge"></i>网络/广播</span>
      </div>
      <div class="ip-grid" :style="{ gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` }">
        <button
          v-for="cell in cells"
          :key="cell.ip"
          type="button"
          class="ip-cell tabular-nums"
          :class="cell.cls"
          :title="cell.title"
          :disabled="cell.isEdge"
          @click="onCellClick(cell)"
        >
          .{{ cell.lastOctet }}
        </button>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { ProjectIPAddress, ProjectIPPrefix } from '@/types/models'

const props = defineProps<{
  prefix: ProjectIPPrefix
  addresses: ProjectIPAddress[]
}>()

const emit = defineEmits<{
  (e: 'allocate', ip: string): void
  (e: 'select', record: ProjectIPAddress): void
}>()

function ipToInt(ip: string): number {
  const parts = ip.split('.').map(Number)
  if (parts.length !== 4 || parts.some((n) => Number.isNaN(n) || n < 0 || n > 255)) return -1
  return (((parts[0]! << 24) | (parts[1]! << 16) | (parts[2]! << 8) | parts[3]!) >>> 0)
}

function intToIp(v: number): string {
  return [(v >>> 24) & 255, (v >>> 16) & 255, (v >>> 8) & 255, v & 255].join('.')
}

const canRender = computed(() => props.prefix.ip_version === 4 && props.prefix.prefix_len >= 24 && props.prefix.prefix_len <= 32)
const cols = computed(() => {
  const bits = 32 - props.prefix.prefix_len
  const total = 1 << bits
  if (total <= 8) return Math.max(total, 1)
  if (total <= 16) return 8
  return 16
})

interface GridCell {
  ip: string
  lastOctet: number
  cls: string
  title: string
  isEdge: boolean
  record?: ProjectIPAddress
}

const cells = computed<GridCell[]>(() => {
  if (!canRender.value) return []
  const [netStr] = props.prefix.cidr.split('/')
  const start = ipToInt(netStr || '')
  if (start < 0) return []
  const size = 1 << (32 - props.prefix.prefix_len)
  const end = start + size - 1
  const byIp = new Map<string, ProjectIPAddress>()
  for (const a of props.addresses) {
    if (a.status !== 'deprecated') byIp.set(a.ip_addr, a)
  }
  const out: GridCell[] = []
  for (let i = 0; i < size; i++) {
    const val = (start + i) >>> 0
    const ip = intToIp(val)
    const isEdge = props.prefix.prefix_len <= 30 && (val === start || val === end)
    const rec = byIp.get(ip)
    let cls = 'free'
    let title = `${ip} · 空闲（点击分配）`
    if (isEdge) {
      cls = 'edge'
      title = val === start ? `${ip} · 网络地址` : `${ip} · 广播地址`
    } else if (rec) {
      if (rec.role === 'gateway' || rec.role === 'vip_vrrp' || rec.role === 'anycast_gw') cls = 'gw'
      else if (rec.role === 'mgmt') cls = 'mgmt'
      else if (rec.status === 'reserved' || rec.status === 'dhcp' || rec.role === 'reserved') cls = 'reserved'
      else cls = 'host'
      const who = [rec.hostname, rec.l3_if_name, rec.owner_label].filter(Boolean).join(' · ')
      title = `${ip}/${rec.prefix_len} · ${rec.role}${who ? ' · ' + who : ''}`
    } else if (props.prefix.gateway_ip && ip === props.prefix.gateway_ip) {
      cls = 'gw'
      title = `${ip} · 规划默认网关`
    }
    out.push({ ip, lastOctet: val & 255, cls, title, isEdge, record: rec })
  }
  return out
})

function onCellClick(cell: GridCell) {
  if (cell.isEdge) return
  if (cell.record) emit('select', cell.record)
  else emit('allocate', cell.ip)
}
</script>

<style scoped>
.ip-grid-wrap { display: flex; flex-direction: column; gap: 10px; }
.grid-hint { padding: 18px; border-radius: 8px; background: rgba(148, 163, 184, 0.12); color: var(--lt-text-secondary, #64748b); font-size: 12px; text-align: center; }
.grid-legend { display: flex; flex-wrap: wrap; gap: 12px; font-size: 11px; color: var(--lt-text-secondary, #64748b); }
.leg { display: inline-flex; align-items: center; gap: 5px; }
.dot { width: 10px; height: 10px; border-radius: 3px; display: inline-block; }
.dot.free { background: #dcfce7; border: 1px solid #86efac; }
.dot.host { background: #dbeafe; border: 1px solid #60a5fa; }
.dot.gw { background: #ede9fe; border: 1px solid #a78bfa; }
.dot.mgmt { background: #ffedd5; border: 1px solid #fb923c; }
.dot.reserved { background: #e2e8f0; border: 1px solid #94a3b8; }
.dot.edge { background: #f1f5f9; border: 1px dashed #cbd5e1; }
.ip-grid { display: grid; gap: 4px; }
.ip-cell {
  border: 1px solid transparent; border-radius: 4px; padding: 4px 2px; font-size: 11px;
  cursor: pointer; transition: transform 0.1s ease, box-shadow 0.1s ease; font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
}
.ip-cell:hover:not(:disabled) { transform: translateY(-1px); box-shadow: 0 2px 6px rgba(15, 23, 42, 0.12); }
.ip-cell.free { background: #dcfce7; color: #166534; border-color: #86efac; }
.ip-cell.host { background: #dbeafe; color: #1e40af; border-color: #60a5fa; }
.ip-cell.gw { background: #ede9fe; color: #5b21b6; border-color: #a78bfa; font-weight: 600; }
.ip-cell.mgmt { background: #ffedd5; color: #9a3412; border-color: #fb923c; }
.ip-cell.reserved { background: #e2e8f0; color: #334155; border-color: #94a3b8; }
.ip-cell.edge { background: #f1f5f9; color: #94a3b8; border-style: dashed; border-color: #cbd5e1; cursor: not-allowed; }
</style>
