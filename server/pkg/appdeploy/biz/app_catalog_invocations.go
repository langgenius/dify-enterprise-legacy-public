package biz

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/google/uuid"
)

type AppCatalogInvocations struct {
	Total        int64
	Environments []AppCatalogEnvironmentInvocations
}

type AppCatalogEnvironmentInvocations struct {
	EnvironmentID string
	Environment   *Environment
	Count         int64
}

// Dify counts the built-in calls; the ledger's own logs count every other environment.
func withBuiltInInvocations(managed AppInvocations, rows []*AppCatalogRow) AppInvocations {
	out := make(AppInvocations, len(managed))
	for appID, counts := range managed {
		out[appID] = maps.Clone(counts)
	}
	for _, row := range rows {
		if row.BuiltIn.Invocations == 0 {
			continue
		}
		if out[row.ID] == nil {
			out[row.ID] = map[string]int64{}
		}
		out[row.ID][""] = row.BuiltIn.Invocations
	}
	return out
}

// Apps no environment runs show no count, so they trail in either direction.
func rankAppsByInvocations(
	rows []*AppCatalogRow,
	deployed map[uuid.UUID][]AppCatalogEnvironment,
	invocations AppInvocations,
	order AppCatalogSortOrder,
) []*AppCatalogRow {
	type rankedApp struct {
		row      *AppCatalogRow
		deployed bool
		total    int64
	}
	apps := make([]rankedApp, 0, len(rows))
	for _, row := range rows {
		ranked := rankedApp{row: row, deployed: row.BuiltIn.Published || len(deployed[row.ID]) > 0}
		if ranked.deployed {
			ranked.total = appInvocationTotal(invocations[row.ID])
		}
		apps = append(apps, ranked)
	}
	slices.SortFunc(apps, func(a, b rankedApp) int {
		if a.deployed != b.deployed {
			if a.deployed {
				return -1
			}
			return 1
		}
		if byTotal := cmp.Compare(a.total, b.total); byTotal != 0 {
			if order == AppCatalogSortOrderAscending {
				return byTotal
			}
			return -byTotal
		}
		if byTime := b.row.CreatedAt.Compare(a.row.CreatedAt); byTime != 0 {
			return byTime
		}
		return bytes.Compare(b.row.ID[:], a.row.ID[:])
	})
	out := make([]*AppCatalogRow, 0, len(apps))
	for _, ranked := range apps {
		out = append(out, ranked.row)
	}
	return out
}

func appInvocationTotal(counts map[string]int64) int64 {
	var total int64
	for _, count := range counts {
		total += count
	}
	return total
}

func (uc *AppCatalogUsecase) attachInvocations(
	ctx context.Context,
	items []*AppCatalogItem,
	invocations AppInvocations,
) error {
	var named map[uuid.UUID]*Environment
	for _, item := range items {
		if len(item.Environments) == 0 {
			continue
		}
		counts := invocations[item.AppID]
		out := &AppCatalogInvocations{Total: appInvocationTotal(counts)}
		listed := make(map[string]bool, len(item.Environments))
		for _, deployed := range item.Environments {
			id := ""
			if !deployed.BuiltIn() {
				id = deployed.Environment.ID.String()
			}
			listed[id] = true
			out.Environments = append(out.Environments, AppCatalogEnvironmentInvocations{
				EnvironmentID: id,
				Environment:   deployed.Environment,
				Count:         counts[id],
			})
		}
		for _, id := range slices.Sorted(maps.Keys(counts)) {
			if listed[id] {
				continue
			}
			extra := AppCatalogEnvironmentInvocations{EnvironmentID: id, Count: counts[id]}
			if parsed, err := uuid.Parse(id); err == nil {
				if named == nil {
					var err error
					if named, err = uc.environmentsByID(ctx); err != nil {
						return err
					}
				}
				extra.Environment = named[parsed]
			}
			out.Environments = append(out.Environments, extra)
		}
		item.Invocations = out
	}
	return nil
}

func (uc *AppCatalogUsecase) environmentsByID(ctx context.Context) (map[uuid.UUID]*Environment, error) {
	environments, err := uc.environments.List(ctx, ListEnvironmentsFilter{})
	if err != nil {
		return nil, fmt.Errorf("app catalog: read environments: %w", err)
	}
	out := make(map[uuid.UUID]*Environment, len(environments))
	for _, environment := range environments {
		out[environment.ID] = environment
	}
	return out, nil
}
