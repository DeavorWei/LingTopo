<template>
  <n-modal :show="show" preset="card" title="链路二三层快捷配置向导" style="width: min(580px, 94vw)" @update:show="$emit('update:show', $event)">
    <div v-if="link" class="link-banner mono">
      {{ link.src_hostname }}:{{ link.src_port_name }} ↔ {{ link.dst_hostname }}:{{ link.dst_port_name }}
      <span v-if="link.link_group" class="grp-badge">{{ link.link_group }}</span>
    </div>

    <n-tabs v-model:value="template" type="segment" size="small" style="margin: 12px 0">
      <n-tab-pane name="l2_trunk" tab="双向 Trunk" />
      <n-tab-pane name="l2_access" tab="Access 接入" />
      <n-tab-pane name="l3_p2p" tab="三层 P2P" />
      <n-tab-pane name="l3_subif_trunk" tab="Trunk ↔ 子接口" />
    </n-tabs>

    <n-form label-placement="top" size="small">
      <template v-if="template === 'l2_trunk'">
        <n-grid :cols="2" :x-gap="12">
          <n-form-item-gi label="允许通过 VLAN (如 10,20,100-120 或 all)">
            <n-input v-model:value="form.allowed_vlans_expr" placeholder="10,20,100-120" />
          </n-form-item-gi>
          <n-form-item-gi label="PVID / Native VLAN">
            <n-input-number v-model:value="form.pvid_vlan_id" :min="1" :max="4094" clearable style="width: 100%" />
          </n-form-item-gi>
        </n-grid>
      </template>

      <template v-else-if="template === 'l2_access'">
        <n-grid :cols="2" :x-gap="12">
          <n-form-item-gi label="Access VLAN ID">
            <n-input-number v-model:value="form.access_vlan_id" :min="1" :max="4094" style="width: 100%" />
          </n-form-item-gi>
          <n-form-item-gi label="应用侧">
            <n-select v-model:value="form.access_side" :options="[{ label: '仅源端 (交换机)', value: 'src' }, { label: '仅目端', value: 'dst' }, { label: '两端都设', value: 'both' }]" />
          </n-form-item-gi>
          <n-form-item-gi label="STP 边缘端口 (PortFast)" :span="2">
            <n-checkbox v-model:checked="form.stp_edge">开启 stp edged-port</n-checkbox>
          </n-form-item-gi>
        </n-grid>
      </template>

      <template v-else-if="template === 'l3_p2p'">
        <n-grid :cols="2" :x-gap="12">
          <n-form-item-gi label="所属 VRF"><n-select v-model:value="form.vrf_id" :options="vrfOptions" /></n-form-item-gi>
          <n-form-item-gi label="掩码长度"><n-select v-model:value="form.p2p_mask_len" :options="[{ label: '/30 (常规)', value: 30 }, { label: '/31 (RFC3021)', value: 31 }]" /></n-form-item-gi>
          <n-form-item-gi label="从 P2P 地址池自动分配" :span="2">
            <n-select v-model:value="form.p2p_pool_id" clearable :options="p2pPoolOptions" placeholder="选择池自动取下一个空闲 /30 或 /31" />
          </n-form-item-gi>
          <n-form-item-gi label="或手填子网 CIDR" :span="2">
            <n-input v-model:value="form.p2p_cidr" placeholder="如 10.255.0.0/30" />
          </n-form-item-gi>
          <n-form-item-gi label="或源端 IP"><n-input v-model:value="form.src_ip" placeholder="10.255.0.1" /></n-form-item-gi>
          <n-form-item-gi label="目端 IP"><n-input v-model:value="form.dst_ip" placeholder="10.255.0.2" /></n-form-item-gi>
        </n-grid>
      </template>

      <template v-else>
        <n-grid :cols="2" :x-gap="12">
          <n-form-item-gi label="子接口 VLAN 列表 (如 10,20,30)">
            <n-input v-model:value="form.allowed_vlans_expr" placeholder="10,20,30" />
          </n-form-item-gi>
          <n-form-item-gi label="子接口所在侧">
            <n-select v-model:value="form.subif_side" :options="[{ label: '目端创建子接口', value: 'dst' }, { label: '源端创建子接口', value: 'src' }]" />
          </n-form-item-gi>
          <n-form-item-gi label="所属 VRF" :span="2"><n-select v-model:value="form.vrf_id" :options="vrfOptions" /></n-form-item-gi>
        </n-grid>
      </template>
    </n-form>

    <template #footer>
      <div style="display: flex; justify-content: flex-end; gap: 8px">
        <n-button @click="$emit('update:show', false)">取消</n-button>
        <n-button type="primary" :loading="saving" @click="apply">一键应用</n-button>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch } from 'vue'
import { NModal, NTabs, NTabPane, NForm, NGrid, NFormItemGi, NInput, NInputNumber, NSelect, NCheckbox, NButton, useMessage } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import { networkApi } from '@/api/network'
import type { ProjectLink } from '@/types/models'

const props = defineProps<{ show: boolean; link: ProjectLink | null }>()
const emit = defineEmits<{ (e: 'update:show', v: boolean): void; (e: 'done'): void }>()
const store = useWorkspaceStore()
const message = useMessage()

const template = ref<'l2_trunk' | 'l2_access' | 'l3_p2p' | 'l3_subif_trunk'>('l2_trunk')
const saving = ref(false)
const form = reactive({
  allowed_vlans_expr: 'all',
  pvid_vlan_id: 1 as number | null,
  access_vlan_id: 100 as number | null,
  access_side: 'src' as 'src' | 'dst' | 'both',
  stp_edge: true,
  vrf_id: 'vrf_default',
  p2p_pool_id: null as string | null,
  p2p_cidr: '',
  p2p_mask_len: 30,
  src_ip: '',
  dst_ip: '',
  subif_side: 'dst' as 'src' | 'dst'
})
let contextSeq = 0
watch([() => props.link, () => props.show, () => store.currentProject?.id], () => {
  contextSeq++
  template.value = 'l2_trunk'
  Object.assign(form, {
    allowed_vlans_expr: 'all', pvid_vlan_id: 1, access_vlan_id: 100,
    access_side: 'src', stp_edge: true, vrf_id: 'vrf_default',
    p2p_pool_id: null, p2p_cidr: '', p2p_mask_len: 30,
    src_ip: '', dst_ip: '', subif_side: 'dst'
  })
}, { flush: 'sync' })

const vrfOptions = computed(() => store.vrfs.map((v) => ({ label: v.name, value: v.id })))
const p2pPoolOptions = computed(() =>
  store.ipPrefixes.filter((p) => p.node_type === 'p2p_pool' || p.node_type === 'container').map((p) => ({ label: `${p.cidr} (${p.name || p.vrf_name})`, value: p.id }))
)

async function apply() {
  const pid = store.currentProject?.id
  if (!pid || !props.link || !props.show || saving.value) return
  const seq = contextSeq
  const linkId = props.link.id
  const isCurrent = () => seq === contextSeq && props.show && store.currentProject?.id === pid && props.link?.id === linkId
  saving.value = true
  try {
    const res = await networkApi.quickConfigLink(pid, props.link.id, {
      template: template.value,
      allowed_vlans_expr: form.allowed_vlans_expr,
      pvid_vlan_id: form.pvid_vlan_id,
      access_vlan_id: form.access_vlan_id,
      access_side: form.access_side,
      stp_edge: form.stp_edge,
      vrf_id: form.vrf_id,
      p2p_pool_id: form.p2p_pool_id || undefined,
      p2p_cidr: form.p2p_cidr || undefined,
      p2p_mask_len: form.p2p_mask_len,
      src_ip: form.src_ip || undefined,
      dst_ip: form.dst_ip || undefined,
      subif_side: form.subif_side
    })
    if (!isCurrent()) return
    await store.refreshNetworkData(pid)
    if (!isCurrent()) return
    message.success(res.summary_message)
    emit('done')
    emit('update:show', false)
  } catch (e: any) {
    if (isCurrent()) message.error(e?.message || '配置失败')
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.link-banner { padding: 8px 12px; border-radius: 6px; background: rgba(37, 99, 235, 0.08); font-size: 12px; display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.grp-badge { padding: 1px 6px; border-radius: 4px; background: #2563eb; color: #fff; font-size: 11px; }
</style>
