package dr

import "time"

// DesiredState is the domain representation of a desired state row.
type DesiredState struct {
	InstanceName string
	PluginUID    string
	PluginID     string
	DisplayName  string
	Builder      string
	ImageRef     *string
	RestartNonce string
	Generation   int64
	DeletedAt    *time.Time
	UpdatedAt    time.Time
}

// DesiredStateSummary is a lightweight projection for incremental scan.
type DesiredStateSummary struct {
	InstanceName string
	Generation   int64
	DeletedAt    *time.Time
	UpdatedAt    time.Time
}

// DesiredConfig is the domain representation of a desired config row.
type DesiredConfig struct {
	InstanceName  string
	PluginUID     string
	EnvJSON       string
	ResourceJSON  string
	Replica       int
	ConfigVersion int64
	DeletedAt     *time.Time
	UpdatedAt     time.Time
}

// DesiredConfigSummary is a lightweight projection for incremental config scan.
type DesiredConfigSummary struct {
	InstanceName  string
	ConfigVersion int64
	DeletedAt     *time.Time
	UpdatedAt     time.Time
}

// ClusterObserved is the domain representation of an observed record.
type ClusterObserved struct {
	ID                      int
	ClusterID               string
	InstanceName            string
	ObservedGeneration      int64 // only advanced on successful apply
	ObservedConfigVer       int64
	LastAttemptedGeneration int64 // advanced on every attempt (success or failure)
	LastStatus              string
	AttemptCount            int
}

// ClusterHeartbeat is the domain representation of a cluster heartbeat.
type ClusterHeartbeat struct {
	ClusterID  string
	LastSeenAt time.Time
}
