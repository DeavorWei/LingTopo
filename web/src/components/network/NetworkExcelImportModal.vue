<template>
  <n-modal :show="show" preset="card" title="导入 VLAN 与 IP 网段规划表 (.xlsx)" style="width: 560px" @update:show="$emit('update:show', $event)">
    <div class="bar">
      <n-button size="small" secondary @click="downloadTpl">下载标准 Excel 模板</n-button>
      <input ref="fileRef" type="file" accept=".xlsx" style="display:none" @change="onFile" />
      <n-button size="small" type="primary" secondary @click="fileRef?.click()">选择文件并预检</n-button>
    </div>
    <div v-if="preview" class="preview">
      <div class="summary" :class="preview.can_import ? 'ok' : 'err'">{{ preview.summary_message }}</div>
      <div v-if="preview.issues?.length" class="issues">
        <div v-for="(it, i) in preview.issues" :key="i" class="issue-row">
          <n-tag size="tiny" :type="it.level === 'error' ? 'error' : 'warning'" :bordered="false">{{ it.sheet }} 第{{ it.row_no }}行</n-tag>
          <span>{{ it.message }}</span>
        </div>
      </div>
    </div>
    <template #footer>
      <div style="display: flex; justify-content: flex-end; gap: 8px">
        <n-button @click="$emit('update:show', false)">关闭</n-button>
        <n-button type="primary" :disabled="!preview?.can_import" :loading="committing" @click="commit">确认导入</n-button>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { NModal, NButton, NTag, useMessage } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import { networkApi } from '@/api/network'
import type { NetworkExcelImportPreview } from '@/types/models'

defineProps<{ show: boolean }>()
const emit = defineEmits<{ (e: 'update:show', v: boolean): void }>()
const store = useWorkspaceStore()
const message = useMessage()

const fileRef = ref<HTMLInputElement | null>(null)
const selectedFile = ref<File | null>(null)
const preview = ref<NetworkExcelImportPreview | null>(null)
const committing = ref(false)

async function downloadTpl() {
  const pid = store.currentProject?.id
  if (!pid) return
  try { await networkApi.downloadTemplate(pid) } catch (e: any) { message.error(e?.message || '下载失败') }
}

async function onFile(ev: Event) {
  const pid = store.currentProject?.id
  const f = (ev.target as HTMLInputElement).files?.[0]
  if (!pid || !f) return
  selectedFile.value = f
  try {
    preview.value = await networkApi.previewExcelImport(pid, f)
  } catch (e: any) {
    message.error(e?.message || '预检失败')
  }
}

async function commit() {
  const pid = store.currentProject?.id
  if (!pid || !selectedFile.value) return
  committing.value = true
  try {
    const res = await networkApi.commitExcelImport(pid, selectedFile.value)
    await store.refreshNetworkData(pid)
    message.success(`导入成功：新建 ${res.created_vlans} VLAN、${res.created_prefixes} 网段、${res.created_vrfs} VRF`)
    emit('update:show', false)
  } catch (e: any) {
    message.error(e?.message || '导入失败')
  } finally {
    committing.value = false
  }
}
</script>

<style scoped>
.bar { display: flex; gap: 10px; margin-bottom: 12px; }
.preview { display: flex; flex-direction: column; gap: 8px; }
.summary { padding: 8px 10px; border-radius: 6px; font-size: 12px; font-weight: 600; }
.summary.ok { background: rgba(16, 185, 129, 0.12); color: #065f46; }
.summary.err { background: rgba(239, 68, 68, 0.12); color: #991b1b; }
.issues { max-height: 220px; overflow: auto; display: flex; flex-direction: column; gap: 6px; font-size: 12px; }
.issue-row { display: flex; gap: 6px; align-items: center; }
</style>
