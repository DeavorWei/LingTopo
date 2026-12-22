<template>
  <div class="dev-net-tab">
    <div class="sec-title">STP 生成树规划</div>
    <n-grid :cols="2" :x-gap="8">
      <n-form-item-gi label="STP 模式" size="small">
        <n-select v-model:value="stpMode" clearable :options="[{ label: 'MSTP', value: 'mstp' }, { label: 'RSTP', value: 'rstp' }, { label: 'VBST', value: 'vbst' }]" />
      </n-form-item-gi>
      <n-form-item-gi label="根桥角色" size="small">
        <n-select v-model:value="stpRole" clearable :options="[{ label: '主根桥', value: 'root_primary' }, { label: '备根桥', value: 'root_secondary' }, { label: '普通', value: 'normal' }]" />
      </n-form-item-gi>
    </n-grid>
    <div class="row-actions">
      <n-input-number v-model:value="stpPriority" size="small" :min="0" :max="61440" :step="4096" clearable placeholder="优先级 (0/4096)" style="flex: 1" />
      <n-button size="small" type="primary" secondary :loading="savingStp" @click="saveSTP">保存 STP</n-button>
    </div>

    <div class="sec-title">三层逻辑接口 ({{ devL3Ifs.length }})</div>
    <div v-if="devL3Ifs.length === 0" class="mini-empty">暂无三层接口</div>
    <div v-for="l3 in devL3Ifs" :key="l3.id" class="mini-card">
      <div class="mini-head">
        <strong class="mono">{{ l3.if_name }}</strong>
        <n-tag size="tiny" :bordered="false">{{ l3.vrf_name || 'default' }}</n-tag>
      </div>
      <div class="mini-meta mono">
        {{ (l3.ip_addresses || []).map((a) => `${a.ip_addr}/${a.prefix_len}`).join(', ') || l3.if_type }}
      </div>
    </div>

    <div class="sec-title">聚合口 ({{ devLags.length }})</div>
    <div v-if="devLags.length === 0" class="mini-empty">暂无聚合口</div>
    <div v-for="lag in devLags" :key="lag.id" class="mini-card">
      <div class="mini-head">
        <strong class="mono">{{ lag.lag_name }}</strong>
        <span class="mini-count">{{ lag.member_count }} 口</span>
      </div>
      <div class="mini-meta">{{ lag.config ? `${lag.config.port_mode} ${lag.config.allowed_vlans_expr || ''}` : '未配置二三层策略' }}</div>
    </div>

    <div class="sec-title">端口二三层配置 ({{ devPortCfgs.length }})</div>
    <div v-if="devPortCfgs.length === 0" class="mini-empty">暂无端口策略</div>
    <div v-for="c in devPortCfgs.slice(0, 20)" :key="c.id || c.target_id" class="mini-card">
      <div class="mini-head">
        <strong class="mono">{{ c.target_name || c.target_id }}</strong>
        <n-tag size="tiny" :bordered="false" type="info">{{ c.port_mode }}</n-tag>
      </div>
      <div class="mini-meta">
        <span v-if="c.pvid_vlan_id">PVID {{ c.pvid_vlan_id }}</span>
        <span v-if="c.allowed_vlans_expr"> · 允许: {{ c.allowed_vlans_expr }}</span>
      </div>
    </div>

    <n-button size="small" dashed block style="margin-top: 10px" @click="() => void store.navigateToView('network', { networkTab: 'interfaces' })">
      打开完整网络规划工作台 →
    </n-button>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { NGrid, NFormItemGi, NSelect, NInputNumber, NButton, NTag, useMessage } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { ProjectDevice } from '@/types/models'

const props = defineProps<{ device: ProjectDevice }>()
const store = useWorkspaceStore()
const message = useMessage()

const stpMode = ref<string | null>(props.device.stp_mode || null)
const stpRole = ref<string | null>(props.device.stp_role || null)
const stpPriority = ref<number | null>(props.device.stp_priority ?? null)
const savingStp = ref(false)

watch(() => props.device, (d) => {
  stpMode.value = d.stp_mode || null
  stpRole.value = d.stp_role || null
  stpPriority.value = d.stp_priority ?? null
})

const devL3Ifs = computed(() => store.l3Interfaces.filter((i) => i.device_id === props.device.id))
const devLags = computed(() => store.deviceLags.filter((g) => g.device_id === props.device.id))
const devPortCfgs = computed(() => store.portL2L3Configs.filter((c) => c.device_id === props.device.id))

async function saveSTP() {
  const pid = store.currentProject?.id
  if (!pid) return
  savingStp.value = true
  try {
    await api.updateDevice(pid, props.device.id, {
      stp_mode: stpMode.value || '',
      stp_role: stpRole.value || '',
      stp_priority: stpPriority.value
    } as any)
    await store.reloadByScopes(pid, ['devices'])
    message.success('STP 规划已保存')
  } catch (e: any) {
    message.error(e?.message || '保存失败')
  } finally {
    savingStp.value = false
  }
}
</script>

<style scoped>
.dev-net-tab { display: flex; flex-direction: column; gap: 8px; padding: 6px 2px; }
.sec-title { font-size: 11px; font-weight: 700; color: #475569; margin-top: 8px; text-transform: uppercase; letter-spacing: 0.3px; }
.row-actions { display: flex; gap: 8px; align-items: center; }
.mini-empty { font-size: 11px; color: #94a3b8; padding: 6px 0; }
.mini-card { padding: 6px 8px; border: 1px solid rgba(148, 163, 184, 0.25); border-radius: 6px; font-size: 11px; display: flex; flex-direction: column; gap: 2px; }
.mini-head { display: flex; justify-content: space-between; align-items: center; }
.mini-meta { color: #64748b; }
.mini-count { color: #64748b; font-size: 10px; }
</style>
