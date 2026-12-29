package plugincrd

// legacy labels
const (
	LabelKeyPluginInstanceName = "dify-plugin" // instance name: id--{ordinal}
	LabelKeyPluginDisplayName  = "pluginName"
	// equivalent to plugin unique identifier, but used by serverless runtime only
	LabelKeyPluginId  = "pluginId"
	LabelKeyRunner    = "runner"
	LabelKeyBuilder   = "builder"
	ManagedByDRReconciler    = "dr-reconciler"
)

type SecretType string

const (
	AnnoKeyPluginUniqueIdentifier = "enterprise.dify.ai/plugin-unique-identifier"
	AnnoKeyManagedBy              = "enterprise.dify.ai/managed-by"
	AnnoKeyPodCreatedAt           = "enterprise.dify.ai/pod-created-at"
	AnnoKeyMetaVersion            = "enterprise.dify.ai/meta-version" // Used for data migration.
	AnnoKeyDRInstanceName         = "enterprise.dify.ai/dr-instance-name"

	SecretTypeEnv SecretType = "env"

	DifyPluginMetaVersion string = "v1"
)

const (
	DifyPluginContainerName = "dify-plugin"
	BuilderContainerName    = "builder"
)
