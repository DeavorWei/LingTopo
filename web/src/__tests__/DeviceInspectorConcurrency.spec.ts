import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import DeviceInspectorPanel from '@/components/common/DeviceInspectorPanel.vue'
import DevicePortPanelModal from '@/components/common/DevicePortPanelModal.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import type { DeviceInterface, ProjectDevice, ProjectRegistry } from '@/types/models'

const mocks = vi.hoisted(() => ({
  configureChassisCards: vi.fn(), listDeviceInterfaces: vi.fn(), switchInterfaceRate: vi.fn(),
  deleteDevice: vi.fn(), restoreRecycleBinItem: vi.fn(), notificationSuccess: vi.fn(), notificationDestroy: vi.fn(),
  success: vi.fn(), warning: vi.fn(), error: vi.fn(), dialog: vi.fn()
}))
vi.mock('@/api/client', () => ({ api: mocks, CLIENT_ID: 'test-client' }))
vi.mock('naive-ui', async (original) => ({
  ...await original<typeof import('naive-ui')>(),
  useMessage: () => ({ success: mocks.success, warning: mocks.warning, error: mocks.error }),
  useDialog: () => ({ warning: mocks.dialog }),
  useNotification: () => ({ warning: vi.fn(), success: mocks.notificationSuccess })
}))
vi.mock('@/utils/fe_logger', () => ({ feLogger: { info: vi.fn(), error: vi.fn() } }))

const project = (id: string): ProjectRegistry => ({
  id, name: id, db_filename: id + '.ltopo', project_code: '', customer: '', author: '', version: '',
  description: '', device_count: 2, link_count: 0, last_opened_at: '', created_at: '', updated_at: ''
})
const device = (id: string, card = id): ProjectDevice => ({
  id, hostname: id, template_id: 'template', vendor: '', category: 'Switch', form_factor: 'chassis', model: 'chassis',
  role: '', tier: '', tags: [], status: 'new', serial_no: '', region: '', room: '', cabinet: '', u_start: null,
  u_height: 1, u_range_text: '', power_w: 0, weight_kg: 0, mgmt_ip: '', chassis_ready: true, on_canvas: false,
  canvas_x: 0, canvas_y: 0, canvas_color: '', remark: '', total_ports: 1, used_ports: 0, cards_summary: '',
  chassis_cards: [{ id: id + '-card', device_id: id, slot_no: '1', card_template_id: card, card_model: card, port_groups: [] }],
  lpu_slots: ['1'], u_conflict: false, u_conflict_detail: '', created_at: '', updated_at: ''
})
const port = (deviceId: string, id = deviceId + '-port'): DeviceInterface => ({
  id, device_id: deviceId, slot_no: '1', interface_spec_code: '', port_name: id, port_index: 1, connector: 'SFP+',
  port_rate: '10G', supported_rates: ['10G', '25G'], port_role: '', occupied_link_id: null, peer_summary: ''
})
function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (error: unknown) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}
const ownerChanges = ['device', 'project', 'unmount'] as const
type OwnerChange = typeof ownerChanges[number]

const deleteResult = { hostname: 'dev-a', deleted_link_count: 1, recycle_id: 'recycle-a' }

describe('inspector asynchronous request ownership', () => {
  const mounted: ReturnType<typeof shallowMount>[] = []
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.resetAllMocks()
    localStorage.clear()
    const store = useWorkspaceStore()
    store.currentProject = project('project-a')
    store.devices = [device('dev-a'), device('dev-b')]
    store.inspectorVisible = true
    store.inspectorDeviceId = 'dev-a'
    vi.spyOn(store, 'reloadProjectAll').mockResolvedValue()
    mocks.listDeviceInterfaces.mockImplementation(async (_pid: string, id: string) => [port(id)])
    mocks.configureChassisCards.mockImplementation(async (_pid: string, id: string) => device(id, 'saved-' + id))
    mocks.switchInterfaceRate.mockResolvedValue({ warnings: [] })
    mocks.deleteDevice.mockResolvedValue(deleteResult)
    mocks.restoreRecycleBinItem.mockResolvedValue({})
    mocks.notificationSuccess.mockReturnValue({ destroy: mocks.notificationDestroy })
    vi.spyOn(store, 'closeInspector')
  })
  afterEach(() => { mounted.splice(0).forEach((wrapper) => wrapper.unmount()) })

  function inspector(tab: 'info' | 'chassis' = 'info') {
    const store = useWorkspaceStore()
    store.inspectorTab = tab
    const wrapper = shallowMount(DeviceInspectorPanel, { props: { mode: 'docked' } })
    mounted.push(wrapper)
    return { wrapper, state: (wrapper.vm as any).$.setupState, store }
  }
  function portPanelModal() {
    const store = useWorkspaceStore()
    store.openPortPanel('dev-a')
    const wrapper = shallowMount(DevicePortPanelModal)
    mounted.push(wrapper)
    return { wrapper, state: (wrapper.vm as any).$.setupState, store }
  }
  function changeOwner(kind: OwnerChange, wrapper: ReturnType<typeof shallowMount>) {
    const store = useWorkspaceStore()
    if (kind === 'device') {
      store.inspectorDeviceId = 'dev-b'
      store.portPanelDeviceId = 'dev-b'
    } else if (kind === 'project') {
      store.loadingProject = true
      store.currentProject = project('project-b')
      store.devices = [device('dev-a', 'project-b-card'), device('dev-b')]
      store.loadingProject = false
    } else {
      wrapper.unmount()
      mounted.splice(mounted.indexOf(wrapper), 1)
    }
  }

  it.each(['success', 'failure'] as const)('keeps a newer same-device load pending after an old %s', async (outcome) => {
    const { state } = portPanelModal()
    await flushPromises()
    const old = deferred<DeviceInterface[]>()
    const latest = deferred<DeviceInterface[]>()
    mocks.listDeviceInterfaces.mockReturnValueOnce(old.promise).mockReturnValueOnce(latest.promise)
    const first = state.loadPorts()
    const second = state.loadPorts()
    if (outcome === 'success') old.resolve([port('dev-a', 'stale')])
    else old.reject(new Error('stale load'))
    await first
    expect(state.loadingPorts).toBe(true)
    expect(state.activePort).toBeNull()
    latest.resolve([port('dev-a', 'latest')])
    await second
    expect(state.ports.map((p: DeviceInterface) => p.id)).toEqual(['latest'])
    expect(state.activePort.id).toBe('latest')
    expect(state.loadingPorts).toBe(false)
    expect(mocks.error).not.toHaveBeenCalled()
  })

  for (const kind of ownerChanges) {
    it.each(['success', 'failure'] as const)(
      'ignores a late port-load %s after ' + kind + ' changes', async (outcome) => {
        const old = deferred<DeviceInterface[]>()
        mocks.listDeviceInterfaces.mockReturnValueOnce(old.promise)
        const { state, store, wrapper } = portPanelModal()
        changeOwner(kind, wrapper)
        expect(state.ports).toEqual([])
        expect(state.activePort).toBeNull()
        await flushPromises()
        const expected = kind === 'unmount' ? [] : [kind === 'device' ? 'dev-b-port' : 'dev-a-port']
        expect(state.ports.map((p: DeviceInterface) => p.id)).toEqual(expected)
        if (outcome === 'success') old.resolve([port('dev-a', 'old-project-port')])
        else old.reject(new Error('old project error'))
        await flushPromises()
        expect(state.ports.map((p: DeviceInterface) => p.id)).toEqual(expected)
        expect(state.loadingPorts).toBe(false)
        expect(mocks.error).not.toHaveBeenCalled()
        if (kind !== 'unmount') {
          await state.switchPortRate(state.activePort, '25G')
          expect(mocks.switchInterfaceRate).toHaveBeenCalledExactlyOnceWith(
            store.currentProject!.id, expected[0], '25G', false
          )
        }
      }
    )

    it.each(['success', 'failure'] as const)(
      'ignores a late chassis-save %s after ' + kind + ' changes', async (outcome) => {
        const request = deferred<ProjectDevice>()
        mocks.configureChassisCards.mockReturnValueOnce(request.promise)
        const { state, store, wrapper } = inspector('chassis')
        const saving = state.saveChassisConfig()
        expect(mocks.configureChassisCards).toHaveBeenCalledExactlyOnceWith(
          'project-a', 'dev-a', [{ slot_no: '1', card_template_id: 'dev-a' }]
        )
        changeOwner(kind, wrapper)
        await flushPromises()
        const expected = kind === 'unmount' ? [] : [{ slot_no: '1', card_template_id: kind === 'device' ? 'dev-b' : 'project-b-card' }]
        expect(state.slotRows).toEqual(expected)
        if (outcome === 'success') request.resolve(device('dev-a', 'late-a'))
        else request.reject(new Error('late chassis error'))
        await saving
        expect(state.slotRows).toEqual(expected)
        expect(state.savingChassis).toBe(false)
        expect(store.reloadProjectAll).not.toHaveBeenCalled()
        expect(mocks.success).not.toHaveBeenCalled()
        expect(mocks.error).not.toHaveBeenCalled()
      }
    )

    it('ignores chassis completion after ' + kind + ' changes during project refresh', async () => {
      const { state, store, wrapper } = inspector('chassis')
      const refresh = deferred<void>()
      vi.mocked(store.reloadProjectAll).mockReturnValueOnce(refresh.promise)
      const saving = state.saveChassisConfig()
      await flushPromises()
      expect(store.reloadProjectAll).toHaveBeenCalledExactlyOnceWith('project-a')
      changeOwner(kind, wrapper)
      await flushPromises()
      const slots = state.slotRows.map((row: { slot_no: string; card_template_id: string }) => ({ ...row }))
      refresh.resolve()
      await saving
      expect(state.slotRows).toEqual(slots)
      expect(mocks.success).not.toHaveBeenCalled()
      expect(mocks.error).not.toHaveBeenCalled()
    })

    it.each(['success', 'conflict'] as const)(
      'ignores a late rate-switch %s after ' + kind + ' changes', async (outcome) => {
        const { state, store, wrapper } = portPanelModal()
        await flushPromises()
        const request = deferred<{ warnings: string[] }>()
        mocks.switchInterfaceRate.mockReturnValueOnce(request.promise)
        const saving = state.switchPortRate(state.activePort, '25G')
        changeOwner(kind, wrapper)
        await flushPromises()
        const loads = mocks.listDeviceInterfaces.mock.calls.length
        if (outcome === 'success') request.resolve({ warnings: ['old project warning'] })
        else request.reject({ status: 409, data: { requires_confirm: true }, message: 'old project conflict' })
        await saving
        expect(mocks.listDeviceInterfaces).toHaveBeenCalledTimes(loads)
        expect(store.reloadProjectAll).not.toHaveBeenCalled()
        expect(mocks.dialog).not.toHaveBeenCalled()
        expect(mocks.success).not.toHaveBeenCalled()
        expect(mocks.warning).not.toHaveBeenCalled()
        expect(mocks.error).not.toHaveBeenCalled()
      }
    )

    it('revokes a pending rate confirmation after ' + kind + ' changes', async () => {
      const { state, wrapper } = portPanelModal()
      await flushPromises()
      mocks.switchInterfaceRate.mockRejectedValueOnce({ status: 409, data: { requires_confirm: true }, message: 'needs confirmation' })
      await state.switchPortRate(state.activePort, '25G')
      const confirm = mocks.dialog.mock.calls[0][0].onPositiveClick
      changeOwner(kind, wrapper)
      await flushPromises()
      await confirm()
      expect(mocks.switchInterfaceRate).toHaveBeenCalledExactlyOnceWith('project-a', 'dev-a-port', '25G', false)
      expect(mocks.success).not.toHaveBeenCalled()
    })
  }

  it('clears old port actions synchronously on a device change', async () => {
    const { state, store } = portPanelModal()
    await flushPromises()
    const oldPort = state.activePort
    store.portPanelDeviceId = 'dev-b'
    expect(state.ports).toEqual([])
    expect(state.activePort).toBeNull()
    await state.switchPortRate(oldPort, '25G')
    expect(mocks.switchInterfaceRate).not.toHaveBeenCalled()
  })

  it('leaves a newer chassis save busy when an old save completes', async () => {
    const { state, store } = inspector('chassis')
    const old = deferred<ProjectDevice>()
    const latest = deferred<ProjectDevice>()
    mocks.configureChassisCards.mockReturnValueOnce(old.promise).mockReturnValueOnce(latest.promise)
    const first = state.saveChassisConfig()
    store.inspectorDeviceId = 'dev-b'
    await flushPromises()
    const second = state.saveChassisConfig()
    old.resolve(device('dev-a', 'old-card'))
    await first
    expect(state.savingChassis).toBe(true)
    expect(state.slotRows[0].card_template_id).toBe('dev-b')
    latest.resolve(device('dev-b', 'saved-b'))
    await second
    expect(state.savingChassis).toBe(false)
    expect(state.slotRows[0].card_template_id).toBe('saved-b')
    expect(store.reloadProjectAll).toHaveBeenCalledExactlyOnceWith('project-a')
    expect(mocks.success).toHaveBeenCalledOnce()
  })

  it('keeps current-device chassis save payload and completion behavior', async () => {
    const { state, store } = inspector('chassis')
    state.slotRows = [{ slot_no: '1', card_template_id: 'chosen' }, { slot_no: '2', card_template_id: null }]
    await state.saveChassisConfig()
    expect(mocks.configureChassisCards).toHaveBeenCalledExactlyOnceWith(
      'project-a', 'dev-a', [{ slot_no: '1', card_template_id: 'chosen' }]
    )
    expect(store.reloadProjectAll).toHaveBeenCalledExactlyOnceWith('project-a')
    expect(state.slotRows).toEqual([{ slot_no: '1', card_template_id: 'saved-dev-a' }])
    expect(state.savingChassis).toBe(false)
    expect(mocks.success).toHaveBeenCalledOnce()
  })

  it('confirms a current-device rate switch using its captured interface and project', async () => {
    const { state, store } = portPanelModal()
    await flushPromises()
    mocks.switchInterfaceRate.mockRejectedValueOnce({ status: 409, data: { requires_confirm: true }, message: 'needs confirmation' })
      .mockResolvedValueOnce({ warnings: ['review link'] })
    await state.switchPortRate(state.activePort, '25G')
    await mocks.dialog.mock.calls[0][0].onPositiveClick()
    expect(mocks.switchInterfaceRate.mock.calls).toEqual([
      ['project-a', 'dev-a-port', '25G', false], ['project-a', 'dev-a-port', '25G', true]
    ])
    expect(store.reloadProjectAll).toHaveBeenCalledExactlyOnceWith('project-a')
    expect(mocks.success).toHaveBeenCalledExactlyOnceWith('dev-a-port 已切换为 25G')
    expect(mocks.warning).toHaveBeenCalledExactlyOnceWith('速率变更提示：review link')
  })

  const deletionOwnerChanges = [...ownerChanges, 'reopen'] as const
  async function changeDeletionOwner(kind: OwnerChange | 'reopen', wrapper: ReturnType<typeof shallowMount>) {
    const store = useWorkspaceStore()
    if (kind === 'reopen') {
      await store.closeInspector(true)
      await store.openInspector('dev-a', 'info')
    } else if (kind === 'device') {
      await store.openInspector('dev-b', 'info')
    } else {
      changeOwner(kind, wrapper)
      if (kind === 'project') await store.openInspector('dev-a', 'info')
    }
    await flushPromises()
  }
  function undoDelete(): () => Promise<void> {
    return mocks.notificationSuccess.mock.calls[0][0].action().props.onClick
  }

  it('keeps current-session deletion and single-use undo working', async () => {
    const { state, store } = inspector('info')
    await state.deleteDeviceDirect()
    expect(mocks.deleteDevice).toHaveBeenCalledExactlyOnceWith('project-a', 'dev-a')
    expect(store.closeInspector).toHaveBeenCalledExactlyOnceWith(true)
    expect(store.inspectorVisible).toBe(false)
    expect(store.inspectorDeviceId).toBeNull()
    expect(store.reloadProjectAll).toHaveBeenCalledExactlyOnceWith('project-a')
    expect(state.deleting).toBe(false)
    expect(mocks.notificationSuccess).toHaveBeenCalledOnce()
    expect(mocks.notificationSuccess.mock.calls[0][0]).toMatchObject({
      title: '已删除 dev-a', content: '已清理 1 条关联连线，移入回收站。'
    })
    const undo = undoDelete()
    await undo()
    await undo()
    expect(mocks.restoreRecycleBinItem).toHaveBeenCalledExactlyOnceWith('project-a', 'recycle-a')
    expect(mocks.notificationDestroy).toHaveBeenCalledOnce()
    expect(store.reloadProjectAll).toHaveBeenCalledTimes(2)
    expect(mocks.success).toHaveBeenCalledExactlyOnceWith('已撤销删除并恢复 [dev-a]')
    expect(mocks.error).not.toHaveBeenCalled()
  })

  it('keeps deletion without a recycle item working without an undo action', async () => {
    const { state, store } = inspector('info')
    mocks.deleteDevice.mockResolvedValueOnce({ hostname: 'dev-a', deleted_link_count: 0 })
    await state.deleteDeviceDirect()
    expect(store.inspectorVisible).toBe(false)
    expect(mocks.notificationSuccess.mock.calls[0][0]).toMatchObject({
      content: '设备已移入回收站。', action: undefined
    })
    expect(mocks.restoreRecycleBinItem).not.toHaveBeenCalled()
  })

  it('reports a current-session delete failure and releases busy state', async () => {
    const { state, store } = inspector('info')
    mocks.deleteDevice.mockRejectedValueOnce(new Error('delete failed'))
    await state.deleteDeviceDirect()
    expect(store.inspectorVisible).toBe(true)
    expect(store.closeInspector).not.toHaveBeenCalled()
    expect(store.reloadProjectAll).not.toHaveBeenCalled()
    expect(state.deleting).toBe(false)
    expect(mocks.error).toHaveBeenCalledExactlyOnceWith('delete failed')
  })

  it('reports a current-session undo failure without reloading', async () => {
    const { state, store } = inspector('info')
    await state.deleteDeviceDirect()
    vi.mocked(store.reloadProjectAll).mockClear()
    mocks.restoreRecycleBinItem.mockRejectedValueOnce(new Error('restore failed'))
    await undoDelete()()
    expect(store.reloadProjectAll).not.toHaveBeenCalled()
    expect(mocks.error).toHaveBeenCalledExactlyOnceWith('restore failed')
  })

  for (const kind of deletionOwnerChanges) {
    it.each(['success', 'failure'] as const)(
      'preserves a newer detail draft after late deletion %s and ' + kind, async (outcome) => {
        const { state, store, wrapper } = inspector('info')
        const request = deferred<typeof deleteResult>()
        mocks.deleteDevice.mockReturnValueOnce(request.promise)
        const deleting = state.deleteDeviceDirect()
        expect(state.deleting).toBe(true)
        await state.deleteDeviceDirect()
        expect(mocks.deleteDevice).toHaveBeenCalledOnce()
        await changeDeletionOwner(kind, wrapper)
        state.draft.hostname = 'new-detail-draft'
        state.draft.tags = ['keep-draft']
        const closes = vi.mocked(store.closeInspector).mock.calls.length
        if (outcome === 'success') request.resolve(deleteResult)
        else request.reject(new Error('late deletion error'))
        await deleting
        expect(state.draft.hostname).toBe('new-detail-draft')
        expect(state.draft.tags).toEqual(['keep-draft'])
        expect(store.closeInspector).toHaveBeenCalledTimes(closes)
        expect(store.reloadProjectAll).not.toHaveBeenCalled()
        expect(mocks.notificationSuccess).not.toHaveBeenCalled()
        expect(mocks.error).not.toHaveBeenCalled()
        expect(state.deleting).toBe(false)
        if (kind !== 'unmount') {
          expect(store.inspectorVisible).toBe(true)
          expect(store.inspectorDeviceId).toBe(kind === 'device' ? 'dev-b' : 'dev-a')
          expect(state.isDirty).toBe(true)
        }
      }
    )

    it('revokes an old delete notification undo after ' + kind, async () => {
      const { state, store, wrapper } = inspector('info')
      await state.deleteDeviceDirect()
      const undo = undoDelete()
      vi.mocked(store.reloadProjectAll).mockClear()
      await changeDeletionOwner(kind, wrapper)
      state.draft.hostname = 'keep-new-draft'
      await undo()
      expect(mocks.restoreRecycleBinItem).not.toHaveBeenCalled()
      expect(mocks.notificationDestroy).not.toHaveBeenCalled()
      expect(store.reloadProjectAll).not.toHaveBeenCalled()
      expect(mocks.success).not.toHaveBeenCalled()
      expect(mocks.error).not.toHaveBeenCalled()
      expect(state.draft.hostname).toBe('keep-new-draft')
    })
  }

  for (const kind of ownerChanges) {
    it.each(['success', 'failure'] as const)(
      'ignores a late undo %s after ' + kind, async (outcome) => {
        const { state, store, wrapper } = inspector('info')
        await state.deleteDeviceDirect()
        vi.mocked(store.reloadProjectAll).mockClear()
        const request = deferred<object>()
        mocks.restoreRecycleBinItem.mockReturnValueOnce(request.promise)
        const undoing = undoDelete()()
        expect(mocks.restoreRecycleBinItem).toHaveBeenCalledExactlyOnceWith('project-a', 'recycle-a')
        await changeDeletionOwner(kind, wrapper)
        state.draft.hostname = 'keep-new-draft'
        if (outcome === 'success') request.resolve({})
        else request.reject(new Error('late undo error'))
        await undoing
        expect(store.reloadProjectAll).not.toHaveBeenCalled()
        expect(mocks.success).not.toHaveBeenCalled()
        expect(mocks.error).not.toHaveBeenCalled()
        expect(state.draft.hostname).toBe('keep-new-draft')
      }
    )
  }

  it('does not release a newer delete busy state from an old finally', async () => {
    const { state, store } = inspector('info')
    const old = deferred<typeof deleteResult>()
    const latest = deferred<typeof deleteResult>()
    mocks.deleteDevice.mockReturnValueOnce(old.promise).mockReturnValueOnce(latest.promise)
    const first = state.deleteDeviceDirect()
    await store.openInspector('dev-b', 'info')
    await flushPromises()
    const second = state.deleteDeviceDirect()
    old.resolve(deleteResult)
    await first
    expect(state.deleting).toBe(true)
    expect(store.inspectorDeviceId).toBe('dev-b')
    expect(store.closeInspector).not.toHaveBeenCalled()
    latest.resolve({ ...deleteResult, hostname: 'dev-b' })
    await second
    expect(state.deleting).toBe(false)
    expect(store.inspectorVisible).toBe(false)
    expect(mocks.notificationSuccess).toHaveBeenCalledOnce()
    expect(mocks.notificationSuccess.mock.calls[0][0].title).toBe('已删除 dev-b')
  })

  it('suppresses delete feedback after opening B during its project refresh', async () => {
    const { state, store } = inspector('info')
    const refresh = deferred<void>()
    vi.mocked(store.reloadProjectAll).mockReturnValueOnce(refresh.promise)
    const deleting = state.deleteDeviceDirect()
    await flushPromises()
    expect(store.inspectorVisible).toBe(false)
    await store.openInspector('dev-b', 'info')
    await flushPromises()
    state.draft.hostname = 'keep-b-draft'
    refresh.resolve()
    await deleting
    expect(store.inspectorVisible).toBe(true)
    expect(store.inspectorDeviceId).toBe('dev-b')
    expect(state.draft.hostname).toBe('keep-b-draft')
    expect(mocks.notificationSuccess).not.toHaveBeenCalled()
    expect(mocks.error).not.toHaveBeenCalled()
  })

  it('suppresses undo feedback after changing projects during its refresh', async () => {
    const { state, store, wrapper } = inspector('info')
    await state.deleteDeviceDirect()
    const refresh = deferred<void>()
    vi.mocked(store.reloadProjectAll).mockClear().mockReturnValueOnce(refresh.promise)
    const undoing = undoDelete()()
    await flushPromises()
    expect(store.reloadProjectAll).toHaveBeenCalledExactlyOnceWith('project-a')
    await changeDeletionOwner('project', wrapper)
    state.draft.hostname = 'project-b-draft'
    refresh.resolve()
    await undoing
    expect(store.currentProject?.id).toBe('project-b')
    expect(state.draft.hostname).toBe('project-b-draft')
    expect(mocks.success).not.toHaveBeenCalled()
    expect(mocks.error).not.toHaveBeenCalled()
  })

  it('does not revive an old undo callback after leaving and returning to the same project', async () => {
    const { state, store, wrapper } = inspector('info')
    await state.deleteDeviceDirect()
    const undo = undoDelete()
    vi.mocked(store.reloadProjectAll).mockClear()
    await changeDeletionOwner('project', wrapper)
    await store.closeInspector(true)
    store.loadingProject = true
    store.currentProject = project('project-a')
    store.loadingProject = false
    await flushPromises()
    await undo()
    expect(mocks.restoreRecycleBinItem).not.toHaveBeenCalled()
    expect(store.reloadProjectAll).not.toHaveBeenCalled()
    expect(mocks.success).not.toHaveBeenCalled()
  })

  it('suppresses rate-switch feedback after moving devices during refresh', async () => {
    const { state, store } = portPanelModal()
    await flushPromises()
    const refresh = deferred<void>()
    vi.mocked(store.reloadProjectAll).mockReturnValueOnce(refresh.promise)
    const saving = state.switchPortRate(state.activePort, '25G')
    await flushPromises()
    expect(store.reloadProjectAll).toHaveBeenCalledExactlyOnceWith('project-a')
    store.portPanelDeviceId = 'dev-b'
    await flushPromises()
    refresh.resolve()
    await saving
    expect(state.activePort.id).toBe('dev-b-port')
    expect(mocks.success).not.toHaveBeenCalled()
    expect(mocks.warning).not.toHaveBeenCalled()
    expect(mocks.error).not.toHaveBeenCalled()
  })
})
