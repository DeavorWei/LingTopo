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
import { ref, watch } from 'vue'
import { NModal, NButton, NTag, useMessage } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import { networkApi } from '@/api/network'
import type { NetworkExcelImportPreview } from '@/types/models'

const props = defineProps<{ show: boolean }>()
const emit = defineEmits<{ (e: 'update:show', v: boolean): void }>()
const store = useWorkspaceStore()
const message = useMessage()

const fileRef = ref<HTMLInputElement | null>(null)
const selectedFile = ref<File | null>(null)
const preview = ref<NetworkExcelImportPreview | null>(null)
const committing = ref(false)
let previewRequest = 0
let modalSession = 0
let previewContext: ReturnType<typeof store.captureProjectContext> = null

watch([() => props.show, () => store.currentProject?.id, () => store.projectEpoch], () => {
  ++modalSession
  ++previewRequest
  selectedFile.value = null
  preview.value = null
  previewContext = null
  if (fileRef.value) fileRef.value.value = ''
}, { flush: 'sync' })

async function downloadTpl() {
  const pid = store.currentProject?.id
  if (!pid) return
  try { await networkApi.downloadTemplate(pid) } catch (e: any) { message.error(e?.message || '下载失败') }
}

async function onFile(ev: Event) {
  const input = ev.target as HTMLInputElement
  const f = input.files?.[0]
  input.value = ''
  preview.value = null
  selectedFile.value = null
  previewContext = null
  const request = ++previewRequest
  const context = store.captureProjectContext()
  if (!props.show || !context || !f) return
  const isCurrent = () => request === previewRequest && props.show && store.isProjectContextCurrent(context)
  try {
    const result = await networkApi.previewExcelImport(context.projectId, f)
    if (!isCurrent()) return
    preview.value = result
    selectedFile.value = f
    previewContext = context
  } catch (e: any) {
    if (!isCurrent()) return
    preview.value = null
    selectedFile.value = null
    message.error(e?.message || '预检失败')
  }
}

async function commit() {
  if (committing.value) return
  const context = previewContext
  if (!props.show || !context || !store.isProjectContextCurrent(context) || !selectedFile.value || !preview.value?.can_import) return
  const session = modalSession
  const isCurrent = () => session === modalSession && props.show && store.isProjectContextCurrent(context)
  const file = selectedFile.value
  ++previewRequest
  preview.value = null
  selectedFile.value = null
  previewContext = null
  committing.value = true
  let imported = false
  try {
    const res = await networkApi.commitExcelImport(context.projectId, file)
    imported = true
    if (!isCurrent()) return
    await store.refreshNetworkData(context.projectId)
    if (!isCurrent()) return
    message.success(`导入成功：新建 ${res.created_vlans} VLAN、${res.created_prefixes} 网段、${res.created_vrfs} VRF`)
    emit('update:show', false)
  } catch (e: any) {
    if (isCurrent()) message.error(imported ? '数据已导入，刷新视图失败，请手动刷新' : (e?.message || '导入失败，请重新预检后重试'))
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
