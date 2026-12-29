package membersync

import (
	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyapp"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difydocument"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/message"
)

func workspaceAppIDs(workspaceID uuid.UUID) *sql.Selector {
	t := sql.Table(difyapp.Table)
	return sql.Select(t.C(difyapp.FieldID)).From(t).Where(sql.EQ(t.C(difyapp.FieldTenantID), workspaceID))
}

func workspaceMessageIDs(workspaceID uuid.UUID) *sql.Selector {
	t := sql.Table(message.Table)
	return sql.Select(t.C(message.FieldID)).From(t).Where(sql.In(t.C(message.FieldAppID), workspaceAppIDs(workspaceID)))
}

func workspaceDocumentIDs(workspaceID uuid.UUID) *sql.Selector {
	t := sql.Table(difydocument.Table)
	return sql.Select(t.C(difydocument.FieldID)).From(t).Where(sql.EQ(t.C(difydocument.FieldTenantID), workspaceID))
}

// columnIn limits a query to rows whose column value is among the ids selected.
func columnIn(column string, ids *sql.Selector) func(*sql.Selector) {
	return func(s *sql.Selector) {
		s.Where(sql.In(s.C(column), ids))
	}
}
