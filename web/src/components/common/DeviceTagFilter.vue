<template>
  <n-select
    class="device-tag-filter"
    :value="modelValue"
    :options="filterOptions"
    :size="size"
    :disabled="disabled"
    :placeholder="placeholder"
    :render-tag="renderTag"
    multiple filterable clearable
    :max-tag-count="2"
    @update:value="(value: string[]) => emit('update:modelValue', value)"
  >
    <template #header>
      <div class="device-tag-filter-header">
        <span class="device-tag-filter-mode-lbl">匹配</span>
        <n-radio-group :value="mode" :disabled="disabled" size="small" @update:value="updateMode">
          <n-radio-button value="any">任一</n-radio-button>
          <n-radio-button value="all">同时</n-radio-button>
          <n-radio-button value="exclude">排除</n-radio-button>
        </n-radio-group>
      </div>
    </template>
  </n-select>
</template>

<script setup lang="ts">
import { computed, h } from 'vue'
import { NSelect, NRadioGroup, NRadioButton, NTag, type SelectRenderTag } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import type { TagFilterMode } from '@/types/models'
import { matchesDeviceTags, UNTAGGED_TAG, type DeviceTagOption } from '@/utils/device_tags'
import { tagBadgeColors } from '@/utils/tag_palette'

const props = withDefaults(defineProps<{
  modelValue: string[]
  mode?: TagFilterMode
  options: DeviceTagOption[]
  size?: 'small' | 'medium' | 'large'
  disabled?: boolean
  placeholder?: string
  useProjectColors?: boolean
}>(), { mode: 'any', size: 'small', disabled: false, placeholder: '按设备标签筛选', useProjectColors: true })
const emit = defineEmits<{
  (e: 'update:modelValue', value: string[]): void
  (e: 'update:mode', mode: TagFilterMode): void
}>()
const store = useWorkspaceStore()
const renderTag: SelectRenderTag = ({ option, handleClose }) => {
  const value = String(option.value ?? '')
  const isUntagged = value === UNTAGGED_TAG
  const color = isUntagged
    ? { color: '#f1f5f9', textColor: '#475569', borderColor: '#cbd5e1' }
    : tagBadgeColors(value, props.useProjectColors ? store.projectSettings.tag_colors : {})
  const text = isUntagged ? '未打标签' : String(option.label ?? value)
  return h(NTag, {
    size: props.size,
    round: true,
    closable: !props.disabled,
    color,
    onClose: (event: MouseEvent) => { event.stopPropagation(); handleClose() }
  }, { default: () => text })
}
const filterOptions = computed(() => {
  const supplied = props.options.find((option) => option.value === UNTAGGED_TAG)
  const count = supplied?.count ?? store.devices.filter((device) => matchesDeviceTags(device.tags, [UNTAGGED_TAG])).length
  return [
    { label: '🏷️ 未打标签 (' + count + ')', value: UNTAGGED_TAG },
    ...props.options.filter((option) => option.value !== UNTAGGED_TAG).map((option) => ({
      label: option.count === undefined ? option.label : option.label + ' (' + option.count + ')',
      value: option.value
    }))
  ]
})
function updateMode(value: string | number | boolean) {
  if (value === 'any' || value === 'all' || value === 'exclude') emit('update:mode', value)
}
</script>

<style scoped>
.device-tag-filter { min-width: 180px; }
.device-tag-filter-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.device-tag-filter-mode-lbl {
  font-size: 11.5px;
  color: var(--lt-text-muted, #64748b);
  white-space: nowrap;
}
</style>
