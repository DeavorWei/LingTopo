<template>
  <div class="network-plan-view">
    <header class="np-header">
      <div class="np-title-area">
        <h2>网络规划 (二三层)</h2>
        <div class="np-chips tabular-nums">
          <span class="chip">VRF <b>{{ store.vrfs.length }}</b></span>
          <span class="chip">VLAN <b>{{ store.vlans.length }}</b></span>
          <span class="chip">网段 <b>{{ store.ipPrefixes.length }}</b></span>
          <span class="chip">IP <b>{{ store.ipAddresses.length }}</b></span>
          <span class="chip">三层接口 <b>{{ store.l3Interfaces.length }}</b></span>
        </div>
      </div>
      <div class="np-actions">
        <n-button size="small" secondary @click="bootstrapVisible = true">从物理拓扑推导骨架</n-button>
        <n-button size="small" secondary @click="excelVisible = true">Excel 导入 / 模板</n-button>
        <n-button size="small" secondary type="primary" @click="() => void store.navigateToView('topology', { canvasViewMode: 'l3_ip' })">三层拓扑视角 →</n-button>
      </div>
    </header>

    <n-tabs v-model:value="nav.networkTab" type="line" size="small" class="np-tabs">
      <n-tab-pane name="vrfs" tab="VRF 隔离域" />
      <n-tab-pane name="vlans" tab="VLAN 规划" />
      <n-tab-pane name="ipam" tab="IP 网段与地址 (IPAM)" />
      <n-tab-pane name="interfaces" tab="逻辑接口与网关" />
    </n-tabs>

    <div class="np-body">
      <VrfPanel v-if="nav.networkTab === 'vrfs'" />
      <VlanPanel v-else-if="nav.networkTab === 'vlans'" />
      <IpamPanel v-else-if="nav.networkTab === 'ipam'" :focus-prefix-id="focusPrefixId" :focus-vrf-id="focusVrfId" />
      <InterfacesGatewayPanel v-else />
    </div>

    <BootstrapL2L3Modal v-model:show="bootstrapVisible" />
    <NetworkExcelImportModal v-model:show="excelVisible" />
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted, watch } from 'vue'
import { NTabs, NTabPane, NButton } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import { useNavigationStore } from '@/stores/navigation'
import VrfPanel from '@/components/network/VrfPanel.vue'
import VlanPanel from '@/components/network/VlanPanel.vue'
import IpamPanel from '@/components/network/IpamPanel.vue'
import InterfacesGatewayPanel from '@/components/network/InterfacesGatewayPanel.vue'
import BootstrapL2L3Modal from '@/components/network/BootstrapL2L3Modal.vue'
import NetworkExcelImportModal from '@/components/network/NetworkExcelImportModal.vue'

const store = useWorkspaceStore()
const nav = useNavigationStore()
const bootstrapVisible = ref(false)
const excelVisible = ref(false)
const focusPrefixId = ref<string | undefined>()
const focusVrfId = ref<string | undefined>()

function consumeIntent() {
  const intent = store.consumeViewIntent()
  if (intent?.networkTab) nav.networkTab = intent.networkTab
  if (intent?.focusPrefixId) focusPrefixId.value = intent.focusPrefixId
  if (intent?.focusVrfId) focusVrfId.value = intent.focusVrfId
}

onMounted(() => {
  consumeIntent()
  void store.refreshNetworkData()
})
watch(() => store.pendingIntent, consumeIntent)
</script>

<style scoped>
.network-plan-view { display: flex; flex-direction: column; height: 100%; width: 100%; padding: 14px 18px; box-sizing: border-box; gap: 10px; overflow: hidden; background: var(--lt-bg, #f8fafc); }
.np-header { display: flex; justify-content: space-between; align-items: center; gap: 12px; flex-wrap: wrap; }
.np-title-area { display: flex; align-items: center; gap: 14px; flex-wrap: wrap; }
.np-title-area h2 { margin: 0; font-size: 16px; font-weight: 700; color: var(--lt-text-primary, #0f172a); }
.np-chips { display: flex; gap: 6px; flex-wrap: wrap; }
.chip { font-size: 11px; padding: 2px 8px; border-radius: 999px; background: rgba(148, 163, 184, 0.14); color: #475569; }
.chip b { color: #0f172a; margin-left: 3px; }
.np-actions { display: flex; gap: 8px; flex-wrap: wrap; }
.np-tabs { flex-shrink: 0; }
.np-body { flex: 1; min-height: 0; overflow: auto; }
</style>
