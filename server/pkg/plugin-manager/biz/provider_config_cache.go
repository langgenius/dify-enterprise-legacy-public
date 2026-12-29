package biz

type ProviderConfigCache struct {
}

func NewProviderConfigCache() *ProviderConfigCache {
	return &ProviderConfigCache{}
}

func (c *ProviderConfigCache) Get() map[string]any {
	return nil
}

func (c *ProviderConfigCache) Set(data map[string]any) {
}
