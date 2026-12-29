package policy

import (
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	pcerrors "github.com/langgenius/dify-enterprise/pkg/plugin-credential/errors"
)

// Registry holds all policy managers and dispatches by type.
type Registry struct {
	managers map[v1.CredentialType]Manager
}

// NewRegistry creates a registry with the given managers.
func NewRegistry(managers ...Manager) *Registry {
	r := &Registry{
		managers: make(map[v1.CredentialType]Manager),
	}
	for _, m := range managers {
		r.managers[m.CredentialType()] = m
	}
	return r
}

// Get returns the manager for a credential type, or nil if not found.
func (r *Registry) Get(credentialType v1.CredentialType) Manager {
	return r.managers[credentialType]
}

// GetManager returns the manager for a credential type, or an error if not found.
func (r *Registry) GetManager(credentialType v1.CredentialType) (Manager, error) {
	manager := r.managers[credentialType]
	if manager == nil {
		return nil, pcerrors.ErrUnsupportedCredentialType
	}
	return manager, nil
}

// All returns all registered managers.
func (r *Registry) All() []Manager {
	result := make([]Manager, 0, len(r.managers))
	for _, m := range r.managers {
		result = append(result, m)
	}
	return result
}

// ForEach iterates over all managers.
func (r *Registry) ForEach(fn func(Manager) error) error {
	for _, m := range r.managers {
		if err := fn(m); err != nil {
			return err
		}
	}
	return nil
}
