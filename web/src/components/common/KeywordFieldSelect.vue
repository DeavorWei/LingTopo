<template>
  <n-tooltip trigger="hover">
    <template #trigger>
      <n-select
        :value="value" :options="options" :clearable="false" size="small"
        filterable show-on-focus class="keyword-field-select"
        :input-props="{ 'aria-label': '匹配字段', role: 'combobox', 'aria-expanded': menuOpen, 'aria-controls': menuId, 'aria-autocomplete': 'list' }"
        :menu-props="{ id: menuId, role: 'listbox' }"
        @update:show="menuOpen = $event"
        @update:value="emit('update:value', $event)"
      />
    </template>
    全部可搜索字段在各独立字段间取 OR，不拼接；选择具体字段后只匹配该字段。正则 ^ 和 $ 在每个字段内生效，标签逐项匹配。
  </n-tooltip>
</template>

<script setup lang="ts" generic="S extends KeywordScope">
import { computed, ref, useId } from 'vue'
import { NSelect, NTooltip } from 'naive-ui'
import { keywordFieldOptions, type KeywordScope, type KeywordFieldFor } from '@/utils/keyword_fields'
const props = defineProps<{ scope: S; value: KeywordFieldFor<S> }>()
const emit = defineEmits<{ (event: 'update:value', value: KeywordFieldFor<S>): void }>()
const options = computed(() => keywordFieldOptions[props.scope].map((option) => ({ ...option })))
// Public Select props forward Tab focus to the named input, not its unnamed wrapper.
const menuOpen = ref(false)
const menuId = useId()
</script>

<style scoped>
.keyword-field-select { width: 140px; flex: 0 0 140px; }
@media (max-width: 600px) {
  .keyword-field-select { width: 126px; flex-basis: 126px; }
}
</style>
