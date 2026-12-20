import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount, type VueWrapper } from '@vue/test-utils'
import { defineComponent, h, nextTick, type ComponentPublicInstance } from 'vue'
import { NPopover, NSlider } from 'naive-ui'
import CanvasArrangePopover from '@/components/CanvasArrangePopover.vue'
import type { ArrangeUplinkCandidate } from '@/utils/canvas_arrange'
import { DEFAULT_ARRANGE_PREFS, type CanvasArrangePrefs } from '@/utils/canvas_theme'

// Keep real Naive UI inputs/sliders; only remove the teleport/placement shell.
const PopoverStub = defineComponent({
  name: 'NPopover',
  props: ['show'],
  emits: ['update:show'],
  setup(props, { slots }) {
    return () => h('div', [h('div', { 'data-testid': 'trigger' }, slots.trigger?.()), props.show ? slots.default?.() : null])
  }
})
const defaults = {
  modelValue: { ...DEFAULT_ARRANGE_PREFS },
  show: true,
  selectedCount: 3,
  frameCount: 2,
  canAlignBaselines: true,
  uplinkCandidates: [] as ArrangeUplinkCandidate[],
  selectedUplinkId: ''
}
const wrappers: VueWrapper[] = []
function mountPanel(props: Partial<typeof defaults> = {}, slots: Record<string, string> = {}, listeners: { onPreviewEnd?: (commit: boolean) => void; 'onUpdate:modelValue'?: (prefs: CanvasArrangePrefs) => void } = {}) {
  const wrapper = mount(CanvasArrangePopover, { props: { ...defaults, modelValue: { ...DEFAULT_ARRANGE_PREFS }, ...props, ...listeners }, slots, attachTo: document.body, global: { stubs: { NPopover: PopoverStub, Popover: PopoverStub } } })
  wrappers.push(wrapper)
  return wrapper
}
type PanelWrapper = ReturnType<typeof mountPanel>
type ControlWrapper = VueWrapper<ComponentPublicInstance<{ disabled?: boolean; value?: unknown }>>
function control(wrapper: PanelWrapper, name: string): ControlWrapper { return wrapper.getComponent('[data-testid="' + name + '"]') as ControlWrapper }
function slider(wrapper: PanelWrapper, axis: 'h' | 'v' = 'h') { return wrapper.findAllComponents(NSlider)[axis === 'h' ? 0 : 1] }
function lastPrefs(wrapper: PanelWrapper) { return wrapper.emitted('update:modelValue')!.at(-1)![0] as CanvasArrangePrefs }
async function startDrag(wrapper: PanelWrapper, value = 250, axis: 'h' | 'v' = 'h') {
  slider(wrapper, axis).vm.$emit('dragstart')
  slider(wrapper, axis).vm.$emit('update:value', value)
  await nextTick()
}
afterEach(() => {
  wrappers.splice(0).forEach((wrapper) => wrapper.unmount())
  document.body.innerHTML = ''
  vi.restoreAllMocks()
})

describe('CanvasArrangePopover', () => {
  it('provides a default Chinese trigger, a custom trigger slot, and every Phase 1 section', () => {
    const wrapper = mountPanel()
    expect(wrapper.get('[data-testid="trigger"]').text()).toContain('排版与间距')
    for (const text of ['设备定距', '中心步长 Pitch', '视觉净距 Gap', '网格矩阵', '机房 / 区域框', '16px']) expect(wrapper.text()).toContain(text)
    const custom = mountPanel({}, { trigger: '<button class="custom-trigger">自定义入口</button>' })
    expect(custom.get('.custom-trigger').text()).toBe('自定义入口')
    expect(custom.get('[data-testid="trigger"]').text()).not.toContain('排版与间距')
    expect(wrapper.emitted('arrange')).toBeUndefined()
    expect(wrapper.emitted('previewStart')).toBeUndefined()
  })

  it.each([0, 1, 2, 3])('enables spacing/grid/sample only for the correct selection count %s', async (selectedCount) => {
    const wrapper = mountPanel({ selectedCount, frameCount: 1, canAlignBaselines: false })
    for (const id of ['spacing-h', 'spacing-v', 'arrange-h', 'arrange-v', 'spacing-mode', 'include-labels', 'prevent-overlap', 'anchor', 'orthogonal-align', 'preset-compact']) expect(control(wrapper, id).props('disabled')).toBe(selectedCount < 2)
    for (const id of ['grid', 'grid-columns', 'grid-order', 'grid-last-row', 'columns-4']) expect(control(wrapper, id).props('disabled')).toBe(selectedCount < 3)
    expect(control(wrapper, 'sample-h').props('disabled')).toBe(selectedCount !== 2)
    expect(control(wrapper, 'sample-v').props('disabled')).toBe(selectedCount !== 2)
    expect(control(wrapper, 'frames-h').props('disabled')).toBe(true)
    expect(control(wrapper, 'room-gap-x').props('disabled')).toBe(true)
    expect(control(wrapper, 'baselines').props('disabled')).toBe(true)
    if (selectedCount < 2) {
      await wrapper.get('[data-testid="arrange-h"]').trigger('click')
      slider(wrapper).vm.$emit('update:value', 300)
      expect(wrapper.emitted('arrange')).toBeUndefined()
      expect(wrapper.emitted('previewStart')).toBeUndefined()
    }
  })

  it('emits explicit arrangements, sampling, grid, frame and baseline requests without graph side effects', async () => {
    const wrapper = mountPanel()
    for (const id of ['arrange-h', 'arrange-v', 'grid', 'frames-h', 'frames-v', 'baselines']) await wrapper.get('[data-testid="' + id + '"]').trigger('click')
    expect(wrapper.emitted('arrange')).toEqual([['h'], ['v']])
    expect(wrapper.emitted('grid')).toEqual([[]])
    expect(wrapper.emitted('frames')).toEqual([['h'], ['v']])
    expect(wrapper.emitted('baselines')).toEqual([[]])
    await wrapper.setProps({ selectedCount: 2 })
    await wrapper.get('[data-testid="sample-h"]').trigger('click')
    await wrapper.get('[data-testid="sample-v"]').trigger('click')
    expect(wrapper.emitted('sample')).toEqual([['h'], ['v']])
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
  })

  it.each([['compact', 144, 96], ['standard', 192, 128], ['loose', 256, 160]] as const)('applies the %s preset without moving devices', async (preset, x, y) => {
    const wrapper = mountPanel()
    await wrapper.get('[data-testid="preset-' + preset + '"]').trigger('click')
    expect(lastPrefs(wrapper)).toEqual({ ...DEFAULT_ARRANGE_PREFS, horizontalValue: x, verticalValue: y })
    expect(wrapper.emitted('arrange')).toBeUndefined()
    expect(wrapper.emitted('preview')).toBeUndefined()
  })

  it('updates options in a complete normalized preference object without mutating props', async () => {
    const original = { ...DEFAULT_ARRANGE_PREFS }
    const wrapper = mountPanel({ modelValue: original })
    const changes: Array<[string, string, unknown, Partial<CanvasArrangePrefs>]> = [
      ['spacing-mode', 'update:value', 'gap', { spacingMode: 'gap' }],
      ['include-labels', 'update:checked', false, { includeLabelBounds: false }],
      ['prevent-overlap', 'update:checked', false, { preventOverlap: false }],
      ['anchor', 'update:value', 'center', { anchor: 'center' }],
      ['orthogonal-align', 'update:value', 'none', { orthogonalAlign: 'none' }],
      ['grid-columns', 'update:value', 100, { gridColumns: 50 }],
      ['grid-order', 'update:value', 'tier_ha', { gridOrderBy: 'tier_ha' }],
      ['grid-last-row', 'update:value', 'left', { gridLastRowAlign: 'left' }],
      ['room-gap-x', 'update:value', -10, { roomGapX: 0 }],
      ['room-gap-y', 'update:value', 9000, { roomGapY: 4096 }],
      ['snap-grid', 'update:checked', true, { snapToGrid: true }]
    ]
    for (const [id, event, value, expected] of changes) {
      control(wrapper, id).vm.$emit(event, value)
      await nextTick()
      expect(lastPrefs(wrapper)).toMatchObject(expected)
    }
    expect(original).toEqual(DEFAULT_ARRANGE_PREFS)
    expect(lastPrefs(wrapper)).not.toBe(original)
    expect(wrapper.emitted('previewStart')).toBeUndefined()
  })

  it('supports column shortcuts, ignores empty numeric edits, and keeps sampled fractional values', async () => {
    const wrapper = mountPanel({ modelValue: { ...DEFAULT_ARRANGE_PREFS, horizontalValue: 68.5 } })
    expect(wrapper.get('[data-testid="spacing-h"] input').element).toHaveProperty('value', '68.5')
    await wrapper.get('[data-testid="columns-6"]').trigger('click')
    expect(lastPrefs(wrapper).gridColumns).toBe(6)
    const before = wrapper.emitted('update:modelValue')!.length
    control(wrapper, 'grid-columns').vm.$emit('update:value', null)
    control(wrapper, 'spacing-h').vm.$emit('update:value', null)
    expect(wrapper.emitted('update:modelValue')).toHaveLength(before)
  })

  it('wraps many pointer values in one start/commit transaction and includes the final update', async () => {
    const wrapper = mountPanel()
    await startDrag(wrapper, 220)
    slider(wrapper).vm.$emit('update:value', 240)
    slider(wrapper).vm.$emit('update:value', 261)
    slider(wrapper).vm.$emit('dragend')
    await nextTick()
    expect(wrapper.emitted('previewStart')).toEqual([['h']])
    expect(wrapper.emitted('preview')).toEqual([['h', 220], ['h', 240], ['h', 261]])
    expect(wrapper.emitted('previewEnd')).toEqual([[true]])
    expect(lastPrefs(wrapper).horizontalValue).toBe(261)
  })

  it('commits a real rail click/drag on release using the Naive UI slider', async () => {
    const wrapper = mountPanel()
    const nativeSlider = slider(wrapper)
    vi.spyOn(nativeSlider.get('.n-slider-handles').element, 'getBoundingClientRect').mockReturnValue({ x: 0, y: 0, left: 0, top: 0, right: 400, bottom: 10, width: 400, height: 10, toJSON: () => ({}) })
    await nativeSlider.trigger('mousedown', { button: 0, clientX: 100 })
    document.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX: 200 }))
    await nextTick()
    document.dispatchEvent(new MouseEvent('mouseup', { bubbles: true, clientX: 200 }))
    await nextTick()
    expect(wrapper.emitted('previewStart')).toEqual([['h']])
    expect(wrapper.emitted('preview')!.at(-1)).toEqual(['h', 2049])
    expect(wrapper.emitted('previewEnd')).toEqual([[true]])
  })

  it('commits value-only click/input changes instead of leaving an open preview', async () => {
    const wrapper = mountPanel()
    slider(wrapper, 'v').vm.$emit('update:value', 200)
    await nextTick()
    expect(wrapper.emitted('previewStart')).toEqual([['v']])
    expect(wrapper.emitted('preview')).toEqual([['v', 200]])
    expect(wrapper.emitted('previewEnd')).toEqual([[true]])
    control(wrapper, 'spacing-h').vm.$emit('update:value', 9000)
    await nextTick()
    expect(lastPrefs(wrapper).horizontalValue).toBe(4096)
    expect(wrapper.emitted('previewEnd')).toEqual([[true], [true]])
  })

  it('groups repeated real keyboard arrows until keyup and starts another transaction for the next press', async () => {
    const wrapper = mountPanel()
    const handle = slider(wrapper).get('[role="slider"]')
    await handle.trigger('focus')
    await handle.trigger('keydown', { key: 'ArrowRight' })
    await handle.trigger('keydown', { key: 'ArrowRight', repeat: true })
    expect(wrapper.emitted('previewStart')).toEqual([['h']])
    expect(wrapper.emitted('preview')).toEqual([['h', 193], ['h', 194]])
    expect(wrapper.emitted('previewEnd')).toBeUndefined()
    document.dispatchEvent(new KeyboardEvent('keyup', { key: 'ArrowRight', bubbles: true }))
    await nextTick()
    expect(wrapper.emitted('previewEnd')).toEqual([[true]])
    await handle.trigger('keydown', { key: 'ArrowLeft' })
    document.dispatchEvent(new KeyboardEvent('keyup', { key: 'ArrowLeft', bubbles: true }))
    expect(wrapper.emitted('previewStart')).toEqual([['h'], ['h']])
    expect(wrapper.emitted('previewEnd')).toEqual([[true], [true]])
  })

  it('cancels keyboard preview on Escape, restores its value, and suppresses repeats until keyup', async () => {
    const wrapper = mountPanel()
    const handle = slider(wrapper).get('[role="slider"]')
    await handle.trigger('focus')
    await handle.trigger('keydown', { key: 'ArrowRight' })
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await nextTick()
    expect(wrapper.emitted('previewEnd')).toEqual([[false]])
    expect(wrapper.emitted('update:show')).toEqual([[false]])
    expect(lastPrefs(wrapper).horizontalValue).toBe(192)
    await handle.trigger('keydown', { key: 'ArrowRight', repeat: true })
    document.dispatchEvent(new KeyboardEvent('keyup', { key: 'ArrowRight', bubbles: true }))
    expect(wrapper.emitted('preview')).toHaveLength(1)
    expect(wrapper.emitted('previewEnd')).toEqual([[false]])
  })

  it.each(['popover', 'external-show', 'selection', 'blur'] as const)('cancels an active pointer transaction exactly once on %s', async (reason) => {
    const wrapper = mountPanel()
    await startDrag(wrapper)
    if (reason === 'popover') wrapper.findComponent(NPopover).vm.$emit('update:show', false)
    if (reason === 'external-show') await wrapper.setProps({ show: false })
    if (reason === 'selection') await wrapper.setProps({ selectedCount: 1 })
    if (reason === 'blur') window.dispatchEvent(new Event('blur'))
    await nextTick()
    expect(wrapper.emitted('previewEnd')).toEqual([[false]])
    expect(lastPrefs(wrapper).horizontalValue).toBe(192)
    if (reason !== 'external-show') {
      slider(wrapper).vm.$emit('update:value', 999)
      slider(wrapper).vm.$emit('dragend')
      expect(wrapper.emitted('preview')).toHaveLength(1)
      expect(wrapper.emitted('previewEnd')).toEqual([[false]])
    }
  })

  it('notifies the parent once when an active preview is unmounted', async () => {
    const end = vi.fn()
    const update = vi.fn()
    const wrapper = mountPanel({}, {}, { onPreviewEnd: end, 'onUpdate:modelValue': update })
    await startDrag(wrapper)
    wrapper.unmount()
    expect(end).toHaveBeenCalledExactlyOnceWith(false)
    expect(update.mock.lastCall?.[0].horizontalValue).toBe(192)
  })

  it('keeps v-model echoes active but cancels external preference replacement without overwriting it', async () => {
    const wrapper = mountPanel()
    await startDrag(wrapper, 250)
    await wrapper.setProps({ modelValue: lastPrefs(wrapper) })
    expect(wrapper.emitted('previewEnd')).toBeUndefined()
    const updates = wrapper.emitted('update:modelValue')!.length
    await wrapper.setProps({ modelValue: { ...DEFAULT_ARRANGE_PREFS, horizontalValue: 480 } })
    expect(wrapper.emitted('previewEnd')).toEqual([[false]])
    expect(wrapper.emitted('update:modelValue')).toHaveLength(updates)
    expect(control(wrapper, 'spacing-h').props('value')).toBe(480)
    slider(wrapper).vm.$emit('update:value', 999)
    slider(wrapper).vm.$emit('dragend')
    expect(wrapper.emitted('preview')).toHaveLength(1)
    expect(wrapper.emitted('previewEnd')).toEqual([[false]])
  })

  it('cancels when a still-eligible selection changes and commits keyboard focus departure', async () => {
    const wrapper = mountPanel()
    await startDrag(wrapper)
    await wrapper.setProps({ selectedCount: 2 })
    expect(wrapper.emitted('previewEnd')).toEqual([[false]])
    slider(wrapper).vm.$emit('dragend')
    const handle = slider(wrapper).get('[role="slider"]')
    await handle.trigger('focus')
    await handle.trigger('keydown', { key: 'ArrowRight' })
    await handle.trigger('focusout', { relatedTarget: document.body })
    expect(wrapper.emitted('previewEnd')).toEqual([[false], [true]])
  })

  it('preserves replacement preferences when a view change also closes the popover', async () => {
    const wrapper = mountPanel()
    await startDrag(wrapper)
    const updates = wrapper.emitted('update:modelValue')!.length
    await wrapper.setProps({ show: false, modelValue: { ...DEFAULT_ARRANGE_PREFS, horizontalValue: 480 } })
    expect(wrapper.emitted('previewEnd')).toEqual([[false]])
    expect(wrapper.emitted('update:modelValue')).toHaveLength(updates)
    await wrapper.setProps({ show: true })
    expect(control(wrapper, 'spacing-h').props('value')).toBe(480)
  })

  it('opens through the real default Naive UI popover trigger', async () => {
    const wrapper = mount(CanvasArrangePopover, { props: { ...defaults, show: false }, attachTo: document.body })
    wrappers.push(wrapper)
    await wrapper.get('button').trigger('click')
    expect(wrapper.emitted('update:show')).toEqual([[true]])
    await wrapper.setProps({ show: true })
    expect(document.querySelector('[data-testid="arrange-panel"]')).not.toBeNull()
  })

  it('recovers after a canceled interaction is released and another drag begins', async () => {
    const wrapper = mountPanel()
    await startDrag(wrapper)
    await wrapper.setProps({ show: false })
    window.dispatchEvent(new MouseEvent('mouseup'))
    await nextTick()
    await wrapper.setProps({ show: true })
    await startDrag(wrapper, 300)
    slider(wrapper).vm.$emit('dragend')
    expect(wrapper.emitted('previewStart')).toEqual([['h'], ['h']])
    expect(wrapper.emitted('previewEnd')).toEqual([[false], [true]])
  })

  it('shows the uplink port checkbox dynamically and handles single vs multiple upstream candidates', async () => {
    const mgmt: ArrangeUplinkCandidate = {
      deviceId: 'mgmt-a',
      hostname: 'FB317-CMS-S5732-MGMT-A',
      linkKind: 'mgmt',
      portByDeviceId: { d1: 'GE1/0/1', d2: 'GE1/0/2', d3: 'GE1/0/3' },
      minPortName: 'GE1/0/1',
      maxPortName: 'GE1/0/3'
    }
    const biz: ArrangeUplinkCandidate = {
      deviceId: 'acc-1',
      hostname: 'FB317-RDN-Access-1',
      linkKind: 'normal',
      portByDeviceId: { d1: 'GE1/0/3', d2: 'GE1/0/1', d3: 'GE1/0/2' },
      minPortName: 'GE1/0/1',
      maxPortName: 'GE1/0/3'
    }

    const wrapper = mountPanel({ selectedCount: 3, uplinkCandidates: [] })
    expect(wrapper.find('[data-testid="grid-order-uplink-port"]').exists()).toBe(false)

    // Hidden when selectedCount < 3 even if candidates exist
    await wrapper.setProps({ selectedCount: 2, uplinkCandidates: [mgmt] })
    expect(wrapper.find('[data-testid="grid-order-uplink-port"]').exists()).toBe(false)

    // Single candidate shows checkbox + hint, no dropdown
    await wrapper.setProps({ selectedCount: 3, uplinkCandidates: [mgmt], selectedUplinkId: 'mgmt-a' })
    expect(wrapper.find('[data-testid="grid-order-uplink-port"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="grid-uplink-hint"]').text()).toContain('FB317-CMS-S5732-MGMT-A')
    expect(wrapper.find('[data-testid="grid-uplink-select"]').exists()).toBe(false)

    // Multiple candidates show dropdown and emit selection changes
    await wrapper.setProps({ uplinkCandidates: [biz, mgmt], selectedUplinkId: 'acc-1' })
    expect(wrapper.find('[data-testid="grid-uplink-hint"]').exists()).toBe(false)
    const select = control(wrapper, 'grid-uplink-select')
    expect(select.props('value')).toBe('acc-1')
    select.vm.$emit('update:value', 'mgmt-a')
    await nextTick()
    expect(wrapper.emitted('update:selectedUplinkId')).toEqual([['mgmt-a']])

    // Toggling off updates prefs and hides the dropdown
    control(wrapper, 'grid-order-uplink-port').vm.$emit('update:checked', false)
    await nextTick()
    expect(lastPrefs(wrapper).gridOrderByUplinkPort).toBe(false)
    await wrapper.setProps({ modelValue: { ...DEFAULT_ARRANGE_PREFS, gridOrderByUplinkPort: false } })
    expect(wrapper.find('[data-testid="grid-uplink-select"]').exists()).toBe(false)
  })
})
