<template>
  <div class="device-tag-input">
    <n-select
      :value="modelValue"
      :options="selectOptions"
      :size="size"
      :disabled="disabled"
      :placeholder="placeholder"
      :on-create="createTag"
      :render-tag="renderTag"
      :status="error ? 'error' : undefined"
      multiple filterable tag clearable
      @update:value="updateTags"
    />
    <div v-if="error" class="device-tag-error" role="alert">{{ error }}</div>
  </div>
</template>

<script setup lang="ts">
import { computed, h, ref, watch } from 'vue'
import { NSelect, NTag, type SelectRenderTag } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import { normalizeDeviceTags, type DeviceTagOption } from '@/utils/device_tags'
import { tagBadgeColors } from '@/utils/tag_palette'

const props = withDefaults(defineProps<{
  modelValue: string[]
  options: DeviceTagOption[]
  size?: 'small' | 'medium' | 'large'
  disabled?: boolean
  placeholder?: string
}>(), { size: 'small', disabled: false, placeholder: '选择已有标签，或输入新标签后回车' })
const emit = defineEmits<{ (e: 'update:modelValue', value: string[]): void }>()
const store = useWorkspaceStore()
const error = ref('')
const renderTag: SelectRenderTag = ({ option, handleClose }) => {
  const tag = String(option.value ?? '')
  return h(NTag, {
    size: props.size, round: true, closable: !props.disabled,
    color: tagBadgeColors(tag, store.projectSettings.tag_colors),
    onClose: (event: MouseEvent) => { event.stopPropagation(); handleClose() }
  }, { default: () => tag })
}
const selectOptions = computed(() => props.options.map(({ label, value }) => ({ label, value })))
watch(() => props.modelValue, () => { error.value = '' })

function createTag(raw: string) {
  // Keep the raw value until updateTags validates it (including trailing controls).
  return { label: raw.trim(), value: raw }
}

function updateTags(values: string[]) {
  try {
    const tags = normalizeDeviceTags(values)
    error.value = ''
    emit('update:modelValue', tags)
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '标签格式不正确'
  }
}
</script>

<style scoped>
.device-tag-input { width: 100%; min-width: 0; }
.device-tag-error { margin-top: 4px; color: #d03050; font-size: 12px; }
</style>
