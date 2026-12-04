<template>
  <n-modal
    :show="modelValue"
    preset="card"
    title="全局默认工程图签设置（新建工程自动继承）"
    style="width: min(680px, 92vw)"
    :mask-closable="false"
    @update:show="$emit('update:modelValue', $event)"
  >
    <n-spin :show="loading">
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
          <n-form-item-gi label="单位 Logo 图片（≤ 512KB PNG/JPG）">
            <div class="logo-row">
              <n-button size="small" secondary @click="logoInputRef?.click()">上传 Logo</n-button>
              <n-button v-if="form.logo_data_url" size="small" text type="error" @click="form.logo_data_url = ''">
                清除
              </n-button>
              <img v-if="form.logo_data_url" :src="form.logo_data_url" class="logo-preview" alt="logo" />
              <input
                ref="logoInputRef"
                type="file"
                accept="image/png,image/jpeg,image/webp"
                style="display: none"
                @change="onLogoSelected"
              />
            </div>
          </n-form-item-gi>
        </n-grid>
      </n-form>
    </n-spin>

    <template #footer>
      <div class="modal-footer-end">
        <n-button @click="$emit('update:modelValue', false)">取消</n-button>
        <n-button type="primary" :loading="saving" @click="saveGlobal">保存为全局默认图签</n-button>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, reactive, watch } from 'vue'
import { NModal, NSpin, NForm, NFormItemGi, NGrid, NInput, NButton, useMessage } from 'naive-ui'
import { api } from '@/api/client'
import type { TitleBlockConfig } from '@/types/models'

const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'saved', cfg: TitleBlockConfig): void
}>()

const message = useMessage()
const loading = ref(false)
const saving = ref(false)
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
    if (!open) return
    loading.value = true
    try {
      const cfg = await api.getGlobalTitleBlock()
      form.company = cfg.company || ''
      form.designer = cfg.designer || ''
      form.reviewer = cfg.reviewer || ''
      form.approver = cfg.approver || ''
      form.drawing_title = cfg.drawing_title || ''
      form.drawing_no = cfg.drawing_no || ''
      form.date = cfg.date || ''
      form.logo_data_url = cfg.logo_data_url || ''
    } catch (e: any) {
      message.error(e?.message || '读取全局默认图签失败')
    } finally {
      loading.value = false
    }
  },
  { immediate: true }
)

function onLogoSelected(ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  if (file.size > 512 * 1024) {
    message.warning('Logo 图片体积不能超过 512KB')
    return
  }
  const reader = new FileReader()
  reader.onload = () => {
    if (typeof reader.result === 'string') {
      form.logo_data_url = reader.result
    }
  }
  reader.readAsDataURL(file)
}

async function saveGlobal() {
  saving.value = true
  try {
    const saved = await api.saveGlobalTitleBlock({ ...form })
    emit('saved', saved)
    emit('update:modelValue', false)
    message.success('全局默认工程图签已保存（新建项目将自动继承）')
  } catch (e: any) {
    message.error(e?.message || '保存全局默认图签失败')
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
