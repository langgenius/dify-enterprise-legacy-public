package biz

import (
	"fmt"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway-conf/v1"
)

// TemplateResolver maps a create request's template to a warm pool name.
type TemplateResolver struct {
	defaultTemplate string
	warmPoolName    string
}

// NewTemplateResolver builds a resolver from the gateway config.
func NewTemplateResolver(c *conf.Server) *TemplateResolver {
	return &TemplateResolver{
		defaultTemplate: c.SandboxGateway.DefaultTemplate,
		warmPoolName:    c.SandboxGateway.WarmPoolName,
	}
}

// Resolve returns the effective template and the warm pool name.
// An empty request template falls back to the configured default.
func (r *TemplateResolver) Resolve(template string) (resolvedTemplate, warmPool string, err error) {
	if template == "" {
		template = r.defaultTemplate
	}
	if template == "" {
		return "", "", fmt.Errorf("no template specified and no default template configured")
	}
	return template, r.warmPoolName, nil
}
