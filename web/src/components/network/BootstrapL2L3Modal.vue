<template>
  <n-modal :show="show" preset="card" title="从物理拓扑一键初始化二三层骨架" style="width: 520px" @update:show="$emit('update:show', $event)">
    <div class="hint">自动扫描现有物理链路与设备台账，生成聚合口、高可用域与管理 IP 地址记录，绝不修改物理连线。</div>
    <div class="check-list">
      <n-checkbox v-model:checked="form.sync_lags">物化聚合口 (按链路 link_group 生成 Eth-Trunk / Bond)</n-checkbox>
      <n-checkbox v-model:checked="form.sync_ha_domains">自动识别高可用域 (peer-link → M-LAG，stack-link → 堆叠)</n-checkbox>
      <n-checkbox v-model:checked="form.sync_mgmt_ips">纳管项目设置管理网段并同步全部设备管理 IP 到 IPAM</n-checkbox>
    </div>
    <n-form label-placement="top" size="small" style="margin-top: 12px">
      <n-form-item label="可选：从 Loopback 地址池批量生成 LoopBack0 (/32)">
        <n-select v-model:value="form.loopback_pool_id" clearable :options="loPoolOptions" placeholder="跳过 LoopBack0 生成" />
      </n-form-item>
    </n-form>
    <div v-if="resultMsgs.length" class="res-box">
      <div v-for="(m, i) in resultMsgs" :key="i">✓ {{ m }}</div>
    </div>
    <template #footer>
      <div style="display: flex; justify-content: flex-end; gap: 8px">
        <n-button @click="$emit('update:show', false)">关闭</n-button>
        <n-button type="primary" :loading="running" @click="run">开始初始化</n-button>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch } from 'vue'
import { NModal, NCheckbox, NForm, NFormItem, NSelect, NButton, useMessage } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import { networkApi } from '@/api/network'

const props = defineProps<{ show: boolean }>()
const emit = defineEmits<{ (e: 'update:show', v: boolean): void }>()
const store = useWorkspaceStore()
const message = useMessage()

const running = ref(false)
const resultMsgs = ref<string[]>([])
const form = reactive({
  sync_lags: true,
  sync_ha_domains: true,
  sync_mgmt_ips: true,
  loopback_pool_id: null as string | null
})
let contextSeq = 0
watch([() => props.show, () => store.currentProject?.id], () => {
  contextSeq++
  resultMsgs.value = []
  Object.assign(form, { sync_lags: true, sync_ha_domains: true, sync_mgmt_ips: true, loopback_pool_id: null })
}, { flush: 'sync' })

const loPoolOptions = computed(() =>
  store.ipPrefixes.filter((p) => p.node_type === 'loopback_pool' || p.node_type === 'container').map((p) => ({ label: `${p.cidr} (${p.name || p.vrf_name})`, value: p.id }))
)

async function run() {
  const pid = store.currentProject?.id
  if (!pid || !props.show || running.value) return
  const seq = contextSeq
  const isCurrent = () => seq === contextSeq && props.show && store.currentProject?.id === pid
  running.value = true
  resultMsgs.value = []
  try {
    const res = await networkApi.bootstrapFromPhysical(pid, {
      sync_lags: form.sync_lags,
      sync_ha_domains: form.sync_ha_domains,
      sync_mgmt_ips: form.sync_mgmt_ips,
      loopback_pool_id: form.loopback_pool_id || undefined
    })
    if (!isCurrent()) return
    await store.refreshNetworkData(pid)
    if (!isCurrent()) return
    resultMsgs.value = res.messages || []
    message.success('初始化完成')
  } catch (e: any) {
    if (isCurrent()) message.error(e?.message || '初始化失败')
  } finally {
    running.value = false
  }
}
</script>

<style scoped>
.hint { font-size: 12px; color: #64748b; margin-bottom: 12px; }
.check-list { display: flex; flex-direction: column; gap: 8px; }
.res-box { margin-top: 10px; padding: 10px 12px; border-radius: 6px; background: rgba(16, 185, 129, 0.1); color: #065f46; font-size: 12px; display: flex; flex-direction: column; gap: 4px; }
</style>
