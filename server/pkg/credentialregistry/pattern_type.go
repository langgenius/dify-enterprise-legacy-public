package credentialregistry

type PatternType string

const (
	PatternTypeUnknown       PatternType = "Unknown"
	PatternTypeToolProvider  PatternType = "ToolProvider"
	PatternTypeModelProvider PatternType = "ModelProvider"
	PatternTypeLoadBalancing PatternType = "LoadBalancing"
)

func (pt PatternType) String() string {
	return string(pt)
}
