package credentialpolicy

import "time"

// Policy represents credential policy settings.
type Policy struct {
	ID                        string
	AllowToolsUseCustomToken  bool
	ExceptToolPlugins         []string
	AllowModelsUseCustomToken bool
	ExceptModelPlugins        []string
	UpdatedAt                 time.Time
	CreatedAt                 time.Time
}
