<template>
  <div class="vlan-panel">
    <div class="panel-bar">
      <div class="bar-left">
        <n-input v-model:value="keyword" size="small" clearable placeholder="搜索 VLAN ID / 名称 / 业务..." style="width: 220px" />
        <n-select v-model:value="filterVrf" size="small" clearable :options="vrfOptions" placeholder="全部 VRF" style="width: 150px" />
        <n-select v-if="showDomainCol" v-model:value="filterDomain" size="small" clearable :options="domainOptions" placeholder="全部作用域" style="width: 140px" />
        <span class="summary-chip">共 {{ filtered.length }} 个 VLAN</span>
      </div>
      <div class="bar-right">
        <n-button size="small" secondary @click="batchVisible = true">批量创建 VLAN / 子网</n-button>
        <n-button type="primary" size="small" @click="openEdit(null)">+ 新增 VLAN</n-button>
      </div>
    </div>

    <n-data-table :columns="columns" :data="filtered" size="small" :bordered="true" :single-line="false" :pagination="{ pageSize: 20 }" />

    <n-modal v-model:show="editVisible" preset="card" :title="form.id ? '编辑 VLAN' : '新增 VLAN'" style="width: 540px">
      <n-form label-placement="top" size="small">
        <n-grid :cols="2" :x-gap="12">
          <n-form-item-gi label="VLAN ID (1~4094)" required>
            <n-input-number v-model:value="form.vlan_id" :min="1" :max="4094" style="width: 100%" />
          </n-form-item-gi>
          <n-form-item-gi label="作用域 (默认 Global)">
            <n-input v-model:value="form.vlan_domain" placeholder="Global" />
          </n-form-item-gi>
          <n-form-item-gi label="英文短名">
            <n-input v-model:value="form.name" placeholder="如 VLAN_OA_3F" />
          </n-form-item-gi>
          <n-form-item-gi label="中文业务名">
            <n-input v-model:value="form.display_name" placeholder="如 三楼办公无线" />
          </n-form-item-gi>
          <n-form-item-gi label="用途">
            <n-select v-model:value="form.purpose" :options="purposeOptions" />
          </n-form-item-gi>
          <n-form-item-gi label="所属 VRF">
            <n-select v-model:value="form.vrf_id" :options="vrfOptions" clearable :disabled="form.is_l2_only" />
          </n-form-item-gi>
          <n-form-item-gi label="状态">
            <n-select v-model:value="form.status" :options="statusOptions" />
          </n-form-item-gi>
          <n-form-item-gi label="纯二层透传">
            <n-checkbox v-model:checked="form.is_l2_only">无三层网关</n-checkbox>
          </n-form-item-gi>
          <n-form-item-gi label="备注" :span="2">
            <n-input v-model:value="form.remark" />
          </n-form-item-gi>
        </n-grid>
      </n-form>
      <template #footer>
        <div class="modal-end">
          <n-button @click="editVisible = false">取消</n-button>
          <n-button type="primary" :loading="saving" @click="saveVLAN">保存</n-button>
        </div>
      </template>
    </n-modal>

    <n-modal v-model:show="batchVisible" preset="card" title="批量创建 VLAN（可选自动切分子网）" style="width: 560px">
      <n-form label-placement="top" size="small">
        <n-grid :cols="3" :x-gap="12">
          <n-form-item-gi label="起始 ID"><n-input-number v-model:value="batch.start_id" :min="1" :max="4094" style="width: 100%" /></n-form-item-gi>
          <n-form-item-gi label="结束 ID"><n-input-number v-model:value="batch.end_id" :min="1" :max="4094" style="width: 100%" /></n-form-item-gi>
          <n-form-item-gi label="步长"><n-input-number v-model:value="batch.step" :min="1" :max="100" style="width: 100%" /></n-form-item-gi>
        </n-grid>
        <n-grid :cols="2" :x-gap="12">
          <n-form-item-gi label="英文命名模板"><n-input v-model:value="batch.name_template" placeholder="VLAN_{id}" /></n-form-item-gi>
          <n-form-item-gi label="中文命名模板"><n-input v-model:value="batch.display_template" placeholder="业务网段 {id}" /></n-form-item-gi>
          <n-form-item-gi label="所属 VRF"><n-select v-model:value="batch.vrf_id" :options="vrfOptions" /></n-form-item-gi>
          <n-form-item-gi label="用途"><n-select v-model:value="batch.purpose" :options="purposeOptions" /></n-form-item-gi>
        </n-grid>
        <div class="sub-hint">可选：从已有容器网段按序自动切分并绑定业务子网</div>
        <n-grid :cols="3" :x-gap="12">
          <n-form-item-gi label="父容器网段"><n-select v-model:value="batch.parent_prefix_id" :options="containerOptions" clearable placeholder="不自动生成" /></n-form-item-gi>
          <n-form-item-gi label="子网掩码"><n-input-number v-model:value="batch.subnet_prefix_len" :min="16" :max="30" style="width: 100%" /></n-form-item-gi>
          <n-form-item-gi label="默认网关策略"><n-select v-model:value="batch.gateway_policy" :options="gwPolicyOpts" /></n-form-item-gi>
        </n-grid>
      </n-form>
      <template #footer>
        <div class="modal-end">
          <n-button @click="batchVisible = false">取消</n-button>
          <n-button type="primary" :loading="saving" @click="doBatchCreate">批量生成</n-button>
        </div>
      </template>
    </n-modal>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, h } from 'vue'
import { NInput, NInputNumber, NSelect, NButton, NDataTable, NModal, NForm, NGrid, NFormItemGi, NCheckbox, NTag, useMessage, useDialog } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import { networkApi } from '@/api/network'
import type { ProjectVLAN } from '@/types/models'

const store = useWorkspaceStore()
const message = useMessage()
const dialog = useDialog()

const keyword = ref('')
const filterVrf = ref<string | null>(null)
const filterDomain = ref<string | null>(null)
const editVisible = ref(false)
const batchVisible = ref(false)
const saving = ref(false)

const purposeOptions = [
  { label: '业务接入', value: 'service' },
  { label: '设备管理', value: 'mgmt' },
  { label: '互联过渡', value: 'interconnect' },
  { label: '存储网络', value: 'storage' },
  { label: 'DMZ 区域', value: 'dmz' },
  { label: '语音/IoT', value: 'voice_iot' },
  { label: 'Native', value: 'native' },
  { label: '预留', value: 'reserved' }
]
const statusOptions = [
  { label: '启用', value: 'active' },
  { label: '预留', value: 'reserved' },
  { label: '停用', value: 'deprecated' }
]
const gwPolicyOpts = [
  { label: '首可用 (.1)', value: 'first' },
  { label: '末可用 (.254)', value: 'last' }
]

const vrfOptions = computed(() => store.vrfs.map((v) => ({ label: v.name, value: v.id })))
const domainOptions = computed(() => [...new Set(store.vlans.map((v) => v.vlan_domain))].map((d) => ({ label: d, value: d })))
const showDomainCol = computed(() => Boolean(store.projectSettings.enable_vlan_domains) || domainOptions.value.length > 1)
const containerOptions = computed(() =>
  store.ipPrefixes.filter((p) => p.ip_version === 4 && (p.node_type === 'container' || p.prefix_len <= 22)).map((p) => ({ label: `${p.cidr} (${p.name || p.vrf_name})`, value: p.id }))
)

const filtered = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  return store.vlans.filter((v) => {
    if (filterVrf.value && v.vrf_id !== filterVrf.value) return false
    if (filterDomain.value && v.vlan_domain !== filterDomain.value) return false
    if (!kw) return true
    return String(v.vlan_id).includes(kw) || v.name.toLowerCase().includes(kw) || (v.display_name || '').toLowerCase().includes(kw) || (v.primary_cidr || '').toLowerCase().includes(kw)
  })
})

const form = reactive({
  id: '', vlan_domain: 'Global', vlan_id: 100, name: '', display_name: '', purpose: 'service',
  vrf_id: 'vrf_default', is_l2_only: false, status: 'active', remark: ''
})
const batch = reactive({
  start_id: 101, end_id: 110, step: 1, name_template: 'VLAN_{id}', display_template: '业务VLAN {id}',
  vrf_id: 'vrf_default', purpose: 'service', parent_prefix_id: null as string | null,
  subnet_prefix_len: 24, gateway_policy: (store.projectSettings.default_gateway_policy || 'first') as 'first' | 'last'
})

const columns = computed(() => {
  const cols: any[] = []
  if (showDomainCol.value) cols.push({ title: '作用域', key: 'vlan_domain', width: 100 })
  cols.push(
    {
      title: 'VLAN ID', key: 'vlan_id', width: 95,
      render: (r: ProjectVLAN) => {
        const safeColor = r.color && typeof CSS !== 'undefined' && CSS.supports('color', r.color) ? r.color : '#2563eb'
        return h('span', { style: 'display:inline-flex;align-items:center;gap:6px;font-weight:600' }, [
          h('span', { style: { width: '8px', height: '8px', borderRadius: '50%', background: safeColor } }),
          String(r.vlan_id)
        ])
      }
    },
    { title: '英文短名', key: 'name', width: 140 },
    { title: '中文业务名', key: 'display_name', minWidth: 140 },
    { title: '用途', key: 'purpose', width: 95 },
    {
      title: '所属 VRF', key: 'vrf_name', width: 110,
      render: (r: ProjectVLAN) => r.is_l2_only ? h(NTag, { size: 'tiny', bordered: false }, { default: () => '纯二层' }) : (r.vrf_name || 'default')
    },
    { title: '绑定网段', key: 'primary_cidr', width: 140 },
    { title: '默认网关', key: 'gateway_ip', width: 120 },
    { title: '覆盖设备', key: 'device_count', width: 80 },
    {
      title: '操作', key: 'actions', width: 185,
      render: (r: ProjectVLAN) => h('div', { style: 'display:flex;gap:4px' }, [
        h(NButton, { size: 'tiny', secondary: true, type: 'primary', onClick: () => void store.navigateToView('topology', { canvasViewMode: 'l2_vlan', traceVlanId: r.id }) }, { default: () => '画布透视' }),
        h(NButton, { size: 'tiny', quaternary: true, onClick: () => openEdit(r) }, { default: () => '编辑' }),
        h(NButton, { size: 'tiny', quaternary: true, type: 'error', onClick: () => removeVLAN(r) }, { default: () => '删' })
      ])
    }
  )
  return cols
})

function openEdit(v: ProjectVLAN | null) {
  if (v) {
    Object.assign(form, {
      id: v.id, vlan_domain: v.vlan_domain, vlan_id: v.vlan_id, name: v.name, display_name: v.display_name,
      purpose: v.purpose, vrf_id: v.vrf_id || 'vrf_default', is_l2_only: v.is_l2_only, status: v.status, remark: v.remark
    })
  } else {
    Object.assign(form, { id: '', vlan_domain: 'Global', vlan_id: 100, name: '', display_name: '', purpose: 'service', vrf_id: 'vrf_default', is_l2_only: false, status: 'active', remark: '' })
  }
  editVisible.value = true
}

async function saveVLAN() {
  const pid = store.currentProject?.id
  if (!pid) return
  saving.value = true
  try {
    if (form.id) await networkApi.updateVLAN(pid, form.id, { ...form })
    else await networkApi.createVLAN(pid, { ...form })
    await store.refreshNetworkData(pid)
    editVisible.value = false
    message.success('VLAN 已保存')
  } catch (e: any) {
    message.error(e?.message || '保存失败')
  } finally {
    saving.value = false
  }
}

async function doBatchCreate() {
  const pid = store.currentProject?.id
  if (!pid) return
  saving.value = true
  try {
    const res = await networkApi.batchCreateVLANs(pid, { ...batch, parent_prefix_id: batch.parent_prefix_id || undefined })
    await store.refreshNetworkData(pid)
    batchVisible.value = false
    message.success(`已创建 ${res.created_vlans} 个 VLAN，跳过 ${res.skipped_vlans} 个，自动生成 ${res.created_prefixes} 个子网`)
  } catch (e: any) {
    message.error(e?.message || '批量创建失败')
  } finally {
    saving.value = false
  }
}

function removeVLAN(v: ProjectVLAN) {
  const pid = store.currentProject?.id
  if (!pid) return
  dialog.warning({
    title: '删除 VLAN',
    content: `确定删除 VLAN ${v.vlan_id} (${v.name}) 吗？`,
    positiveText: '删除',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        await networkApi.deleteVLAN(pid, v.id)
        await store.refreshNetworkData(pid)
        message.success('已删除')
      } catch (e: any) {
        message.error(e?.message || '删除失败')
      }
    }
  })
}
</script>

<style scoped>
.vlan-panel { display: flex; flex-direction: column; gap: 12px; }
.panel-bar { display: flex; justify-content: space-between; align-items: center; gap: 10px; flex-wrap: wrap; }
.bar-left, .bar-right { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.summary-chip { font-size: 12px; font-weight: 600; padding: 3px 10px; border-radius: 999px; background: rgba(37, 99, 235, 0.1); color: #2563eb; }
.sub-hint { font-size: 12px; font-weight: 600; color: #475569; margin: 8px 0 6px; }
.modal-end { display: flex; justify-content: flex-end; gap: 8px; }
</style>
