<template>
  <span class="device-tag-badges">
    <n-tag v-for="tag in visibleTags" :key="tag.toLowerCase()" size="small" round :color="tagBadgeColors(tag, useProjectColors ? store.projectSettings.tag_colors : {})">{{ tag }}</n-tag>
    <n-tooltip v-if="hiddenTags.length > 0">
      <template #trigger><n-tag size="small" round :bordered="false" class="device-tag-overflow">+{{ hiddenTags.length }}</n-tag></template>
      {{ normalizedTags.join('、') }}
    </n-tooltip>
    <span v-if="normalizedTags.length === 0" class="device-tag-empty">—</span>
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { NTag, NTooltip } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import { tagBadgeColors } from '@/utils/tag_palette'

const props = withDefaults(defineProps<{ tags?: string[]; max?: number; useProjectColors?: boolean }>(), { max: 2, useProjectColors: true })
const store = useWorkspaceStore()
const normalizedTags = computed(() => {
  const seen = new Set<string>()
  return (props.tags || []).map((tag) => tag.trim()).filter((tag) => {
    const key = tag.toLowerCase()
    if (!tag || seen.has(key)) return false
    seen.add(key)
    return true
  })
})
const limit = computed(() => Math.max(0, Math.floor(props.max)))
const visibleTags = computed(() => normalizedTags.value.slice(0, limit.value))
const hiddenTags = computed(() => normalizedTags.value.slice(limit.value))
</script>

<style scoped>
.device-tag-badges { display: inline-flex; flex-wrap: wrap; align-items: center; gap: 4px; max-width: 100%; }
.device-tag-badges :deep(.n-tag__content) { max-width: 180px; overflow: hidden; text-overflow: ellipsis; }
.device-tag-overflow { cursor: help; }
.device-tag-empty { color: var(--lt-text-muted, #94a3b8); }
</style>
