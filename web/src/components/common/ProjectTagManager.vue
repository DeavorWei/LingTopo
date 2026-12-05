<template>
  <n-modal :show="show" preset="card" title="项目标签管理" style="width: min(760px, 94vw)" :mask-closable="!busy" @update:show="(value: boolean) => emit('update:show', value)">
    <p class="tag-manager-hint">重命名会同步更新所有设备和拓扑视图；移除标签会保留设备。</p>
    <n-empty v-if="options.length === 0" description="当前项目还没有设备标签" />
    <div v-for="option in options" :key="(session?.sequence || 0) + ':' + option.value" class="tag-manager-row">
      <div class="tag-manager-summary"><device-tag-badges :tags="[option.value]" /><span>{{ option.count }} 台设备</span></div>
      <div class="tag-manager-rename">
        <n-input v-model:value="names[option.value]" :disabled="busy" size="small" placeholder="标签名称" :aria-label="'重命名 ' + option.label" />
        <n-button size="small" :disabled="busy || !names[option.value]?.trim() || names[option.value] === option.value" @click="renameTag(option.value)">重命名</n-button>
      </div>
      <div class="tag-manager-color">
        <n-color-picker v-model:value="colors[option.value]" :disabled="busy" :show-alpha="false" :modes="['hex']" :swatches="[...TAG_PALETTE]" size="small" />
        <n-button size="small" :disabled="busy" @click="saveColor(option.value)">保存配色</n-button>
        <n-button size="small" quaternary :disabled="busy" @click="saveColor(option.value, true)">默认色</n-button>
      </div>
      <n-popconfirm :disabled="busy" @positive-click="removeTag(option.value)">
        <template #trigger><n-button size="small" type="error" tertiary :disabled="busy">移除</n-button></template>
        从所有设备移除「{{ option.label }}」标签？设备会保留。
      </n-popconfirm>
    </div>
    <template #footer><div class="modal-footer-end"><n-button :disabled="busy" @click="emit('update:show', false)">关闭</n-button></div></template>
  </n-modal>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { NModal, NEmpty, NInput, NButton, NColorPicker, NPopconfirm, useMessage } from 'naive-ui'
import { api } from '@/api/client'
import { useWorkspaceStore } from '@/stores/workspace'
import { normalizeDeviceTags, projectTagOptions } from '@/utils/device_tags'
import { getTagColor, TAG_PALETTE } from '@/utils/tag_palette'
import DeviceTagBadges from './DeviceTagBadges.vue'

const props = defineProps<{ show: boolean }>()
const emit = defineEmits<{ (e: 'update:show', value: boolean): void }>()
const store = useWorkspaceStore()
const message = useMessage()
const options = computed(() => projectTagOptions(store.devices))
const busy = ref(false)
const names = ref<Record<string, string>>({})
const colors = ref<Record<string, string>>({})
let sequence = 0
const session = shallowRef<{ sequence: number; context: NonNullable<ReturnType<typeof store.captureProjectContext>> } | null>(null)

function resetDrafts() {
  names.value = Object.fromEntries(options.value.map((option) => [option.value, option.value]))
  colors.value = Object.fromEntries(options.value.map((option) => [option.value, getTagColor(option.value, store.projectSettings.tag_colors)]))
}
watch(() => [props.show, store.currentProject?.id, store.loadingProject] as const, () => {
  const context = props.show ? store.captureProjectContext() : null
  session.value = context ? { sequence: ++sequence, context } : null
  busy.value = false
  resetDrafts()
}, { immediate: true, flush: 'sync' })

onBeforeUnmount(() => { session.value = null })

async function runAction(action: (pid: string) => Promise<unknown>, success: string) {
  const owner = session.value
  const isCurrent = () => Boolean(owner && session.value === owner && store.isProjectContextCurrent(owner.context))
  if (!owner || busy.value || !isCurrent()) return
  busy.value = true
  try {
    await action(owner.context.projectId)
    if (!isCurrent()) return
    await store.reloadByScopes(owner.context.projectId, ['project', 'devices', 'canvas'])
    if (!isCurrent()) return
    resetDrafts()
    message.success(success)
  } catch (cause) {
    if (isCurrent()) message.error(cause instanceof Error ? cause.message : '标签操作失败')
  } finally {
    if (isCurrent()) busy.value = false
  }
}

async function renameTag(oldTag: string) {
  let newTag: string
  try {
    newTag = normalizeDeviceTags([names.value[oldTag] || ''])[0] || ''
    if (!newTag) throw new Error('标签名称不能为空')
  } catch (cause) {
    message.warning(cause instanceof Error ? cause.message : '标签名称不正确')
    return
  }
  if (newTag === oldTag) return
  await runAction((pid) => api.renameProjectTag(pid, oldTag, newTag), '标签已重命名')
}
async function removeTag(tag: string) {
  await runAction((pid) => api.removeProjectTag(pid, tag), '标签已从所有设备移除')
}
async function saveColor(tag: string, reset = false) {
  const color = colors.value[tag]
  if (!reset && (!color || !/^#(?:[\da-f]{3}|[\da-f]{6})$/i.test(color))) {
    message.warning('请选择有效的十六进制颜色')
    return
  }
  const entries = Object.entries(store.projectSettings.tag_colors || {}).filter(([name]) => name.trim().toLowerCase() !== tag.trim().toLowerCase())
  const tagColors = Object.fromEntries(reset ? entries : [...entries, [tag, color!]])
  await runAction((pid) => api.updateProjectSettings(pid, { tag_colors: tagColors }), '标签配色已更新')
}
</script>

<style scoped>
.tag-manager-hint { margin: 0 0 16px; color: var(--text-color-2, #64748b); font-size: 13px; }
.tag-manager-row { display: grid; grid-template-columns: 1fr auto; gap: 10px; padding: 14px 0; border-bottom: 1px solid var(--border-color, #e2e8f0); }
.tag-manager-summary { display: flex; align-items: center; gap: 10px; font-size: 12px; color: var(--text-color-2, #64748b); }
.tag-manager-rename, .tag-manager-color { display: flex; align-items: center; gap: 6px; }
.tag-manager-rename { grid-column: 1; }
.tag-manager-color { grid-column: 1; }
.tag-manager-color :deep(.n-color-picker) { width: 100px; }
.tag-manager-row > :last-child { grid-column: 2; grid-row: 1 / 4; align-self: center; }
</style>
