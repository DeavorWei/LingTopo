<template>
  <n-modal
    :show="modelValue && !!annotationSession"
    preset="card"
    :title="annotationSession?.annotation ? '编辑画布标注 / 外部示意节点' : '新增画布标注 / 外部示意节点'"
    style="width: min(560px, 94vw)"
    @update:show="(v: boolean) => $emit('update:modelValue', v)"
  >
    <div class="ann-notice">
      提示：此对象仅用于在拓扑图上补充区域说明或外部对接示意（如云端、运营商、客户现网），<strong>不计入物理连线台账、BOM 采购统计与交付自检</strong>。
    </div>

    <n-form :model="form" label-placement="top" size="small">
      <n-grid :cols="2" :x-gap="14">
        <n-form-item-gi label="对象类型" required>
          <n-select v-model:value="form.kind" :options="kindOptions" />
        </n-form-item-gi>
        <n-form-item-gi label="标题 / 节点名称" required>
          <n-input v-model:value="form.title" placeholder="如：Internet 互联网 / 一期建设域" />
        </n-form-item-gi>
      </n-grid>

      <n-form-item label="说明文本 / 副标题">
        <n-input
          v-model:value="form.content"
          type="textarea"
          :rows="2"
          placeholder="选填：如 联通 1G 专线 / 至客户现有核心交换机"
        />
      </n-form-item>

      <n-grid :cols="2" :x-gap="14">
        <n-form-item-gi label="关联本网设备 (绘制单端示意虚线)">
          <n-select
            v-model:value="form.linked_device_id"
            :options="canvasDeviceOptions"
            clearable
            filterable
            placeholder="可选，不连线则留空"
          />
        </n-form-item-gi>
        <n-form-item-gi label="示意连线标注">
          <n-input
            v-model:value="form.link_label"
            :disabled="!form.linked_device_id"
            placeholder="如：2×10G 上行 / WAN 专线"
          />
        </n-form-item-gi>
      </n-grid>

      <n-form-item label="快捷配色方案">
        <div class="color-preset-row">
          <button
            v-for="p in colorPresets"
            :key="p.label"
            type="button"
            class="preset-chip"
            :style="{ background: p.bg, borderColor: p.border, color: p.text }"
            @click="applyColorPreset(p)"
          >
            {{ p.label }}
          </button>
        </div>
      </n-form-item>

      <n-grid :cols="2" :x-gap="14">
        <n-form-item-gi label="宽度 (px)">
          <n-input-number v-model:value="form.width" :min="80" :max="900" :step="10" style="width: 100%" />
        </n-form-item-gi>
        <n-form-item-gi label="高度 (px)">
          <n-input-number v-model:value="form.height" :min="36" :max="600" :step="10" style="width: 100%" />
        </n-form-item-gi>
      </n-grid>
    </n-form>

    <template #footer>
      <div class="modal-footer-split">
        <div>
          <n-button v-if="annotationSession?.annotation" type="error" quaternary size="small" :loading="saving" @click="handleDelete">
            删除此标注
          </n-button>
        </div>
        <div style="display: flex; gap: 8px">
          <n-button @click="$emit('update:modelValue', false)">取消</n-button>
          <n-button type="primary" :loading="saving" @click="handleSubmit">保存</n-button>
        </div>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { reactive, ref, shallowRef, watch } from 'vue'
import {
  NModal,
  NForm,
  NFormItem,
  NFormItemGi,
  NGrid,
  NInput,
  NInputNumber,
  NSelect,
  NButton,
  useMessage
} from 'naive-ui'
import { api } from '@/api/client'
import { useWorkspaceStore, type WorkspaceProjectContext } from '@/stores/workspace'
import type { CanvasAnnotation, CanvasAnnotationKind } from '@/types/models'

const props = defineProps<{
  modelValue: boolean
  initialKind?: CanvasAnnotationKind
  initialX?: number
  initialY?: number
  editAnnotation?: CanvasAnnotation | null
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'saved'): void
}>()

const store = useWorkspaceStore()
const message = useMessage()
const saving = ref(false)

const kindOptions: { label: string; value: CanvasAnnotationKind }[] = [
  { label: '文字标注 (Text)', value: 'text' },
  { label: '区域说明框 (Zone Box)', value: 'box' },
  { label: '云端网络 (Cloud)', value: 'cloud' },
  { label: '互联网 (Internet)', value: 'internet' },
  { label: '运营商专线 (ISP)', value: 'isp' },
  { label: '客户现网 (Existing Net)', value: 'existing_net' }
]

const colorPresets = [
  { label: '默认云蓝', bg: '#eff6ff', border: '#3b82f6', text: '#1e3a8a' },
  { label: '警示琥珀', bg: '#fffbeb', border: '#f59e0b', text: '#92400e' },
  { label: '生态翠绿', bg: '#ecfdf5', border: '#10b981', text: '#065f46' },
  { label: '现网灰调', bg: '#f1f5f9', border: '#64748b', text: '#334155' },
  { label: '尊贵紫罗兰', bg: '#f5f3ff', border: '#8b5cf6', text: '#5b21b6' }
]

interface AnnotationSession {
  context: WorkspaceProjectContext
  annotation: CanvasAnnotation | null
  x: number
  y: number
}
const annotationSession = shallowRef<AnnotationSession | null>(null)
const canvasDeviceOptions = ref<{ label: string; value: string }[]>([])

function ownsSession(session: AnnotationSession): boolean {
  return annotationSession.value === session && props.modelValue && store.isProjectContextCurrent(session.context)
}

function closeSession() {
  annotationSession.value = null
  saving.value = false
  emit('update:modelValue', false)
}

const form = reactive<{
  kind: CanvasAnnotationKind
  title: string
  content: string
  width: number
  height: number
  bg_color: string
  border_color: string
  text_color: string
  linked_device_id: string | null
  link_label: string
}>({
  kind: 'text',
  title: '',
  content: '',
  width: 170,
  height: 54,
  bg_color: '#eff6ff',
  border_color: '#3b82f6',
  text_color: '#1e3a8a',
  linked_device_id: null,
  link_label: ''
})

function applyColorPreset(p: { bg: string; border: string; text: string }) {
  form.bg_color = p.bg
  form.border_color = p.border
  form.text_color = p.text
}

function defaultTitleForKind(kind: CanvasAnnotationKind): string {
  switch (kind) {
    case 'cloud':
      return '公有云 / MPLS 云'
    case 'internet':
      return 'Internet 互联网'
    case 'isp':
      return '运营商接入'
    case 'existing_net':
      return '客户现网区域'
    case 'box':
      return '区域说明框'
    default:
      return '备注说明'
  }
}

watch(
  () => props.modelValue,
  (open) => {
    if (!open) {
      annotationSession.value = null
      saving.value = false
      return
    }
    const context = store.captureProjectContext()
    if (!context) { closeSession(); return }
    const annotation = props.editAnnotation ? { ...props.editAnnotation } : null
    annotationSession.value = { context, annotation, x: props.initialX ?? 160, y: props.initialY ?? 120 }
    canvasDeviceOptions.value = store.devices.filter((d) => d.on_canvas)
      .map((d) => ({ label: `${d.hostname} (${d.model})`, value: d.id }))
    if (annotation) {
      const a = annotation
      form.kind = a.kind
      form.title = a.title
      form.content = a.content
      form.width = a.width || 160
      form.height = a.height || 60
      form.bg_color = a.bg_color || '#eff6ff'
      form.border_color = a.border_color || '#3b82f6'
      form.text_color = a.text_color || '#1e3a8a'
      form.linked_device_id = a.linked_device_id || null
      form.link_label = a.link_label || ''
    } else {
      const k = props.initialKind || 'text'
      form.kind = k
      form.title = defaultTitleForKind(k)
      form.content = ''
      form.width = k === 'box' ? 260 : 160
      form.height = k === 'box' ? 150 : k === 'text' ? 48 : 74
      form.bg_color = k === 'box' ? '#f8fafc' : '#eff6ff'
      form.border_color = k === 'existing_net' ? '#64748b' : '#3b82f6'
      form.text_color = '#0f172a'
      form.linked_device_id = null
      form.link_label = ''
    }
  },
  { immediate: true, flush: 'sync' }
)

watch(
  [() => store.projectEpoch, () => store.currentProject?.id, () => store.loadingProject],
  () => {
    const session = annotationSession.value
    if (session && !store.isProjectContextCurrent(session.context)) closeSession()
  },
  { flush: 'sync' }
)

async function handleSubmit() {
  const session = annotationSession.value
  if (!session || !ownsSession(session) || saving.value) return
  if (!form.title.trim() && !form.content.trim()) {
    message.warning('请填写标题或说明内容')
    return
  }
  saving.value = true
  try {
    const payload = {
      kind: form.kind,
      title: form.title.trim(),
      content: form.content.trim(),
      width: form.width,
      height: form.height,
      bg_color: form.bg_color,
      border_color: form.border_color,
      text_color: form.text_color,
      linked_device_id: form.linked_device_id || '',
      link_label: form.link_label.trim()
    }
    const pid = session.context.projectId
    if (session.annotation) {
      // Content edits are a partial patch. Coordinate writes belong to the
      // canvas queue and may have advanced since this session was opened.
      await api.updateAnnotation(pid, session.annotation.id, payload)
    } else {
      await api.createAnnotation(pid, { ...payload, x: session.x, y: session.y })
    }
    if (!ownsSession(session)) return
    await store.reloadProjectAll(pid)
    if (!ownsSession(session)) return
    message.success(session.annotation ? '已更新画布标注' : '已添加画布标注')
    emit('saved')
    closeSession()
  } catch (e: any) {
    if (ownsSession(session)) message.error(e.message)
  } finally {
    if (annotationSession.value === session) saving.value = false
  }
}

async function handleDelete() {
  const session = annotationSession.value
  if (!session?.annotation || !ownsSession(session) || saving.value) return
  saving.value = true
  try {
    await api.deleteAnnotation(session.context.projectId, session.annotation.id)
    if (!ownsSession(session)) return
    await store.reloadProjectAll(session.context.projectId)
    if (!ownsSession(session)) return
    emit('saved')
    message.success('已删除标注')
    closeSession()
  } catch (e: any) {
    if (ownsSession(session)) message.error(e.message)
  } finally {
    if (annotationSession.value === session) saving.value = false
  }
}
</script>

<style scoped>
.ann-notice {
  background: #eff6ff;
  border: 1px solid #bfdbfe;
  color: #1e3a8a;
  font-size: 12px;
  padding: 8px 12px;
  border-radius: 6px;
  margin-bottom: 14px;
}
.color-preset-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.preset-chip {
  border: 1.5px solid;
  border-radius: 6px;
  padding: 4px 10px;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}
.modal-footer-split {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
</style>
