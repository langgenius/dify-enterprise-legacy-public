package apprunner

func (r *deploymentRegistry) deploymentIDs() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return sortedKeys(r.deployments)
}

func newAdmissionOnlyStore() *runSecretsStore {
	return newRunSecretsStore(nil, nil, defaultRunSecretsRefreshInterval)
}

func (s *runSecretsStore) reset(revisionID string) *runSecretsEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry, ok := s.entries[revisionID]; ok && entry.cancel != nil {
		entry.cancel()
	}
	entry := &runSecretsEntry{}
	s.entries[revisionID] = entry
	return entry
}
