<template>
  <n-modal
    :show="visible"
    preset="card"
    :title="`批量修改选中的 ${linkIds.length} 条连线属性`"
    style="width: min(680px, 94vw)"
    :mask-closable="false"
    @update:show="onModalShow"
  >
    <n-form :disabled="applying" label-placement="top" size="small" @submit.prevent>
      <div class="modal-sec-tip">仅勾选修改的字段才会更新；未勾选字段保持原值。</div>
      <n-grid :cols="2" :x-gap="12">
        <n-form-item-gi label="链路用途">
          <div class="chk-field">
            <n-checkbox v-model:checked="patch.applyUsage" />
            <n-select
              v-model:value="patch.usage"
              :disabled="!patch.applyUsage"
              :options="usageOptions"
              style="flex: 1"
            />
          </div>
        </n-form-item-gi>
        <n-form-item-gi label="逻辑组 / 聚合号">
          <div class="chk-field">
            <n-checkbox v-model:checked="patch.applyGroup" />
            <n-input
              v-model:value="patch.group"
              :disabled="!patch.applyGroup"
              placeholder="如 Eth-Trunk10（留空清空）"
              clearable
              style="flex: 1"
            />
          </div>
        </n-form-item-gi>
      </n-grid>
      <n-form-item label="备注">
        <div class="chk-field">
          <n-checkbox v-model:checked="patch.applyRemark" />
          <n-input
            v-model:value="patch.remark"
            :disabled="!patch.applyRemark"
            placeholder="选填（留空清空）"
            clearable
            style="flex: 1"
          />
        </div>
      </n-form-item>
      <n-form-item label="链路标签">
        <div class="tag-patch-row">
          <n-checkbox v-model:checked="patch.applyTags" />
          <n-select
            v-model:value="patch.tagOp"
            :disabled="!patch.applyTags"
            :options="tagOpOptions"
            style="width: 142px"
          />
          <n-select
            v-model:value="patch.tags"
            :disabled="!patch.applyTags"
            multiple
            filterable
            tag
            clearable
            :options="linkTagOptions"
            placeholder="选择或输入链路标签"
            style="flex: 1; min-width: 200px"
          />
        </div>
        <div class="tag-patch-hint">替换时留空会清空所选链路的标签；追加/移除需至少选择一个标签</div>
      </n-form-item>
      <n-form-item label="部件与光模块 / 光纤介质">
        <div class="chk-field">
          <n-checkbox v-model:checked="patch.applyMedia">
            <strong>批量替换部件与光模块 / 光纤介质</strong>
          </n-checkbox>
        </div>
      </n-form-item>
      <n-grid v-if="patch.applyMedia" :cols="2" :x-gap="12">
        <n-form-item-gi label="部件类别">
          <n-select v-model:value="patch.partCategory" :options="partCategoryOptions" />
        </n-form-item-gi>
        <n-form-item-gi label="光纤/线缆类型">
          <n-select
            v-model:value="patch.fiberType"
            :options="fiberDictOptions"
            filterable
            :tag="!isFiberRestricted"
          />
        </n-form-item-gi>
        <n-form-item-gi label="源端模块型号">
          <n-select
            v-model:value="patch.srcOptic"
            :disabled="!needsOptic"
            :options="opticOptions"
            filterable
            :tag="!store.projectOpticScopeRestricted"
            clearable
          />
        </n-form-item-gi>
        <n-form-item-gi label="目的端模块型号">
          <n-select
            v-model:value="patch.dstOptic"
            :disabled="!needsOptic"
            :options="opticOptions"
            filterable
            :tag="!store.projectOpticScopeRestricted"
            clearable
          />
        </n-form-item-gi>
      </n-grid>
    </n-form>
    <template #footer>
      <div class="modal-footer-end">
        <n-button size="small" @click="closeSession">取消</n-button>
        <n-button size="small" type="primary" :loading="applying" @click="submitBatch(false)">
          确认批量修改
        </n-button>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, shallowRef, reactive, computed, watch, onBeforeUnmount } from 'vue'
import {
  NModal,
  NForm,
  NFormItem,
  NFormItemGi,
  NGrid,
  NSelect,
  NCheckbox,
  NInput,
  NButton,
  useMessage,
  useDialog,
  useNotification
} from 'naive-ui'
import { useWorkspaceStore, type WorkspaceProjectContext } from '@/stores/workspace'
import { api } from '@/api/client'
import type { BatchUpdateLinkAttributesRequest, LinkUsageType } from '@/types/models'

const DEFAULT_OPTIC_MODEL = '10G-SFP+-LR (单模10km)'
const DEFAULT_FIBER_TYPE = 'LC-LC OS2单模双芯光纤'

const props = defineProps<{
  modelValue: boolean
  linkIds: string[]
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'applied'): void
}>()

const store = useWorkspaceStore()
const message = useMessage()
const dialog = useDialog()
const notification = useNotification()

const applying = ref(false)
const batchSession = shallowRef<WorkspaceProjectContext | null>(null)
const formRevision = ref(0)

const patch = reactive({
  applyUsage: false,
  usage: 'normal' as LinkUsageType,
  applyGroup: false,
  group: '',
  applyRemark: false,
  remark: '',
  applyTags: false,
  tagOp: 'append' as 'append' | 'remove' | 'replace',
  tags: [] as string[],
  applyMedia: false,
  partCategory: 'optic_fiber',
  srcOptic: DEFAULT_OPTIC_MODEL,
  dstOptic: DEFAULT_OPTIC_MODEL,
  fiberType: DEFAULT_FIBER_TYPE
})

const usageOptions: { label: string; value: LinkUsageType }[] = [
  { label: '常规业务互联 (normal)', value: 'normal' },
  { label: 'peer-link', value: 'peer-link' },
  { label: 'dad', value: 'dad' },
  { label: 'stack-link', value: 'stack-link' },
  { label: '带外管理 (mgmt)', value: 'mgmt' },
  { label: 'Console (console)', value: 'console' }
]
const tagOpOptions = [
  { label: '追加标签', value: 'append' },
  { label: '移除标签', value: 'remove' },
  { label: '替换为所选标签', value: 'replace' }
]
const partCategoryOptions = [
  { label: '光模块 + 光纤跳线', value: 'optic_fiber' },
  { label: '光电模块 + 网线', value: 'copper_module' },
  { label: 'DAC 高速直连铜缆', value: 'dac' },
  { label: 'AOC 有源光缆', value: 'aoc' },
  { label: '专用堆叠电缆', value: 'stack_cable' },
  { label: '内置电口网线', value: 'rj45_cable' }
]

const visible = computed(() => props.modelValue && !!batchSession.value)
const hasAnyPatch = computed(
  () => patch.applyUsage || patch.applyGroup || patch.applyRemark || patch.applyTags || patch.applyMedia
)
const needsOptic = computed(
  () => patch.partCategory === 'optic_fiber' || patch.partCategory === 'copper_module'
)
const isFiberRestricted = computed(
  () => store.projectOpticScopeRestricted && patch.partCategory === 'optic_fiber'
)
const opticOptions = computed(() => store.projectOpticModules.map((m) => ({ label: m.model, value: m.model })))
const fiberDictOptions = computed(() => {
  if (!isFiberRestricted.value) {
    return store.fiberTypes.map((f) => ({ label: f.name, value: f.name }))
  }
  return store.fiberTypes
    .filter((f) => (f.fiber_mode === 'MM' || f.fiber_mode === 'SM') && store.isOpticalFiberAllowedInProject(f.name, patch.srcOptic || undefined))
    .map((f) => ({ label: f.name, value: f.name }))
})
const linkTagOptions = computed(() => {
  const seen = new Map<string, string>()
  for (const link of store.links) {
    for (const raw of link.tags || []) {
      const tag = raw.trim()
      if (!tag) continue
      const key = tag.toLowerCase()
      if (!seen.has(key)) seen.set(key, tag)
    }
  }
  return [...seen.values()].sort((a, b) => a.localeCompare(b, 'zh-CN')).map((tag) => ({ label: tag, value: tag }))
})

function syncRestrictedBatchMediaDefaults() {
  if (!store.projectOpticScopeRestricted) return
  if (patch.partCategory === 'optic_fiber' || patch.partCategory === 'copper_module') {
    const allowedOptics = store.projectOpticModules.map((m) => m.model)
    if (patch.srcOptic && !store.isOpticModelAllowedInProject(patch.srcOptic)) {
      patch.srcOptic = allowedOptics[0] || ''
    }
    if (patch.dstOptic && !store.isOpticModelAllowedInProject(patch.dstOptic)) {
      patch.dstOptic = allowedOptics[0] || ''
    }
  }
  if (patch.partCategory === 'optic_fiber') {
    const allowedFibers = fiberDictOptions.value.map((o) => o.value)
    if (!allowedFibers.includes(patch.fiberType)) {
      patch.fiberType = allowedFibers[0] || ''
    }
  }
}

watch(
  [() => patch.partCategory, () => patch.srcOptic, () => store.projectOpticScopeRestricted],
  () => syncRestrictedBatchMediaDefaults()
)
watch(patch, () => { ++formRevision.value }, { deep: true, flush: 'sync' })

function ownsSession(session: WorkspaceProjectContext) {
  return batchSession.value === session && store.isProjectContextCurrent(session)
}

function closeSession() {
  batchSession.value = null
  applying.value = false
  emit('update:modelValue', false)
}

function onModalShow(value: boolean) {
  if (!value) { closeSession(); return }
  emit('update:modelValue', true)
}

function resetFields() {
  patch.applyUsage = false
  patch.usage = 'normal'
  patch.applyGroup = false
  patch.group = ''
  patch.applyRemark = false
  patch.remark = ''
  patch.applyTags = false
  patch.tagOp = 'append'
  patch.tags = []
  patch.applyMedia = false
  patch.partCategory = 'optic_fiber'
  patch.srcOptic = DEFAULT_OPTIC_MODEL
  patch.dstOptic = DEFAULT_OPTIC_MODEL
  patch.fiberType = DEFAULT_FIBER_TYPE
  syncRestrictedBatchMediaDefaults()
}

watch(
  () => props.modelValue,
  (open) => {
    if (!open) {
      batchSession.value = null
      applying.value = false
      return
    }
    const session = store.captureProjectContext()
    if (!session) { closeSession(); return }
    batchSession.value = session
    applying.value = false
    resetFields()
  },
  { immediate: true, flush: 'sync' }
)

watch(
  [() => store.projectEpoch, () => store.currentProject?.id, () => store.loadingProject],
  () => {
    const session = batchSession.value
    if (session && !store.isProjectContextCurrent(session)) closeSession()
  },
  { flush: 'sync' }
)

function buildPayload(ids: string[], tags: string[], forceOverride: boolean): BatchUpdateLinkAttributesRequest {
  const payload: BatchUpdateLinkAttributesRequest = {
    link_ids: ids,
    force_override: forceOverride
  }
  if (patch.applyUsage) payload.link_usage = patch.usage
  if (patch.applyGroup) payload.link_group = patch.group.trim()
  if (patch.applyRemark) payload.remark = patch.remark.trim()
  if (patch.applyTags) {
    payload.tag_op = patch.tagOp
    payload.tags = tags
  }
  if (patch.applyMedia) {
    payload.update_media = true
    payload.part_category = patch.partCategory
    payload.src_optic_type = needsOptic.value ? (patch.srcOptic || '') : ''
    payload.dst_optic_type = needsOptic.value ? (patch.dstOptic || '') : ''
    payload.fiber_type = patch.fiberType || ''
  }
  return payload
}

function openForceConfirm(session: WorkspaceProjectContext, errText: string) {
  const retrySession = session
  const retryIds = [...props.linkIds]
  const retryRevision = formRevision.value
  let retried = false
  dialog.warning({
    title: '批量介质一致性校验拦截',
    content: `${errText}\n\n若确认全部按此特殊组合下发，可点击「强制应用并备注」。`,
    positiveText: '强制应用并备注',
    negativeText: '返回调整',
    onPositiveClick: () => {
      if (retried) return
      if (!ownsSession(retrySession) || applying.value || !props.modelValue) return
      const currentIds = props.linkIds
      if (currentIds.length !== retryIds.length || currentIds.some((id, i) => id !== retryIds[i])) return
      if (formRevision.value !== retryRevision) return
      retried = true
      return submitBatch(true)
    }
  })
}

async function submitBatch(forceOverride = false) {
  const session = batchSession.value
  if (!session || !ownsSession(session) || applying.value || !props.modelValue) return
  const ids = [...props.linkIds]
  if (ids.length === 0) {
    message.warning('请先选择要修改的连线')
    return
  }
  if (!hasAnyPatch.value) {
    message.warning('请至少勾选一项要批量修改的属性')
    return
  }
  let trimmedTags: string[] = []
  if (patch.applyTags) {
    trimmedTags = patch.tags.map((tag) => tag.trim()).filter(Boolean)
    if (patch.tagOp !== 'replace' && trimmedTags.length === 0) {
      message.warning(patch.tagOp === 'append' ? '请选择要追加的链路标签' : '请选择要移除的链路标签')
      return
    }
  }
  const payload = buildPayload(ids, trimmedTags, forceOverride)
  applying.value = true
  try {
    const res = await api.batchUpdateLinkAttributes(session.projectId, payload)
    if (!ownsSession(session)) return
    await store.reloadProjectAll(session.projectId)
    if (!ownsSession(session)) return
    message.success(`已批量修改 ${res.affected_count} 条连线`)
    if (res.media_warnings?.length) {
      notification.warning({
        title: '批量介质核查提醒',
        content: res.media_warnings.join('；'),
        duration: 8000
      })
    }
    emit('applied')
    closeSession()
  } catch (e: any) {
    if (!ownsSession(session)) return
    if (e?.status === 409 || e?.response?.status === 409) {
      message.warning('连线内容已变化，请刷新后重试')
      return
    }
    const errText = e?.message || '批量修改失败'
    if (errText.includes('未在当前项目允许') || errText.includes('受项目选型限制')) {
      message.error(errText)
    } else if (!forceOverride && errText.includes('介质校验不通过')) {
      openForceConfirm(session, errText)
    } else {
      message.error(errText)
    }
  } finally {
    if (batchSession.value === session) applying.value = false
  }
}

onBeforeUnmount(() => {
  batchSession.value = null
  applying.value = false
})
</script>

<style scoped>
.modal-sec-tip {
  font-size: 12px;
  color: #64748b;
  margin-bottom: 10px;
}
.chk-field {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
}
.tag-patch-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  width: 100%;
}
.tag-patch-hint {
  color: #64748b;
  font-size: 11px;
  padding-top: 4px;
}
</style>
