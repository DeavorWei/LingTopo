<template>
  <div class="ipam-panel">
    <div class="panel-bar">
      <div class="bar-left">
        <n-select v-model:value="filterVrf" size="small" clearable :options="vrfOptions" placeholder="全部 VRF" style="width: 140px" />
        <n-select v-model:value="filterType" size="small" clearable :options="typeOptions" placeholder="全部类型" style="width: 130px" />
        <n-input v-model:value="keyword" size="small" clearable placeholder="搜 CIDR / 名称 / IP..." style="width: 200px" />
      </div>
      <div class="bar-right">
        <n-button size="small" secondary :disabled="selectedMergeIds.length < 2" :loading="merging" @click="doMerge">合并选中 ({{ selectedMergeIds.length }})</n-button>
        <n-button type="primary" size="small" @click="openPrefixEdit(null)">+ 新建网段</n-button>
      </div>
    </div>

    <div class="ipam-split">
      <!-- Left: Hierarchical CIDR Tree Table -->
      <div class="split-left">
        <div class="pane-head">
          <span>网段层级树 ({{ flatRows.length }})</span>
        </div>
        <div class="prefix-list">
          <div v-if="flatRows.length === 0" class="empty-tip">暂无网段，请点击右上角「新建网段」或使用「从物理拓扑推导骨架」</div>
          <template v-for="row in flatRows" :key="row.key">
            <div
              v-if="row.kind === 'prefix'"
              class="pfx-row"
              :class="{ active: selectedPrefix?.id === row.prefix!.id }"
              :style="{ paddingLeft: `${10 + row.depth * 18}px` }"
              @click="selectPrefix(row.prefix!)"
            >
              <div class="pfx-main">
                <n-checkbox
                  v-if="row.prefix!.node_type !== 'container'"
                  size="small"
                  :checked="selectedMergeIds.includes(row.prefix!.id)"
                  @click.stop
                  @update:checked="(chk) => toggleMerge(row.prefix!.id, chk)"
                />
                <span class="vrf-dot" :style="{ background: row.prefix!.vrf_color || '#2563eb' }" :title="row.prefix!.vrf_name"></span>
                <code class="pfx-cidr">{{ row.prefix!.cidr }}</code>
                <n-tag size="tiny" :bordered="false" :type="typeTagType(row.prefix!.node_type)">{{ typeLabel(row.prefix!.node_type) }}</n-tag>
                <span v-if="row.prefix!.vlan_number" class="vlan-mini">V{{ row.prefix!.vlan_number }}</span>
                <span class="pfx-name">{{ row.prefix!.name }}</span>
              </div>
              <div class="pfx-right">
                <span class="util-text tabular-nums">{{ row.prefix!.allocated_count }}/{{ row.prefix!.usable_hosts }}</span>
                <div class="util-bar"><div class="util-fill" :style="{ width: `${Math.min(100, row.prefix!.utilization)}%` }"></div></div>
                <n-button size="tiny" quaternary @click.stop="openSplit(row.prefix!)">拆分</n-button>
                <n-button size="tiny" quaternary @click.stop="openPrefixEdit(row.prefix!)">编</n-button>
                <n-button size="tiny" quaternary type="error" @click.stop="removePrefix(row.prefix!)">删</n-button>
              </div>
            </div>
            <div
              v-else
              class="gap-row"
              :style="{ paddingLeft: `${26 + row.depth * 18}px` }"
            >
              <span class="gap-label">空闲块 <code class="mono">{{ row.gap!.cidr }}</code>（可容纳 {{ row.gap!.max_sub_24 > 0 ? `${row.gap!.max_sub_24} 个 /24` : `${row.gap!.size} 地址` }}）</span>
              <n-button size="tiny" text type="primary" @click="createFromGap(row.parent!, row.gap!.cidr)">+ 从此创建</n-button>
            </div>
          </template>
        </div>
      </div>

      <!-- Right: IP Details & 256-Cell IP Grid -->
      <div class="split-right">
        <div v-if="!selectedPrefix" class="empty-detail">在左侧选择一个网段查看 IP 明细与可视化分配点阵</div>
        <template v-else>
          <div class="detail-head">
            <div>
              <strong class="mono detail-cidr">{{ selectedPrefix.cidr }}</strong>
              <span class="detail-meta">{{ selectedPrefix.vrf_name || 'default' }} · {{ selectedPrefix.name || '未命名' }}{{ selectedPrefix.gateway_ip ? ` · GW ${selectedPrefix.gateway_ip}` : '' }}</span>
            </div>
            <div class="detail-actions">
              <n-radio-group v-model:value="detailMode" size="small">
                <n-radio-button value="grid">点阵图</n-radio-button>
                <n-radio-button value="table">明细表</n-radio-button>
              </n-radio-group>
              <n-button size="small" secondary :loading="allocating" @click="allocateNext('single')">+ 分配下个 IP</n-button>
              <n-button v-if="selectedPrefix.node_type === 'p2p_pool'" size="small" secondary :loading="allocating" @click="allocateNext('p2p_30')">+ 分配 /30</n-button>
              <n-button size="small" type="primary" @click="openIpEdit(null, '')">+ 手动录入 IP</n-button>
            </div>
          </div>

          <div class="detail-body">
            <IpGridMatrix
              v-if="detailMode === 'grid'"
              :prefix="selectedPrefix"
              :addresses="selectedPrefixIps"
              @allocate="(ip) => openIpEdit(null, ip)"
              @select="(rec) => openIpEdit(rec, rec.ip_addr)"
            />
            <n-data-table v-else :columns="ipCols" :data="selectedPrefixIps" size="small" :pagination="{ pageSize: 15 }" />
          </div>
        </template>
      </div>
    </div>

    <!-- Prefix Edit Modal -->
    <n-modal v-model:show="pfxModalVisible" preset="card" :title="pfxForm.id ? '编辑网段' : '新建网段'" style="width: 560px">
      <n-form label-placement="top" size="small">
        <n-grid :cols="2" :x-gap="12">
          <n-form-item-gi label="CIDR" required><n-input v-model:value="pfxForm.cidr" placeholder="如 10.10.100.0/24" /></n-form-item-gi>
          <n-form-item-gi label="所属 VRF"><n-select v-model:value="pfxForm.vrf_id" :options="vrfOptions" /></n-form-item-gi>
          <n-form-item-gi label="网段类型"><n-select v-model:value="pfxForm.node_type" :options="typeOptions" /></n-form-item-gi>
          <n-form-item-gi label="状态"><n-select v-model:value="pfxForm.status" :options="statusOptions" /></n-form-item-gi>
          <n-form-item-gi label="业务名称"><n-input v-model:value="pfxForm.name" placeholder="如 三楼办公网" /></n-form-item-gi>
          <n-form-item-gi label="关联 VLAN"><n-select v-model:value="pfxForm.vlan_id" clearable filterable :options="vlanOptions" /></n-form-item-gi>
          <n-form-item-gi label="默认网关 IP"><n-input v-model:value="pfxForm.gateway_ip" placeholder="如 10.10.100.1" /></n-form-item-gi>
          <n-form-item-gi label="网关模式"><n-select v-model:value="pfxForm.gateway_mode" :options="gwModeOptions" /></n-form-item-gi>
          <n-form-item-gi label="DHCP 模式"><n-select v-model:value="pfxForm.dhcp_mode" :options="dhcpModeOptions" /></n-form-item-gi>
          <n-form-item-gi label="DHCP 地址池/Relay"><n-input v-model:value="pfxForm.dhcp_range" placeholder="10.10.100.100-240" /></n-form-item-gi>
          <n-form-item-gi label="备注" :span="2"><n-input v-model:value="pfxForm.remark" /></n-form-item-gi>
        </n-grid>
      </n-form>
      <template #footer>
        <div class="modal-end">
          <n-button @click="pfxModalVisible = false">取消</n-button>
          <n-button type="primary" :loading="saving" @click="savePrefix">保存</n-button>
        </div>
      </template>
    </n-modal>

    <!-- IP Edit Modal -->
    <n-modal v-model:show="ipModalVisible" preset="card" :title="ipForm.id ? '编辑 IP 记录' : '分配 IP 地址'" style="width: 480px">
      <n-form label-placement="top" size="small">
        <n-grid :cols="2" :x-gap="12">
          <n-form-item-gi label="IP 地址" required><n-input v-model:value="ipForm.ip_addr" placeholder="如 10.10.100.10" /></n-form-item-gi>
          <n-form-item-gi label="掩码长度"><n-input-number v-model:value="ipForm.prefix_len" :min="1" :max="128" style="width: 100%" /></n-form-item-gi>
          <n-form-item-gi label="角色"><n-select v-model:value="ipForm.role" :options="ipRoleOptions" /></n-form-item-gi>
          <n-form-item-gi label="状态"><n-select v-model:value="ipForm.status" :options="ipStatusOptions" /></n-form-item-gi>
          <n-form-item-gi label="绑定设备" :span="2"><n-select v-model:value="ipForm.device_id" clearable filterable :options="deviceOptions" /></n-form-item-gi>
          <n-form-item-gi label="非拓扑对象说明" :span="2"><n-input v-model:value="ipForm.owner_label" placeholder="如 打印机 / DNS服务器" /></n-form-item-gi>
          <n-form-item-gi label="备注" :span="2"><n-input v-model:value="ipForm.remark" /></n-form-item-gi>
        </n-grid>
      </n-form>
      <template #footer>
        <div class="modal-end">
          <n-button v-if="ipForm.id" type="error" quaternary :loading="deletingIp" style="margin-right:auto" @click="deleteIp">删除</n-button>
          <n-button @click="ipModalVisible = false">取消</n-button>
          <n-button type="primary" :loading="saving" @click="saveIp">保存</n-button>
        </div>
      </template>
    </n-modal>

    <VlsmSplitModal
      v-model:show="splitVisible"
      :project-id="store.currentProject?.id || ''"
      :prefix="splitTarget"
      @done="() => store.refreshNetworkData()"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch, h } from 'vue'
import { NSelect, NInput, NInputNumber, NButton, NCheckbox, NTag, NRadioGroup, NRadioButton, NDataTable, NModal, NForm, NGrid, NFormItemGi, useMessage, useDialog } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import { networkApi } from '@/api/network'
import IpGridMatrix from './IpGridMatrix.vue'
import VlsmSplitModal from './VlsmSplitModal.vue'
import type { FreePrefixGap, ProjectIPAddress, ProjectIPPrefix } from '@/types/models'

const props = defineProps<{ focusPrefixId?: string; focusVrfId?: string }>()
const store = useWorkspaceStore()
const message = useMessage()
const dialog = useDialog()

const filterVrf = ref<string | null>(props.focusVrfId || null)
const filterType = ref<string | null>(null)
const keyword = ref('')
const selectedPrefixId = ref<string | null>(props.focusPrefixId || null)
const selectedMergeIds = ref<string[]>([])
const detailMode = ref<'grid' | 'table'>('grid')
const pfxModalVisible = ref(false)
const ipModalVisible = ref(false)
const splitVisible = ref(false)
const splitTarget = ref<ProjectIPPrefix | null>(null)
const saving = ref(false)
const merging = ref(false)
const allocating = ref(false)
const deletingIp = ref(false)
let projectSeq = 0

watch(() => store.currentProject?.id, () => {
  projectSeq++
  selectedPrefixId.value = null
  selectedMergeIds.value = []
  splitTarget.value = null
  splitVisible.value = false
  pfxModalVisible.value = false
  ipModalVisible.value = false
  filterVrf.value = null
}, { flush: 'sync' })

watch(() => props.focusPrefixId, (id) => { if (id) selectedPrefixId.value = id })
watch(() => props.focusVrfId, (id) => { if (id) filterVrf.value = id })

const vrfOptions = computed(() => store.vrfs.map((v) => ({ label: v.name, value: v.id })))
const vlanOptions = computed(() => store.vlans.map((v) => ({ label: `VLAN ${v.vlan_id} · ${v.name}`, value: v.id })))
const deviceOptions = computed(() => store.devices.filter((d) => d.category !== 'Accessory').map((d) => ({ label: d.hostname, value: d.id })))
const typeOptions = [
  { label: '容器聚合段', value: 'container' },
  { label: '业务子网', value: 'subnet' },
  { label: 'P2P互联池', value: 'p2p_pool' },
  { label: 'Loopback池', value: 'loopback_pool' },
  { label: '管理池', value: 'mgmt_pool' }
]
const statusOptions = [
  { label: '启用', value: 'active' },
  { label: '预留', value: 'reserved' },
  { label: '停用', value: 'deprecated' }
]
const gwModeOptions = [
  { label: '单网关', value: 'single' },
  { label: 'VRRP', value: 'vrrp' },
  { label: 'Anycast双活', value: 'anycast' },
  { label: '无网关', value: 'none' }
]
const dhcpModeOptions = [
  { label: '无', value: 'none' },
  { label: '本地池', value: 'local_pool' },
  { label: 'Relay 中继', value: 'relay' }
]
const ipRoleOptions = [
  { label: '接口/主机', value: 'host' },
  { label: '网关', value: 'gateway' },
  { label: 'VRRP VIP', value: 'vip_vrrp' },
  { label: 'Anycast网关', value: 'anycast_gw' },
  { label: 'Loopback', value: 'loopback' },
  { label: '设备管理', value: 'mgmt' },
  { label: 'P2P互联', value: 'p2p' },
  { label: '预留', value: 'reserved' }
]
const ipStatusOptions = [
  { label: '已用', value: 'active' },
  { label: '预留', value: 'reserved' },
  { label: 'DHCP', value: 'dhcp' },
  { label: '停用', value: 'deprecated' }
]

function typeLabel(t: string) {
  return ({ container: '容器', subnet: '子网', p2p_pool: 'P2P池', loopback_pool: 'Lo池', mgmt_pool: '管理池' } as Record<string, string>)[t] || t
}
function typeTagType(t: string): 'default' | 'info' | 'success' | 'warning' {
  if (t === 'container') return 'info'
  if (t === 'p2p_pool' || t === 'loopback_pool') return 'warning'
  if (t === 'mgmt_pool') return 'success'
  return 'default'
}

interface TreeRow {
  key: string
  kind: 'prefix' | 'gap'
  depth: number
  prefix?: ProjectIPPrefix
  parent?: ProjectIPPrefix
  gap?: FreePrefixGap
}

const ipsByPrefixId = computed(() => {
  const index = new Map<string, ProjectIPAddress[]>()
  for (const address of store.ipAddresses) {
    if (!address.prefix_id) continue
    const addresses = index.get(address.prefix_id) || []
    addresses.push(address)
    index.set(address.prefix_id, addresses)
  }
  return index
})

const flatRows = computed<TreeRow[]>(() => {
  const kw = keyword.value.trim().toLowerCase()
  const filtered = store.ipPrefixes.filter((p) => {
    if (filterVrf.value && p.vrf_id !== filterVrf.value) return false
    if (filterType.value && p.node_type !== filterType.value) return false
    if (kw && !p.cidr.toLowerCase().includes(kw) && !p.name.toLowerCase().includes(kw) && !(p.gateway_ip || '').includes(kw)) {
      const hitIp = ipsByPrefixId.value.get(p.id)?.some((a) => a.ip_addr.includes(kw))
      if (!hitIp) return false
    }
    return true
  })
  const byId = new Map(filtered.map((p) => [p.id, p]))
  const childrenMap = new Map<string, ProjectIPPrefix[]>()
  const roots: ProjectIPPrefix[] = []
  for (const p of filtered) {
    if (p.parent_id && byId.has(p.parent_id)) {
      const arr = childrenMap.get(p.parent_id) || []
      arr.push(p)
      childrenMap.set(p.parent_id, arr)
    } else {
      roots.push(p)
    }
  }
  const out: TreeRow[] = []
  const visit = (node: ProjectIPPrefix, depth: number) => {
    out.push({ key: node.id, kind: 'prefix', depth, prefix: node })
    const kids = childrenMap.get(node.id) || []
    for (const k of kids) visit(k, depth + 1)
    if (!kw && node.free_gaps?.length && node.free_gaps.length <= 8) {
      for (const g of node.free_gaps) {
        out.push({ key: `${node.id}-gap-${g.cidr}`, kind: 'gap', depth, parent: node, gap: g })
      }
    }
  }
  for (const r of roots) visit(r, 0)
  return out
})

const selectedPrefix = computed(() => store.ipPrefixes.find((p) => p.id === selectedPrefixId.value) || null)
const selectedPrefixIps = computed(() =>
  selectedPrefix.value ? ipsByPrefixId.value.get(selectedPrefix.value.id) || [] : []
)

const pfxForm = reactive({
  id: '', vrf_id: 'vrf_default', cidr: '', node_type: 'subnet', status: 'active',
  name: '', vlan_id: null as string | null, gateway_ip: '', gateway_mode: 'single',
  dhcp_mode: 'none', dhcp_range: '', remark: ''
})
const ipForm = reactive({
  id: '', vrf_id: 'vrf_default', prefix_id: null as string | null, ip_addr: '',
  prefix_len: 24, role: 'host', status: 'active', device_id: null as string | null,
  owner_label: '', remark: ''
})

const ipCols = [
  { title: 'IP 地址', key: 'ip_addr', width: 130 },
  { title: '掩码', key: 'prefix_len', width: 65, render: (r: ProjectIPAddress) => `/${r.prefix_len}` },
  { title: '角色', key: 'role', width: 90 },
  { title: '状态', key: 'status', width: 80 },
  { title: '归属设备', key: 'hostname', width: 130 },
  { title: '接口', key: 'l3_if_name', width: 120 },
  { title: '说明', key: 'owner_label' },
  {
    title: '操作', key: 'actions', width: 80,
    render: (r: ProjectIPAddress) => h(NButton, { size: 'tiny', quaternary: true, onClick: () => openIpEdit(r, r.ip_addr) }, { default: () => '编辑' })
  }
]

function selectPrefix(p: ProjectIPPrefix) {
  selectedPrefixId.value = p.id
  detailMode.value = p.prefix_len >= 24 && p.ip_version === 4 ? 'grid' : 'table'
}

function toggleMerge(id: string, checked: boolean) {
  if (checked) {
    if (!selectedMergeIds.value.includes(id)) selectedMergeIds.value.push(id)
  } else {
    selectedMergeIds.value = selectedMergeIds.value.filter((x) => x !== id)
  }
}

function openPrefixEdit(p: ProjectIPPrefix | null) {
  if (p) {
    Object.assign(pfxForm, {
      id: p.id, vrf_id: p.vrf_id, cidr: p.cidr, node_type: p.node_type, status: p.status,
      name: p.name, vlan_id: p.vlan_id, gateway_ip: p.gateway_ip, gateway_mode: p.gateway_mode,
      dhcp_mode: p.dhcp_mode, dhcp_range: p.dhcp_range, remark: p.remark
    })
  } else {
    Object.assign(pfxForm, {
      id: '', vrf_id: filterVrf.value || 'vrf_default', cidr: '', node_type: 'subnet', status: 'active',
      name: '', vlan_id: null, gateway_ip: '', gateway_mode: 'single', dhcp_mode: 'none', dhcp_range: '', remark: ''
    })
  }
  pfxModalVisible.value = true
}

function createFromGap(parent: ProjectIPPrefix, cidr: string) {
  Object.assign(pfxForm, {
    id: '', vrf_id: parent.vrf_id, cidr, node_type: 'subnet', status: 'active',
    name: '', vlan_id: null, gateway_ip: '', gateway_mode: 'single', dhcp_mode: 'none', dhcp_range: '', remark: ''
  })
  pfxModalVisible.value = true
}

async function savePrefix() {
  const pid = store.currentProject?.id
  if (!pid) return
  saving.value = true
  try {
    if (pfxForm.id) await networkApi.updatePrefix(pid, pfxForm.id, { ...pfxForm } as any)
    else await networkApi.createPrefix(pid, { ...pfxForm } as any)
    await store.refreshNetworkData(pid)
    pfxModalVisible.value = false
    message.success('网段已保存')
  } catch (e: any) {
    message.error(e?.message || '保存失败')
  } finally {
    saving.value = false
  }
}

function removePrefix(p: ProjectIPPrefix) {
  const pid = store.currentProject?.id
  if (!pid) return
  dialog.warning({
    title: '删除网段',
    content: `确定删除网段 ${p.cidr} 吗？`,
    positiveText: '删除',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        await networkApi.deletePrefix(pid, p.id)
        if (selectedPrefixId.value === p.id) selectedPrefixId.value = null
        await store.refreshNetworkData(pid)
        message.success('已删除')
      } catch (e: any) {
        message.error(e?.message || '删除失败')
      }
    }
  })
}

function openSplit(p: ProjectIPPrefix) {
  splitTarget.value = p
  splitVisible.value = true
}

async function doMerge() {
  const pid = store.currentProject?.id
  if (!pid || merging.value || selectedMergeIds.value.length < 2) return
  const seq = projectSeq
  merging.value = true
  try {
    const merged = await networkApi.mergePrefixes(pid, { prefix_ids: [...selectedMergeIds.value] })
    if (seq !== projectSeq || store.currentProject?.id !== pid) return
    selectedMergeIds.value = []
    selectedPrefixId.value = merged.id
    await store.refreshNetworkData(pid)
    if (seq !== projectSeq || store.currentProject?.id !== pid) return
    message.success(`已合并为 ${merged.cidr}`)
  } catch (e: any) {
    if (seq === projectSeq) message.error(e?.message || '合并失败')
  } finally {
    merging.value = false
  }
}

function openIpEdit(rec: ProjectIPAddress | null, presetIp: string) {
  if (!selectedPrefix.value) return
  if (rec) {
    Object.assign(ipForm, {
      id: rec.id, vrf_id: rec.vrf_id, prefix_id: rec.prefix_id, ip_addr: rec.ip_addr,
      prefix_len: rec.prefix_len, role: rec.role, status: rec.status, device_id: rec.device_id,
      owner_label: rec.owner_label, remark: rec.remark
    })
  } else {
    Object.assign(ipForm, {
      id: '', vrf_id: selectedPrefix.value.vrf_id, prefix_id: selectedPrefix.value.id, ip_addr: presetIp,
      prefix_len: selectedPrefix.value.prefix_len, role: selectedPrefix.value.node_type === 'mgmt_pool' ? 'mgmt' : 'host',
      status: 'active', device_id: null, owner_label: '', remark: ''
    })
  }
  ipModalVisible.value = true
}

async function saveIp() {
  const pid = store.currentProject?.id
  if (!pid) return
  saving.value = true
  try {
    if (ipForm.id) await networkApi.updateIP(pid, ipForm.id, { ...ipForm } as any)
    else await networkApi.createIP(pid, { ...ipForm } as any)
    await store.refreshNetworkData(pid)
    ipModalVisible.value = false
    message.success('IP 已保存')
  } catch (e: any) {
    message.error(e?.message || '保存失败')
  } finally {
    saving.value = false
  }
}

async function deleteIp() {
  const pid = store.currentProject?.id
  if (!pid || !ipForm.id || deletingIp.value || saving.value) return
  const seq = projectSeq
  const id = ipForm.id
  deletingIp.value = true
  try {
    await networkApi.deleteIP(pid, id)
    if (seq !== projectSeq || store.currentProject?.id !== pid) return
    await store.refreshNetworkData(pid)
    if (seq !== projectSeq || store.currentProject?.id !== pid) return
    if (ipForm.id === id) ipModalVisible.value = false
    message.success('已删除')
  } catch (e: any) {
    if (seq === projectSeq) message.error(e?.message || '删除失败')
  } finally {
    deletingIp.value = false
  }
}

async function allocateNext(mode: 'single' | 'p2p_30') {
  const pid = store.currentProject?.id
  if (!pid || !selectedPrefix.value || allocating.value) return
  const seq = projectSeq
  allocating.value = true
  try {
    const res = await networkApi.allocateNextIP(pid, { prefix_id: selectedPrefix.value.id, mode })
    if (seq !== projectSeq || store.currentProject?.id !== pid) return
    await store.refreshNetworkData(pid)
    if (seq !== projectSeq || store.currentProject?.id !== pid) return
    const ips = res.addresses.map((a) => a.ip_addr).join(' / ')
    message.success(`已分配: ${ips}`)
  } catch (e: any) {
    if (seq === projectSeq) message.error(e?.message || '自动分配失败')
  } finally {
    allocating.value = false
  }
}
</script>

<style scoped>
.ipam-panel { display: flex; flex-direction: column; gap: 10px; height: 100%; min-height: 0; }
.panel-bar { display: flex; justify-content: space-between; align-items: center; gap: 8px; flex-wrap: wrap; }
.bar-left, .bar-right { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.ipam-split { display: grid; grid-template-columns: minmax(420px, 1.15fr) minmax(360px, 1fr); gap: 12px; flex: 1; min-height: 460px; }
.split-left, .split-right { border: 1px solid rgba(148, 163, 184, 0.25); border-radius: 8px; background: var(--lt-surface, #fff); display: flex; flex-direction: column; overflow: hidden; }
.pane-head, .detail-head { padding: 10px 12px; border-bottom: 1px solid rgba(148, 163, 184, 0.2); display: flex; justify-content: space-between; align-items: center; gap: 8px; font-size: 12px; font-weight: 600; flex-wrap: wrap; }
.prefix-list { overflow: auto; flex: 1; }
.pfx-row { display: flex; justify-content: space-between; align-items: center; gap: 8px; padding: 7px 10px; border-bottom: 1px solid rgba(148, 163, 184, 0.14); cursor: pointer; font-size: 12px; }
.pfx-row:hover { background: rgba(37, 99, 235, 0.04); }
.pfx-row.active { background: rgba(37, 99, 235, 0.1); }
.pfx-main, .pfx-right { display: flex; align-items: center; gap: 6px; min-width: 0; }
.pfx-cidr { font-weight: 600; font-size: 12px; }
.pfx-name { color: #64748b; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; max-width: 140px; }
.vrf-dot { width: 7px; height: 7px; border-radius: 50%; flex-shrink: 0; }
.vlan-mini { font-size: 10px; padding: 1px 5px; border-radius: 4px; background: rgba(124, 58, 237, 0.12); color: #6d28d9; }
.util-text { font-size: 11px; color: #64748b; }
.util-bar { width: 42px; height: 5px; border-radius: 999px; background: rgba(148, 163, 184, 0.25); overflow: hidden; }
.util-fill { height: 100%; background: #2563eb; }
.gap-row { display: flex; justify-content: space-between; align-items: center; padding: 4px 10px; font-size: 11px; color: #059669; background: rgba(16, 185, 129, 0.05); border-bottom: 1px dashed rgba(16, 185, 129, 0.22); }
.empty-tip, .empty-detail { padding: 36px 20px; text-align: center; color: #94a3b8; font-size: 12px; }
.detail-cidr { font-size: 14px; margin-right: 8px; }
.detail-meta { font-size: 11px; color: #64748b; font-weight: 400; }
.detail-actions { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.detail-body { padding: 12px; overflow: auto; flex: 1; }
.modal-end { display: flex; justify-content: flex-end; gap: 8px; width: 100%; }
@media (max-width: 1100px) { .ipam-split { grid-template-columns: 1fr; } }
</style>
