package biz

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

// AppCatalogSource is Dify's own reading of the apps Studio shows, together
// with the state of their built-in environment. Enterprise never reads Dify's
// tables for these; everything here comes over the inner API.
type AppCatalogSource interface {
	List(ctx context.Context, query AppCatalogSourceQuery) (AppCatalogSourcePage, error)
	// Get fails with ErrAppNotFound for an app Studio does not show.
	Get(ctx context.Context, appID uuid.UUID) (*AppCatalogSourceDetail, error)
}

// AppCatalogSourceQuery sorts only by what Dify can order on: name or creation time.
type AppCatalogSourceQuery struct {
	Search       string
	WorkspaceIDs []uuid.UUID
	Modes        []string
	SortBy       AppCatalogSortBy
	SortOrder    AppCatalogSortOrder
	Page         pagination.PageOption
}

type AppCatalogRow struct {
	ID             uuid.UUID
	WorkspaceID    uuid.UUID
	WorkspaceName  string
	Creator        *AppCatalogCreator
	Name           string
	Mode           string
	IconType       string
	Icon           string
	IconBackground string
	CreatedAt      time.Time
	BuiltIn        AppCatalogBuiltInSummary
}

type AppCatalogBuiltInSummary struct {
	// The built-in environment serves the app: a published version, or a mode with no publish step at all.
	Published bool
	// Invocations over RecentActivityWindow.
	Invocations int64
}

type AppCatalogSourcePage struct {
	Rows  []*AppCatalogRow
	Total int32
}

type AppCatalogSourceDetail struct {
	*AppCatalogRow
	// Nil when nothing is published, and always for chat, completion and agent-chat apps.
	Version      *ConsoleWorkflowVersion
	VersionCount uint32
	PublishedAt  *time.Time
	Access       AppCatalogAccess
	// Over RecentActivityWindow, like BuiltIn.Invocations.
	FailedInvocations int64
	LastInvokedAt     *time.Time
}

// Exact while Studio's history still holds every version up to the newest; a
// deleted one leaves the count short, and a number past the count reads unknown.
func (d *AppCatalogSourceDetail) versionsBehind() *uint32 {
	if d.Version == nil || d.Version.VersionNumber == nil {
		return nil
	}
	number := *d.Version.VersionNumber
	if number < 1 || uint32(number) > d.VersionCount {
		return nil
	}
	behind := d.VersionCount - uint32(number)
	return &behind
}
