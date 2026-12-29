package data

import (
	audit_ent "github.com/langgenius/dify-enterprise/pkg/data/audit/ent"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	plugin_ent "github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
)

func IsNotFound(err error) bool {
	return ent.IsNotFound(err) ||
		audit_ent.IsNotFound(err) ||
		dify_ent.IsNotFound(err) ||
		plugin_ent.IsNotFound(err)
}
