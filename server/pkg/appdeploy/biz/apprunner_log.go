package biz

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
)

type AppRunnerLogCreatedByRole string

const (
	AppRunnerLogCreatedByRoleAccount AppRunnerLogCreatedByRole = "account"
	AppRunnerLogCreatedByRoleEndUser AppRunnerLogCreatedByRole = "end_user"
)

// AppRunnerLogStatus is the outcome of one run, spelled exactly as
// graphon's WorkflowExecutionStatus writes it. Both stores record what the
// engine reported -- Dify's workflow_runs.status is that same enum -- so the
// console reads one vocabulary and has nothing to translate. Graphon's
// "scheduled" is absent because graphon itself never writes it.
type AppRunnerLogStatus string

const (
	AppRunnerLogStatusRunning          AppRunnerLogStatus = "running"
	AppRunnerLogStatusSucceeded        AppRunnerLogStatus = "succeeded"
	AppRunnerLogStatusFailed           AppRunnerLogStatus = "failed"
	AppRunnerLogStatusPartialSucceeded AppRunnerLogStatus = "partial-succeeded"
	AppRunnerLogStatusStopped          AppRunnerLogStatus = "stopped"
	AppRunnerLogStatusPaused           AppRunnerLogStatus = "paused"
)

var appRunnerLogStatuses = []AppRunnerLogStatus{
	AppRunnerLogStatusRunning,
	AppRunnerLogStatusSucceeded,
	AppRunnerLogStatusFailed,
	AppRunnerLogStatusPartialSucceeded,
	AppRunnerLogStatusStopped,
	AppRunnerLogStatusPaused,
}

func (s AppRunnerLogStatus) Valid() bool {
	return slices.Contains(appRunnerLogStatuses, s)
}

type AppRunnerLogSource string

const (
	AppRunnerLogSourceWebApp     AppRunnerLogSource = "web-app"
	AppRunnerLogSourceServiceAPI AppRunnerLogSource = "service-api"
	AppRunnerLogSourceTrigger    AppRunnerLogSource = "trigger"
	AppRunnerLogSourceExplore    AppRunnerLogSource = "explore"
	AppRunnerLogSourceDebugger   AppRunnerLogSource = "debugger"
	AppRunnerLogSourceValidation AppRunnerLogSource = "validation"
	AppRunnerLogSourceOpenAPI    AppRunnerLogSource = "openapi"
)

var appRunnerLogSources = []AppRunnerLogSource{
	AppRunnerLogSourceWebApp,
	AppRunnerLogSourceServiceAPI,
	AppRunnerLogSourceTrigger,
	AppRunnerLogSourceExplore,
	AppRunnerLogSourceDebugger,
	AppRunnerLogSourceValidation,
	AppRunnerLogSourceOpenAPI,
}

func (s AppRunnerLogSource) Valid() bool {
	return slices.Contains(appRunnerLogSources, s)
}

// AppRunnerLogScope picks which store answers a query rather than
// which rows match it: runs against a managed environment land in the
// enterprise table, and the built-in runtime keeps its own record.
type AppRunnerLogScope string

const (
	AppRunnerLogScopeAll     AppRunnerLogScope = "all"
	AppRunnerLogScopeManaged AppRunnerLogScope = "managed"
	AppRunnerLogScopeBuiltIn AppRunnerLogScope = "built_in"
)

var appRunnerLogScopes = []AppRunnerLogScope{
	AppRunnerLogScopeAll,
	AppRunnerLogScopeManaged,
	AppRunnerLogScopeBuiltIn,
}

func (s AppRunnerLogScope) Valid() bool {
	return slices.Contains(appRunnerLogScopes, s)
}

func (s AppRunnerLogScope) IncludesManaged() bool {
	return s == AppRunnerLogScopeAll || s == AppRunnerLogScopeManaged
}

func (s AppRunnerLogScope) IncludesBuiltIn() bool {
	return s == AppRunnerLogScopeAll || s == AppRunnerLogScopeBuiltIn
}

type AppRunnerLogEntry struct {
	ID                      uuid.UUID
	Timestamp               time.Time
	TraceID                 string
	WorkflowID              string
	WorkflowStatus          AppRunnerLogStatus
	WorkflowDurationSeconds float64
	WorkflowTotalTokens     int64
	AppID                   uuid.UUID
	TenantID                string
	EnvironmentID           string
	DeploymentID            string
	RevisionID              string
	CreatedBy               string
	CreatedByRole           AppRunnerLogCreatedByRole
	Source                  AppRunnerLogSource
	WorkflowError           string
	CreatedAt               time.Time
}

// VersionKey names this row's entry in AppRunnerLogPage.Versions. A managed run
// serves a deployment revision; a built-in run serves the workflow version
// itself and has no revision to name.
func (e *AppRunnerLogEntry) VersionKey() string {
	if e.RevisionID != "" {
		return e.RevisionID
	}
	return e.WorkflowID
}

type AppRunnerLogSelector struct {
	Scope           AppRunnerLogScope
	WorkspaceIDIn   []string
	EnvironmentIDIn []string
	DeploymentIDIn  []string
	AppIDIn         []uuid.UUID
	AppNameContains string
	StatusIn        []AppRunnerLogStatus
	SourceIn        []AppRunnerLogSource
	Since           time.Time
	Until           time.Time
	CreatedByEquals string
}

// validate rejects a window no store can answer and returns the selector
// narrowed to the lookback edge.
func (s AppRunnerLogSelector) validate(
	op string,
	lookback AppRunnerLogLookback,
) (AppRunnerLogSelector, error) {
	if !s.Scope.Valid() {
		return s, fmt.Errorf("app runner log %s: unknown environment scope %q: %w", op, s.Scope, ErrInvalidArgument)
	}
	if s.Since.IsZero() || s.Until.IsZero() {
		return s, fmt.Errorf("app runner log %s: since and until are required: %w", op, ErrInvalidArgument)
	}
	if !s.Since.Before(s.Until) {
		return s, fmt.Errorf("app runner log %s: since must be strictly before until: %w", op, ErrInvalidArgument)
	}
	s.Since = lookback.ClampSince(s.Since, timeNow())
	return s, nil
}

// reachesNothing reports a window the lookback closed entirely, which is an
// empty answer rather than a failure -- the console reports lookback_start to
// say why. Every store spells the window as timestamp >= Since AND < Until, so
// a caller that skips this check still reads nothing; it only spares the trip.
func (s AppRunnerLogSelector) reachesNothing() bool {
	return !s.Since.Before(s.Until)
}

// readsBuiltIn is false the moment a query names an environment or a
// deployment. Dify's workflow_runs has no column for either, so a run the
// built-in runtime served belongs to neither and can only answer such a query
// with the rows the filter set out to exclude.
func (s AppRunnerLogSelector) readsBuiltIn() bool {
	return s.Scope.IncludesBuiltIn() && len(s.EnvironmentIDIn) == 0 && len(s.DeploymentIDIn) == 0
}

// AppRunnerLogCursor is a position in the (timestamp, id) ordering the list
// walks. Both halves are needed: timestamps collide.
type AppRunnerLogCursor struct {
	Timestamp time.Time
	ID        uuid.UUID
}

type AppRunnerLogPageDirection string

const (
	AppRunnerLogNewestFirst AppRunnerLogPageDirection = "newest_first"
	AppRunnerLogOldestFirst AppRunnerLogPageDirection = "oldest_first"
)

// AppRunnerLogPageQuery walks the hot table from Cursor, exclusive, in
// Direction. A nil cursor starts at whichever end Direction reads from.
type AppRunnerLogPageQuery struct {
	Selector  AppRunnerLogSelector
	Cursor    *AppRunnerLogCursor
	Direction AppRunnerLogPageDirection
	Limit     int
}

// AppRunnerLogPage always reads newest first, whichever way the query walked,
// so a caller never has to reverse a page it asked for backwards.
type AppRunnerLogPage struct {
	Rows     []*AppRunnerLogEntry
	Names    AppRunnerLogNames
	Versions map[string]AppRunnerLogVersion
	Newest   *AppRunnerLogCursor
	Oldest   *AppRunnerLogCursor
	HasNewer bool
	HasOlder bool
}

// appRunnerLogStore is one record of app runner logs. The
// selector names which of them can answer, and every read a listing does is a
// read each of them answers the same way, so the reader merges rather than
// branches.
type appRunnerLogStore interface {
	ListKeyset(ctx context.Context, query AppRunnerLogPageQuery) ([]*AppRunnerLogEntry, error)
	Count(ctx context.Context, sel AppRunnerLogSelector) (int64, error)
}

type AppRunnerLogRepo interface {
	appRunnerLogStore

	CountByEnvironment(ctx context.Context, sel AppRunnerLogSelector) (map[string]int64, error)
	CountByDeployment(ctx context.Context, sel AppRunnerLogSelector) (map[string]int64, error)
	CountByAppEnvironment(ctx context.Context, sel AppRunnerLogSelector) (map[uuid.UUID]map[string]int64, error)
	LatestByEnvironment(ctx context.Context, sel AppRunnerLogSelector) (map[string]time.Time, error)
}

// BuiltInAppRunnerLogRepo is the other half of a listing: the runs
// the built-in runtime served, which Dify records itself and which carry no
// environment, deployment or revision.
type BuiltInAppRunnerLogRepo interface {
	appRunnerLogStore

	Versions(ctx context.Context, rows []*AppRunnerLogEntry) (map[string]AppRunnerLogVersion, error)
}

// appRunnerLogStores holds both records so a selector can be turned
// into the stores that answer it.
type appRunnerLogStores struct {
	managed AppRunnerLogRepo
	builtIn BuiltInAppRunnerLogRepo
}

func (s appRunnerLogStores) reading(sel AppRunnerLogSelector) []appRunnerLogStore {
	var stores []appRunnerLogStore
	if sel.Scope.IncludesManaged() {
		stores = append(stores, s.managed)
	}
	if sel.readsBuiltIn() {
		stores = append(stores, s.builtIn)
	}
	return stores
}

// listKeyset reads the same page from every store the selector routes to and
// keeps the answers apart, because only the store that produced a row can name
// its version and neither reader understands the other database's ids.
func (s appRunnerLogStores) listKeyset(
	ctx context.Context,
	query AppRunnerLogPageQuery,
) (appRunnerLogRows, error) {
	var read appRunnerLogRows
	group, groupCtx := errgroup.WithContext(ctx)
	if query.Selector.Scope.IncludesManaged() {
		group.Go(func() (err error) {
			read.managed, err = s.managed.ListKeyset(groupCtx, query)
			return err
		})
	}
	if query.Selector.readsBuiltIn() {
		group.Go(func() (err error) {
			read.builtIn, err = s.builtIn.ListKeyset(groupCtx, query)
			return err
		})
	}
	// The stores answer from separate databases and neither read informs the
	// other, so a page costs the slower of the two rather than their sum.
	return read, group.Wait()
}

// appRunnerLogRows is a read kept split by the store that answered it.
type appRunnerLogRows struct {
	managed []*AppRunnerLogEntry
	builtIn []*AppRunnerLogEntry
}

// narrowTo carries the split across the page cut. The cut runs over the merge,
// so which store produced a surviving row has to be remembered here rather than
// read back off the row afterwards.
func (r appRunnerLogRows) narrowTo(rows []*AppRunnerLogEntry) appRunnerLogRows {
	builtIn := make(map[*AppRunnerLogEntry]bool, len(r.builtIn))
	for _, row := range r.builtIn {
		builtIn[row] = true
	}
	var kept appRunnerLogRows
	for _, row := range rows {
		if builtIn[row] {
			kept.builtIn = append(kept.builtIn, row)
			continue
		}
		kept.managed = append(kept.managed, row)
	}
	return kept
}

type AppRunnerLogUsecase struct {
	stores   appRunnerLogStores
	names    *AppRunnerLogNameReader
	versions *AppRunnerLogVersionReader
	lookback AppRunnerLogLookback
}

func NewAppRunnerLogUsecase(
	managed AppRunnerLogRepo,
	builtIn BuiltInAppRunnerLogRepo,
	names *AppRunnerLogNameReader,
	versions *AppRunnerLogVersionReader,
	lookback AppRunnerLogLookback,
) *AppRunnerLogUsecase {
	return &AppRunnerLogUsecase{
		stores:   appRunnerLogStores{managed: managed, builtIn: builtIn},
		names:    names,
		versions: versions,
		lookback: lookback,
	}
}

func (uc *AppRunnerLogUsecase) Page(ctx context.Context, query AppRunnerLogPageQuery) (AppRunnerLogPage, error) {
	empty := AppRunnerLogPage{
		Names:    emptyAppRunnerLogNames(),
		Versions: map[string]AppRunnerLogVersion{},
	}
	var err error
	if query.Selector, err = query.Selector.validate("page", uc.lookback); err != nil {
		return empty, err
	}
	if query.Limit <= 0 {
		return empty, fmt.Errorf("app runner log page: limit must be positive: %w", ErrInvalidArgument)
	}
	if query.Selector.reachesNothing() {
		return empty, nil
	}

	// limit+1 rows are fetched to detect a next page. Each store is asked for
	// that row, so the merged head of them all is complete however the rows
	// happen to interleave.
	probe := query
	probe.Limit = query.Limit + 1
	read, err := uc.stores.listKeyset(ctx, probe)
	if err != nil {
		return empty, fmt.Errorf("app runner log page: %w", err)
	}

	page := appRunnerLogPageOf(slices.Concat(read.managed, read.builtIn), query)
	// Both readers take the finished page and neither needs what the other
	// finds, so the names and the versions are looked up at the same time.
	owned := read.narrowTo(page.Rows)
	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() (err error) {
		page.Names, err = uc.names.Names(groupCtx, page.Rows)
		return err
	})
	group.Go(func() (err error) {
		page.Versions, err = uc.pageVersions(groupCtx, owned)
		return err
	})
	if err := group.Wait(); err != nil {
		return empty, err
	}
	return page, nil
}

// pageVersions lets each store answer for the rows it owns. The two key the
// result differently -- a revision id against a workflow id -- which is what
// AppRunnerLogEntry.VersionKey resolves for the caller.
func (uc *AppRunnerLogUsecase) pageVersions(
	ctx context.Context,
	rows appRunnerLogRows,
) (map[string]AppRunnerLogVersion, error) {
	versions := map[string]AppRunnerLogVersion{}
	if len(rows.builtIn) > 0 {
		builtIn, err := uc.stores.builtIn.Versions(ctx, rows.builtIn)
		if err != nil {
			return nil, err
		}
		maps.Copy(versions, builtIn)
	}
	if len(rows.managed) > 0 {
		managed, err := uc.versions.Versions(ctx, rows.managed)
		if err != nil {
			return nil, err
		}
		maps.Copy(versions, managed)
	}
	return versions, nil
}

func (uc *AppRunnerLogUsecase) Count(ctx context.Context, sel AppRunnerLogSelector) (int64, error) {
	sel, err := sel.validate("count", uc.lookback)
	if err != nil {
		return 0, err
	}
	if sel.reachesNothing() {
		return 0, nil
	}
	// Counting a window is the expensive half of the summary, and each store
	// scans its own, so they scan at the same time.
	stores := uc.stores.reading(sel)
	counts := make([]int64, len(stores))
	group, groupCtx := errgroup.WithContext(ctx)
	for i, store := range stores {
		group.Go(func() error {
			count, err := store.Count(groupCtx, sel)
			if err != nil {
				return fmt.Errorf("app runner log count: %w", err)
			}
			counts[i] = count
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return 0, err
	}
	var total int64
	for _, count := range counts {
		total += count
	}
	return total, nil
}

// appRunnerLogPageOf cuts the page out of what the stores answered with. Each
// was asked for one row past the page, so a row left over after the cut is what
// says the walk can go on.
func appRunnerLogPageOf(rows []*AppRunnerLogEntry, query AppRunnerLogPageQuery) AppRunnerLogPage {
	sortAppRunnerLogRows(rows, query.Direction)
	beyondPage := len(rows) > query.Limit
	if beyondPage {
		rows = rows[:query.Limit]
	}
	page := AppRunnerLogPage{Rows: rows}
	if query.Direction == AppRunnerLogOldestFirst {
		slices.Reverse(page.Rows)
		page.HasNewer = beyondPage
		page.HasOlder = query.Cursor != nil
	} else {
		page.HasOlder = beyondPage
		page.HasNewer = query.Cursor != nil
	}
	if len(page.Rows) > 0 {
		newest, oldest := page.Rows[0], page.Rows[len(page.Rows)-1]
		page.Newest = &AppRunnerLogCursor{Timestamp: newest.Timestamp, ID: newest.ID}
		page.Oldest = &AppRunnerLogCursor{Timestamp: oldest.Timestamp, ID: oldest.ID}
	}
	return page
}

// sortAppRunnerLogRows restores the (timestamp, id) order each store already
// walked, so a page merged from both reads the same way either one does.
func sortAppRunnerLogRows(rows []*AppRunnerLogEntry, direction AppRunnerLogPageDirection) {
	slices.SortFunc(rows, func(a, b *AppRunnerLogEntry) int {
		order := compareAppRunnerLogKeys(a, b)
		if direction == AppRunnerLogOldestFirst {
			return order
		}
		return -order
	})
}

func compareAppRunnerLogKeys(a, b *AppRunnerLogEntry) int {
	if order := a.Timestamp.Compare(b.Timestamp); order != 0 {
		return order
	}
	return bytes.Compare(a.ID[:], b.ID[:])
}

type AppRunnerLogNameKind int

const (
	AppRunnerLogKindWorkspace AppRunnerLogNameKind = iota
	AppRunnerLogKindEnvironment
	AppRunnerLogKindApp
)

type AppRunnerLogNameStore interface {
	Names(ctx context.Context, kind AppRunnerLogNameKind, ids []uuid.UUID) (map[uuid.UUID]string, error)
	AccountNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)
	EndUserNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)
}

type AppRunnerLogNames struct {
	Workspace   map[string]string
	Environment map[string]string
	App         map[string]string
	Account     map[string]string
	EndUser     map[string]string
}

type AppRunnerLogNameReader struct {
	store AppRunnerLogNameStore
}

func NewAppRunnerLogNameReader(store AppRunnerLogNameStore) *AppRunnerLogNameReader {
	return &AppRunnerLogNameReader{store: store}
}

func emptyAppRunnerLogNames() AppRunnerLogNames {
	return AppRunnerLogNames{
		Workspace:   map[string]string{},
		Environment: map[string]string{},
		App:         map[string]string{},
		Account:     map[string]string{},
		EndUser:     map[string]string{},
	}
}

func (r *AppRunnerLogNameReader) Names(ctx context.Context, rows []*AppRunnerLogEntry) (AppRunnerLogNames, error) {
	out := emptyAppRunnerLogNames()
	if len(rows) == 0 {
		return out, nil
	}
	if r == nil || r.store == nil {
		return out, fmt.Errorf("app runner log name reader is required")
	}

	workspaceIDs := make([]string, 0, len(rows))
	environmentIDs := make([]string, 0, len(rows))
	appIDs := make([]uuid.UUID, 0, len(rows))
	accountIDs := make([]string, 0, len(rows))
	endUserIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		workspaceIDs = append(workspaceIDs, row.TenantID)
		environmentIDs = append(environmentIDs, row.EnvironmentID)
		appIDs = append(appIDs, row.AppID)
		if row.CreatedByRole == AppRunnerLogCreatedByRoleAccount {
			accountIDs = append(accountIDs, row.CreatedBy)
		}
		if row.CreatedByRole == AppRunnerLogCreatedByRoleEndUser {
			if row.EnvironmentID != "" && row.Source == AppRunnerLogSourceServiceAPI {
				out.EndUser[row.CreatedBy] = row.CreatedBy
			} else {
				endUserIDs = append(endUserIDs, row.CreatedBy)
			}
		}
	}

	if err := r.readKind(ctx, AppRunnerLogKindWorkspace, dedupAppRunnerLogIDs(workspaceIDs), out.Workspace); err != nil {
		return out, err
	}
	if err := r.readKind(ctx, AppRunnerLogKindEnvironment, dedupAppRunnerLogIDs(environmentIDs), out.Environment); err != nil {
		return out, err
	}
	if err := r.readKind(ctx, AppRunnerLogKindApp, dedupAppRunnerLogUUIDs(appIDs), out.App); err != nil {
		return out, err
	}
	accountNames, err := r.store.AccountNames(ctx, dedupAppRunnerLogIDs(accountIDs))
	if err != nil {
		return out, fmt.Errorf("app runner log read account names: %w", err)
	}
	for id, name := range accountNames {
		out.Account[id.String()] = name
	}
	endUserNames, err := r.store.EndUserNames(ctx, dedupAppRunnerLogIDs(endUserIDs))
	if err != nil {
		return out, fmt.Errorf("app runner log read end user names: %w", err)
	}
	for id, name := range endUserNames {
		out.EndUser[id.String()] = name
	}
	return out, nil
}

func (r *AppRunnerLogNameReader) readKind(
	ctx context.Context,
	kind AppRunnerLogNameKind,
	ids []uuid.UUID,
	names map[string]string,
) error {
	if len(ids) == 0 {
		return nil
	}
	readNames, err := r.store.Names(ctx, kind, ids)
	if err != nil {
		return fmt.Errorf("app runner log read names kind %d: %w", kind, err)
	}
	for id, name := range readNames {
		names[id.String()] = name
	}
	return nil
}

func dedupAppRunnerLogIDs(rawIDs []string) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	var ids []uuid.UUID
	for _, raw := range rawIDs {
		if raw == "" {
			continue
		}
		id, err := uuid.Parse(raw)
		if err != nil {
			continue
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}

func dedupAppRunnerLogUUIDs(rawIDs []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	ids := make([]uuid.UUID, 0, len(rawIDs))
	for _, id := range rawIDs {
		if id == uuid.Nil || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}
