package resourcegroup

// Redis key prefixes for resource group identity caching.
const (
	APITokenKeyPrefix = "rg:apitoken:" // token → app_id cache
	AppCodeKeyPrefix  = "rg:appcode:"  // app_code → app_id cache
)
