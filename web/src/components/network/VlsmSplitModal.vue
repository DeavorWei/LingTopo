<template>
  <n-modal :show="show" preset="card" :title="`拆分网段 · ${prefix?.cidr || ''}`" style="width: min(680px, 94vw)" @update:show="$emit('update:show', $event)">
    <n-tabs v-model:value="mode" type="segment" size="small" style="margin-bottom: 12px">
      <n-tab-pane name="equal" tab="等分拆分" />
      <n-tab-pane name="vlsm" tab="VLSM 按主机数拆分" />
    </n-tabs>

    <template v-if="mode === 'equal'">
      <n-grid :cols="2" :x-gap="12">
        <n-form-item-gi label="目标掩码长度">
          <n-input-number v-model:value="targetLen" :min="(prefix?.prefix_len || 8) + 1" :max="31" style="width: 100%" />
        </n-form-item-gi>
        <n-form-item-gi label="子网命名前缀">
          <n-input v-model:value="namePrefix" placeholder="如 VLAN-Subnet" />
        </n-form-item-gi>
      </n-grid>
    </template>

    <template v-else>
      <div v-for="(d, idx) in demands" :key="idx" class="demand-row">
        <n-input v-model:value="d.name" size="small" placeholder="业务名称（如 办公网）" style="flex: 2" />
        <n-input-number v-model:value="d.needed_hosts" size="small" :min="1" :max="65534" placeholder="所需主机数" style="flex: 1" />
        <n-select v-model:value="d.node_type" size="small" :options="typeOpts" style="flex: 1.2" />
        <n-button size="small" quaternary type="error" :disabled="demands.length <= 1" @click="demands.splice(idx, 1)">删</n-button>
      </div>
      <n-button size="small" dashed block style="margin-top: 6px" @click="demands.push({ name: '', needed_hosts: 50, node_type: 'subnet' })">+ 添加需求块</n-button>
    </template>

    <div style="margin-top: 12px; display: flex; gap: 8px; justify-content: flex-end">
      <n-button size="small" secondary :loading="previewing" @click="doPreview">生成拆分预览</n-button>
    </div>

    <div v-if="preview" class="preview-box">
      <div class="preview-title">预览结果：将生成 {{ preview.items.length }} 个子网（剩余 {{ preview.remaining?.length || 0 }} 个空闲块）</div>
      <n-data-table :columns="cols" :data="preview.items" size="small" :max-height="220" />
    </div>

    <template #footer>
      <div style="display: flex; justify-content: flex-end; gap: 8px">
        <n-button @click="$emit('update:show', false)">取消</n-button>
        <n-button type="primary" :disabled="!preview || preview.items.length === 0" :loading="committing" @click="doCommit">确认执行拆分</n-button>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { NModal, NTabs, NTabPane, NGrid, NFormItemGi, NInput, NInputNumber, NSelect, NButton, NDataTable, useMessage } from 'naive-ui'
import { networkApi } from '@/api/network'
import type { PrefixSplitDemandItem, PrefixSplitPreview, ProjectIPPrefix } from '@/types/models'

const props = defineProps<{ show: boolean; projectId: string; prefix: ProjectIPPrefix | null }>()
const emit = defineEmits<{ (e: 'update:show', v: boolean): void; (e: 'done'): void }>()
const message = useMessage()

const mode = ref<'equal' | 'vlsm'>('equal')
const targetLen = ref(24)
const namePrefix = ref('Subnet')
const demands = ref<PrefixSplitDemandItem[]>([
  { name: '办公业务', needed_hosts: 200, node_type: 'subnet' },
  { name: '无线接入', needed_hosts: 100, node_type: 'subnet' }
])
const preview = ref<PrefixSplitPreview | null>(null)
const previewing = ref(false)
const committing = ref(false)
let requestSeq = 0

watch([mode, targetLen, namePrefix, demands, () => props.show, () => props.projectId, () => props.prefix], () => {
  preview.value = null
  requestSeq++
}, { deep: true, flush: 'sync' })

const typeOpts = [
  { label: '业务子网', value: 'subnet' },
  { label: 'P2P互联池', value: 'p2p_pool' },
  { label: 'Loopback池', value: 'loopback_pool' },
  { label: '管理池', value: 'mgmt_pool' }
]
const cols = [
  { title: 'CIDR', key: 'cidr', width: 150 },
  { title: '名称', key: 'name' },
  { title: '类型', key: 'node_type', width: 110 },
  { title: '可用主机', key: 'usable_hosts', width: 90 }
]

watch(() => props.prefix, (p) => {
  preview.value = null
  if (p) targetLen.value = Math.min(30, p.prefix_len + 2)
})

function buildReq() {
  return mode.value === 'equal'
    ? { mode: 'equal' as const, target_prefix_len: targetLen.value, name_prefix: namePrefix.value }
    : { mode: 'vlsm' as const, demands: demands.value.map((d) => ({ ...d })) }
}

async function doPreview() {
  if (!props.show || !props.projectId || !props.prefix || previewing.value || committing.value) return
  const seq = ++requestSeq
  const pid = props.projectId
  const prefixId = props.prefix.id
  const isCurrent = () => seq === requestSeq && props.show && props.projectId === pid && props.prefix?.id === prefixId
  preview.value = null
  previewing.value = true
  try {
    const result = await networkApi.previewSplitPrefix(pid, prefixId, buildReq())
    if (isCurrent()) preview.value = result
  } catch (e: any) {
    if (isCurrent()) message.error(e?.message || '预览失败')
  } finally {
    previewing.value = false
  }
}

async function doCommit() {
  if (!props.show || !props.projectId || !props.prefix || !preview.value?.items.length || committing.value || previewing.value) return
  const seq = ++requestSeq
  const pid = props.projectId
  const prefixId = props.prefix.id
  const isCurrent = () => seq === requestSeq && props.show && props.projectId === pid && props.prefix?.id === prefixId
  committing.value = true
  try {
    await networkApi.commitSplitPrefix(pid, prefixId, buildReq())
    if (!isCurrent()) return
    preview.value = null
    message.success('网段拆分完成')
    emit('done')
    emit('update:show', false)
  } catch (e: any) {
    if (isCurrent()) message.error(e?.message || '拆分失败')
  } finally {
    committing.value = false
  }
}
</script>

<style scoped>
.demand-row { display: flex; gap: 8px; margin-bottom: 6px; align-items: center; }
.preview-box { margin-top: 12px; border-top: 1px solid rgba(148, 163, 184, 0.25); padding-top: 10px; }
.preview-title { font-size: 12px; font-weight: 600; margin-bottom: 8px; color: #2563eb; }
</style>
