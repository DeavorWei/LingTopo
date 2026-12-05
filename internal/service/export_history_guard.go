package service

// HasExportHistoryItemForDeletion checks project ownership without hiding pending
// deletions or missing artifacts. These records must remain reachable for cleanup.
func (s *ExportCenterService) HasExportHistoryItemForDeletion(projectID, historyID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.loadHistoryLocked(projectID)
	if err != nil {
		return false, err
	}
	pending, err := s.loadHistoryDeletionsLocked(projectID)
	if err != nil {
		return false, err
	}
	if _, exists := pending[historyID]; exists {
		return true, nil
	}
	for _, item := range items {
		if item.ID == historyID && item.ProjectID == projectID {
			return true, nil
		}
	}
	return false, nil
}
