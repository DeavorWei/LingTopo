<template>
  <n-modal
    :show="modelValue"
    preset="card"
    title="全局默认工程图签设置（新建工程自动继承）"
    style="width: min(680px, 92vw)"
    :mask-closable="false"
    @update:show="$emit('update:modelValue', $event)"
  >
    <n-spin :show="loadingData">
      <n-form :model="form" label-placement="top" size="small">
        <n-grid :cols="2" :x-gap="14">
          <n-form-item-gi label="承建/设计单位名称">
            <n-input v-model:value="form.company" placeholder="如：某某系统集成有限公司" />
          </n-form-item-gi>
          <n-form-item-gi label="图纸默认标题">
            <n-input v-model:value="form.drawing_title" placeholder="如：核心网物理拓扑图" />
          </n-form-item-gi>
          <n-form-item-gi label="图号 (Drawing No.)">
            <n-input v-model:value="form.drawing_no" placeholder="如：NET-LLD-001" />
          </n-form-item-gi>
          <n-form-item-gi label="出图日期（留空则自动使用当天）">
            <n-input v-model:value="form.date" placeholder="YYYY-MM-DD" />
          </n-form-item-gi>
          <n-form-item-gi label="默认设计人 (Designer)">
            <n-input v-model:value="form.designer" placeholder="姓名" />
          </n-form-item-gi>
          <n-form-item-gi label="默认校核人 (Reviewer)">
            <n-input v-model:value="form.reviewer" placeholder="姓名" />
          </n-form-item-gi>
          <n-form-item-gi label="默认审核/批准人 (Approver)">
            <n-input v-model:value="form.approver" placeholder="姓名" />
          </n-form-item-gi>
          <n-form-item-gi label="单位 Logo 图片（≤ 512KB PNG/JPG/WebP）">
            <div class="logo-row">
              <n-button size="small" secondary @click="logoInputRef?.click()">上传 Logo</n-button>
              <n-button v-if="form.logo_data_url" size="small" text type="error" @click="removeLogo">
                清除
              </n-button>
              <img v-if="form.logo_data_url" :src="form.logo_data_url" class="logo-preview" alt="logo" />
              <input
                ref="logoInputRef"
                type="file"
                accept="image/png,image/jpeg,image/webp"
                style="display: none"
                @change="onLogoFileChange"
              />
            </div>
          </n-form-item-gi>
        </n-grid>
      </n-form>
    </n-spin>

    <template #footer>
      <div class="modal-footer-end">
        <n-button @click="$emit('update:modelValue', false)">取消</n-button>
        <n-button type="primary" :loading="saving" :disabled="loadingData || saving || !dataReady" @click="saveGlobal">保存为全局默认图签</n-button>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, reactive, watch, onBeforeUnmount } from 'vue'
import { NModal, NSpin, NForm, NFormItemGi, NGrid, NInput, NButton, useMessage } from 'naive-ui'
import { api } from '@/api/client'
import type { TitleBlockConfig } from '@/types/models'

const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'saved', cfg: TitleBlockConfig): void
}>()

const message = useMessage()
const loadingData = ref(false)
const saving = ref(false)
const dataReady = ref(false)
let loadSeq = 0
let logoSeq = 0
const logoInputRef = ref<HTMLInputElement | null>(null)

const form = reactive<TitleBlockConfig>({
  company: '',
  designer: '',
  reviewer: '',
  approver: '',
  drawing_title: '',
  drawing_no: '',
  date: '',
  logo_data_url: ''
})

watch(
  () => props.modelValue,
  async (open) => {
    const seq = ++loadSeq
    dataReady.value = false
    loadingData.value = open
    if (!open) return
    const isCurrent = () => props.modelValue && seq === loadSeq
    try {
      const cfg = await api.getGlobalTitleBlock()
      if (!isCurrent()) return
      form.company = cfg.company || ''
      form.designer = cfg.designer || ''
      form.reviewer = cfg.reviewer || ''
      form.approver = cfg.approver || ''
      form.drawing_title = cfg.drawing_title || ''
      form.drawing_no = cfg.drawing_no || ''
      form.date = cfg.date || ''
      form.logo_data_url = cfg.logo_data_url || ''
      dataReady.value = true
    } catch (e: any) {
      if (isCurrent()) message.error(e?.message || '读取全局默认图签失败')
    } finally {
      if (isCurrent()) loadingData.value = false
    }
  },
  { immediate: true, flush: 'sync' }
)

onBeforeUnmount(() => { ++loadSeq })

function removeLogo() {
  ++logoSeq
  form.logo_data_url = ''
}

function onLogoFileChange(ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  const seq = ++logoSeq
  const session = loadSeq
  if (!file || !props.modelValue || loadingData.value || !dataReady.value) return
  const isCurrent = () => props.modelValue && session === loadSeq && seq === logoSeq
  if (!['image/png', 'image/jpeg', 'image/webp'].includes(file.type)) {
    message.warning('Logo 仅支持 PNG、JPG 或 WebP 图片')
    return
  }
  if (file.size > 512 * 1024) {
    message.warning('Logo 图片体积不能超过 512KB')
    return
  }
  const reader = new FileReader()
  reader.onload = () => {
    if (!isCurrent()) return
    if (typeof reader.result !== 'string' || !/^data:image\/(png|jpeg|webp);base64,/i.test(reader.result)) {
      message.warning('Logo 图片格式无效')
      return
    }
    form.logo_data_url = reader.result
  }
  reader.onerror = () => {
    if (isCurrent()) message.error('读取 Logo 图片失败，请重试')
  }
  reader.readAsDataURL(file)
}

async function saveGlobal() {
  if (loadingData.value || saving.value) return
  if (!props.modelValue || !dataReady.value) return
  const seq = loadSeq
  const isCurrent = () => props.modelValue && seq === loadSeq
  saving.value = true
  try {
    const saved = await api.saveGlobalTitleBlock({ ...form })
    if (!isCurrent()) return
    emit('saved', saved)
    emit('update:modelValue', false)
    message.success('全局默认工程图签已保存（新建项目将自动继承）')
  } catch (e: any) {
    if (isCurrent()) message.error(e?.message || '保存全局默认图签失败')
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.logo-row {
  display: flex;
  align-items: center;
  gap: 8px;
}
.logo-preview {
  height: 28px;
  max-width: 110px;
  object-fit: contain;
  border: 1px solid #e2e8f0;
  border-radius: 4px;
  padding: 2px;
}
.modal-footer-end {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>
