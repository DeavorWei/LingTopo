<template>
  <div class="if-gw-panel">
    <div class="panel-bar">
      <n-tabs v-model:value="subTab" type="segment" size="small" style="width: 480px">
        <n-tab-pane name="symmetry" tab="链路二三层核查" />
        <n-tab-pane name="l3if" tab="三层逻辑接口" />
        <n-tab-pane name="lags" tab="聚合组 (LAG)" />
        <n-tab-pane name="gateways" tab="网关高可用 (VRRP)" />
      </n-tabs>
      <div class="bar-right">
        <n-button v-if="subTab === 'lags'" size="small" secondary :loading="syncingLags" @click="syncLags">从链路同步聚合口</n-button>
        <n-button v-if="subTab === 'l3if'" size="small" secondary @click="openLoopback">批量生成 LoopBack0</n-button>
        <n-button v-if="subTab === 'l3if'" size="small" type="primary" @click="openL3If">+ 新增三层接口</n-button>
        <n-button v-if="subTab === 'gateways'" size="small" type="primary" @click="openGw">+ 新增网关冗余组</n-button>
      </div>
    </div>

    <n-data-table v-if="subTab === 'symmetry'" :columns="symCols" :data="symmetryRows" size="small" :bordered="true" :pagination="{ pageSize: 20 }" />
    <n-data-table v-else-if="subTab === 'l3if'" :columns="l3Cols" :data="store.l3Interfaces" size="small" :bordered="true" :pagination="{ pageSize: 20 }" />
    <n-data-table v-else-if="subTab === 'lags'" :columns="lagCols" :data="store.deviceLags" size="small" :bordered="true" :pagination="{ pageSize: 20 }" />
    <n-data-table v-else :columns="gwCols" :data="store.gatewayGroups" size="small" :bordered="true" :pagination="{ pageSize: 20 }" />

    <LinkL2L3QuickModal v-model:show="quickVisible" :link="quickLink" />

    <!-- Batch Loopback Modal -->
    <n-modal v-model:show="lbModalVisible" preset="card" title="批量生成 LoopBack0 (/32)" style="width: 480px">
      <n-form label-placement="top" size="small">
        <n-form-item label="Loopback 地址池"><n-select v-model:value="lbForm.prefix_id" :options="loPoolOptions" /></n-form-item>
        <n-form-item label="选择目标设备"><n-select v-model:value="lbForm.device_ids" multiple filterable :options="deviceOptions" /></n-form-item>
      </n-form>
      <template #footer>
        <div class="modal-end">
          <n-button @click="lbModalVisible = false">取消</n-button>
          <n-button type="primary" :loading="creatingLoopbacks" @click="doBatchLoopback">生成</n-button>
        </div>
      </template>
    </n-modal>

    <!-- L3 Interface Modal -->
    <n-modal v-model:show="l3ModalVisible" preset="card" title="新增三层逻辑接口" style="width: 500px">
      <n-form label-placement="top" size="small">
        <n-grid :cols="2" :x-gap="12">
          <n-form-item-gi label="所属设备"><n-select v-model:value="l3Form.device_id" filterable :options="deviceOptions" /></n-form-item-gi>
          <n-form-item-gi label="接口类型"><n-select v-model:value="l3Form.if_type" :options="ifTypeOptions" /></n-form-item-gi>
          <n-form-item-gi label="接口名称"><n-input v-model:value="l3Form.if_name" placeholder="Vlanif100 / LoopBack0" /></n-form-item-gi>
          <n-form-item-gi label="所属 VRF"><n-select v-model:value="l3Form.vrf_id" :options="vrfOptions" /></n-form-item-gi>
          <n-form-item-gi label="关联 VLAN"><n-select v-model:value="l3Form.vlan_ref_id" clearable filterable :options="vlanOptions" /></n-form-item-gi>
          <n-form-item-gi label="主 IP (选填)"><n-input v-model:value="l3Form.ip_addr" placeholder="10.10.100.1" /></n-form-item-gi>
        </n-grid>
      </n-form>
      <template #footer>
        <div class="modal-end">
          <n-button @click="l3ModalVisible = false">取消</n-button>
          <n-button type="primary" :loading="savingL3If" @click="saveL3If">保存</n-button>
        </div>
      </template>
    </n-modal>

    <!-- Gateway Group Modal -->
    <n-modal v-model:show="gwModalVisible" preset="card" title="新增网关冗余组 (VRRP / HSRP / Anycast)" style="width: 500px">
      <n-form label-placement="top" size="small">
        <n-grid :cols="2" :x-gap="12">
          <n-form-item-gi label="模式"><n-select v-model:value="gwForm.mode" :options="[{ label: 'VRRP', value: 'vrrp' }, { label: 'HSRP', value: 'hsrp' }, { label: 'M-LAG Anycast 双活', value: 'anycast' }]" /></n-form-item-gi>
          <n-form-item-gi label="VRID (1~255)"><n-input-number v-model:value="gwForm.vrid" :min="1" :max="255" clearable style="width: 100%" /></n-form-item-gi>
          <n-form-item-gi label="虚拟网关 VIP"><n-input v-model:value="gwForm.virtual_ip" placeholder="10.10.100.1" /></n-form-item-gi>
          <n-form-item-gi label="所属 VRF"><n-select v-model:value="gwForm.vrf_id" :options="vrfOptions" /></n-form-item-gi>
          <n-form-item-gi label="关联 VLAN" :span="2"><n-select v-model:value="gwForm.vlan_ref_id" clearable filterable :options="vlanOptions" /></n-form-item-gi>
        </n-grid>
      </n-form>
      <template #footer>
        <div class="modal-end">
          <n-button @click="gwModalVisible = false">取消</n-button>
          <n-button type="primary" :loading="savingGw" @click="saveGw">保存</n-button>
        </div>
      </template>
    </n-modal>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, h } from 'vue'
import { NTabs, NTabPane, NButton, NDataTable, NTag, NModal, NForm, NFormItem, NGrid, NFormItemGi, NInput, NInputNumber, NSelect, useMessage, useDialog } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import { networkApi } from '@/api/network'
import LinkL2L3QuickModal from './LinkL2L3QuickModal.vue'
import type { DeviceL3Interface, DeviceLAG, GatewayGroup, ProjectLink } from '@/types/models'

const store = useWorkspaceStore()
const message = useMessage()
const dialog = useDialog()
const syncingLags = ref(false)
const creatingLoopbacks = ref(false)
const savingL3If = ref(false)
const savingGw = ref(false)
const deletingL3If = ref(false)
const deletingGw = ref(false)

const subTab = ref<'symmetry' | 'l3if' | 'lags' | 'gateways'>('symmetry')
const quickVisible = ref(false)
const quickLink = ref<ProjectLink | null>(null)
const lbModalVisible = ref(false)
const l3ModalVisible = ref(false)
const gwModalVisible = ref(false)

const vrfOptions = computed(() => store.vrfs.map((v) => ({ label: v.name, value: v.id })))
const vlanOptions = computed(() => store.vlans.map((v) => ({ label: `VLAN ${v.vlan_id} · ${v.name}`, value: v.id })))
const deviceOptions = computed(() => store.devices.filter((d) => d.category !== 'Accessory').map((d) => ({ label: d.hostname, value: d.id })))
const loPoolOptions = computed(() => store.ipPrefixes.map((p) => ({ label: `${p.cidr} (${p.name || p.node_type})`, value: p.id })))
const ifTypeOptions = [
  { label: 'VLANIF (SVI)', value: 'vlanif' },
  { label: 'LoopBack', value: 'loopback' },
  { label: '三层物理口', value: 'routed_port' },
  { label: '三层聚合口', value: 'routed_lag' },
  { label: 'Dot1Q 子接口', value: 'sub_interface' },
  { label: 'MEth 管理口', value: 'mgmt' }
]

const lbForm = reactive({ prefix_id: null as string | null, device_ids: [] as string[] })
const l3Form = reactive({ device_id: null as string | null, if_type: 'vlanif', if_name: '', vrf_id: 'vrf_default', vlan_ref_id: null as string | null, ip_addr: '' })
const gwForm = reactive({ mode: 'vrrp' as 'vrrp' | 'hsrp' | 'anycast', vrid: 1 as number | null, virtual_ip: '', vrf_id: 'vrf_default', vlan_ref_id: null as string | null })

function openLoopback() {
  if (creatingLoopbacks.value) return
  Object.assign(lbForm, { prefix_id: null, device_ids: [] })
  lbModalVisible.value = true
}
function openL3If() {
  if (savingL3If.value) return
  Object.assign(l3Form, { device_id: null, if_type: 'vlanif', if_name: '', vrf_id: 'vrf_default', vlan_ref_id: null, ip_addr: '' })
  l3ModalVisible.value = true
}
function openGw() {
  if (savingGw.value) return
  Object.assign(gwForm, { mode: 'vrrp', vrid: 1, virtual_ip: '', vrf_id: 'vrf_default', vlan_ref_id: null })
  gwModalVisible.value = true
}

const cfgByTarget = computed(() => {
  const m = new Map<string, any>()
  for (const c of store.portL2L3Configs) m.set(`${c.target_type}::${c.target_id}`, c)
  return m
})
const lagByDevName = computed(() => {
  const m = new Map<string, string>()
  for (const g of store.deviceLags) m.set(`${g.device_id}::${g.lag_name.trim().toLowerCase()}`, g.id)
  return m
})

const symmetryRows = computed(() => store.links.map((l) => {
  const findCfg = (did: string, ifid: string, grp: string) => {
    if (grp?.trim()) {
      const lagId = lagByDevName.value.get(`${did}::${grp.trim().toLowerCase()}`)
      if (lagId && cfgByTarget.value.has(`lag::${lagId}`)) return cfgByTarget.value.get(`lag::${lagId}`)
    }
    return cfgByTarget.value.get(`interface::${ifid}`)
  }
  const sc = findCfg(l.src_device_id, l.src_interface_id, l.link_group)
  const dc = findCfg(l.dst_device_id, l.dst_interface_id, l.link_group)
  const fmt = (c: any) => !c ? '未配置' : c.port_mode === 'l2_trunk' ? `Trunk (${c.allowed_vlans_expr || '-'})` : c.port_mode === 'l2_access' ? `Access V${c.pvid_vlan_id || '-'}` : c.port_mode
  const sText = fmt(sc)
  const dText = fmt(dc)
  const mismatch = sc && dc && sc.port_mode !== dc.port_mode && !((sc.port_mode === 'l2_trunk' && dc.port_mode === 'l3_subif_parent') || (dc.port_mode === 'l2_trunk' && sc.port_mode === 'l3_subif_parent'))
  return { link: l, src: `${l.src_hostname}:${l.src_port_name}`, dst: `${l.dst_hostname}:${l.dst_port_name}`, grp: l.link_group, sText, dText, mismatch }
}))

const symCols = [
  { title: '源端', key: 'src', minWidth: 160 },
  { title: '源端模式', key: 'sText', width: 150 },
  { title: '目端模式', key: 'dText', width: 150 },
  { title: '目端', key: 'dst', minWidth: 160 },
  { title: '聚合组', key: 'grp', width: 110 },
  {
    title: '状态', key: 'status', width: 85,
    render: (r: any) => {
      const srcMissing = r.sText === '未配置'
      const dstMissing = r.dText === '未配置'
      const type = srcMissing && dstMissing ? 'default' : srcMissing || dstMissing ? 'warning' : r.mismatch ? 'error' : 'success'
      const text = srcMissing && dstMissing ? '未配置' : srcMissing || dstMissing ? '单端未配置' : r.mismatch ? '不匹配' : '正常'
      return h(NTag, { size: 'tiny', type, bordered: false }, { default: () => text })
    }
  },
  {
    title: '操作', key: 'actions', width: 110,
    render: (r: any) => h(NButton, { size: 'tiny', secondary: true, type: 'primary', onClick: () => { quickLink.value = r.link; quickVisible.value = true } }, { default: () => '快捷配置' })
  }
]

const l3Cols = [
  { title: '设备', key: 'hostname', width: 140 },
  { title: '接口名', key: 'if_name', width: 140 },
  { title: '类型', key: 'if_type', width: 110 },
  { title: 'VRF', key: 'vrf_name', width: 110 },
  { title: 'IP 地址', key: 'ips', render: (r: DeviceL3Interface) => (r.ip_addresses || []).map((a) => `${a.ip_addr}/${a.prefix_len}`).join(', ') || '-' },
  {
    title: '操作', key: 'actions', width: 70,
    render: (r: DeviceL3Interface) => h(NButton, { size: 'tiny', quaternary: true, type: 'error', onClick: () => delL3If(r.id) }, { default: () => '删' })
  }
]

const lagCols = [
  { title: '设备', key: 'hostname', width: 140 },
  { title: '聚合口', key: 'lag_name', width: 130 },
  { title: '模式', key: 'lag_mode', width: 110 },
  { title: '成员口', key: 'members', render: (r: DeviceLAG) => `${r.member_count} 口: ${(r.member_ports || []).join(', ')}` },
  { title: 'L2/L3策略', key: 'cfg', render: (r: DeviceLAG) => r.config ? `${r.config.port_mode} ${r.config.allowed_vlans_expr || ''}` : '未配置' }
]

const gwCols = [
  { title: '模式', key: 'mode', width: 90 },
  { title: 'VIP', key: 'virtual_ip', width: 130 },
  { title: 'VRID', key: 'vrid', width: 70 },
  { title: 'VRF', key: 'vrf_name', width: 100 },
  { title: '关联 VLAN', key: 'vlan_number', width: 100, render: (r: GatewayGroup) => r.vlan_number ? `VLAN ${r.vlan_number}` : '-' },
  { title: '成员数', key: 'members', render: (r: GatewayGroup) => `${r.members?.length || 0} 台` },
  {
    title: '操作', key: 'actions', width: 70,
    render: (r: GatewayGroup) => h(NButton, { size: 'tiny', quaternary: true, type: 'error', onClick: () => delGw(r.id) }, { default: () => '删' })
  }
]

async function syncLags() {
  const pid = store.currentProject?.id
  if (!pid || syncingLags.value) return
  syncingLags.value = true
  try {
    const res = await networkApi.syncLAGsFromLinks(pid)
    await store.refreshNetworkData(pid)
    message.success(`已同步新增 ${res.created} 个聚合口`)
  } catch (e: any) {
    message.error(e?.message || '同步失败')
  } finally {
    syncingLags.value = false
  }
}

async function doBatchLoopback() {
  const pid = store.currentProject?.id
  if (!pid || !lbForm.prefix_id || creatingLoopbacks.value) return
  creatingLoopbacks.value = true
  try {
    const res = await networkApi.batchCreateLoopbacks(pid, { prefix_id: lbForm.prefix_id, device_ids: lbForm.device_ids })
    await store.refreshNetworkData(pid)
    lbModalVisible.value = false
    message.success(`已生成 ${res.created} 个 LoopBack0`)
  } catch (e: any) {
    message.error(e?.message || '生成失败')
  } finally {
    creatingLoopbacks.value = false
  }
}

async function saveL3If() {
  const pid = store.currentProject?.id
  if (!pid || !l3Form.device_id || !l3Form.if_name || savingL3If.value) return
  savingL3If.value = true
  try {
    await networkApi.createL3Interface(pid, {
      device_id: l3Form.device_id,
      if_type: l3Form.if_type as any,
      if_name: l3Form.if_name,
      vrf_id: l3Form.vrf_id,
      vlan_ref_id: l3Form.vlan_ref_id,
      ip_addresses: l3Form.ip_addr.trim() ? [{ ip_addr: l3Form.ip_addr.trim() } as any] : []
    })
    await store.refreshNetworkData(pid)
    l3ModalVisible.value = false
    message.success('三层接口已创建')
  } catch (e: any) {
    message.error(e?.message || '创建失败')
  } finally {
    savingL3If.value = false
  }
}

function delL3If(id: string) {
  const pid = store.currentProject?.id
  if (!pid || deletingL3If.value) return
  dialog.warning({
    title: '删除三层接口', content: '确定删除该三层逻辑接口吗？', positiveText: '删除', negativeText: '取消',
    onPositiveClick: async () => {
      if (deletingL3If.value || store.currentProject?.id !== pid) return false
      deletingL3If.value = true
      try {
        await networkApi.deleteL3Interface(pid, id)
        await store.refreshNetworkData(pid)
        message.success('三层接口已删除')
      } catch (e: any) {
        message.error(e?.message || '删除失败')
        return false
      } finally {
        deletingL3If.value = false
      }
    }
  })
}

async function saveGw() {
  const pid = store.currentProject?.id
  if (!pid || !gwForm.virtual_ip || savingGw.value) return
  savingGw.value = true
  try {
    await networkApi.saveGatewayGroup(pid, { ...gwForm, members: [] })
    await store.refreshNetworkData(pid)
    gwModalVisible.value = false
    message.success('网关冗余组已保存')
  } catch (e: any) {
    message.error(e?.message || '保存失败')
  } finally {
    savingGw.value = false
  }
}

function delGw(id: string) {
  const pid = store.currentProject?.id
  if (!pid || deletingGw.value) return
  dialog.warning({
    title: '删除网关冗余组', content: '确定删除该网关冗余组吗？', positiveText: '删除', negativeText: '取消',
    onPositiveClick: async () => {
      if (deletingGw.value || store.currentProject?.id !== pid) return false
      deletingGw.value = true
      try {
        await networkApi.deleteGatewayGroup(pid, id)
        await store.refreshNetworkData(pid)
        message.success('网关冗余组已删除')
      } catch (e: any) {
        message.error(e?.message || '删除失败')
        return false
      } finally {
        deletingGw.value = false
      }
    }
  })
}
</script>

<style scoped>
.if-gw-panel { display: flex; flex-direction: column; gap: 12px; }
.panel-bar { display: flex; justify-content: space-between; align-items: center; gap: 10px; flex-wrap: wrap; }
.bar-right { display: flex; gap: 8px; }
.modal-end { display: flex; justify-content: flex-end; gap: 8px; }
</style>
