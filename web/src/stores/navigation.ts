import { defineStore } from 'pinia'
import { ref } from 'vue'
import type { BackupTab, BomTab, CatalogTab, ExportTab, LinkTab, MediaTab, NetworkTab, PanelKey, SettingsTab } from '@/router/location'

// Only non-sensitive page selection lives here. The router serializes the
// relevant fields into the URL; project data and form drafts stay elsewhere.
export const useNavigationStore = defineStore('navigation', () => {
  const linkTab = ref<LinkTab>('links')
  const networkTab = ref<NetworkTab>('ipam')
  const settingsTab = ref<SettingsTab>('space')
  const bomTab = ref<BomTab>('procurement')
  const rackRoom = ref('')
  const catalogTab = ref<CatalogTab>('fixed')
  const catalogMediaTab = ref<MediaTab>('optics')
  const backupTab = ref<BackupTab>('recycle')
  const exportTab = ref<ExportTab>('package')
  const panel = ref<PanelKey>('')
  return { linkTab, networkTab, settingsTab, bomTab, rackRoom, catalogTab, catalogMediaTab, backupTab, exportTab, panel }
})
