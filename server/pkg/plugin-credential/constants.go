package plugincredential

// Installation type constants used for querying plugin installation tables.
// These map to the table being queried:
// - InstallationTypeTool  -> tool_installations table
// - InstallationTypeModel -> ai_model_installations table
const (
	InstallationTypeTool  = "tool"
	InstallationTypeModel = "model"
)
