package data

import (
	"context"

	"entgo.io/ent/dialect/sql/schema"
	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/migrate"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	"github.com/langgenius/dify-enterprise/pkg/plugin/dr"
	_ "github.com/lib/pq"
)

var (
	RulesClient *RulesUsecase

	// IMPORTANT: enterprise only, required nil check before use
	PluginConfigRepo plugin.PluginInstanceConfigRepository

	// DRCoordinator is set once during Run() before any HTTP handler fires.
	// It is never reset after initialisation. Nil when v1-only mode.
	// Always nil-check before use.
	DRCoordinator *dr.Coordinator
)

func NewEntClient(conf *config.Data, drEnabled bool) (*RulesUsecase, error) {
	dataSource, err := common.ConfigFromDbInstance(conf.DbInstance, conf.PluginDb)
	if err != nil {
		return nil, err
	}
	client, err := data.NewPluginClient(dataSource)
	if err != nil {
		return nil, err
	}
	tables := []*schema.Table{
		migrate.SelectorRulesTable,
	}
	if drEnabled {
		tables = append(tables,
			migrate.PluginClusterHeartbeatTable,
			migrate.PluginClusterObservedTable,
			migrate.PluginDesiredStatesTable,
			migrate.PluginDesiredConfigsTable,
			migrate.PluginInstanceSeqTable,
		)
	}
	if err := migrate.Create(context.Background(), client.Schema, tables); err != nil {
		return nil, err
	}
	return &RulesUsecase{
		client: client,
	}, nil
}

type RulesUsecase struct {
	client *ent.Client
}

type Rules struct {
	Name    string
	Keyword string
	Runner  string
	Builder string
	Load    string
}

func (e *RulesUsecase) List(ctx context.Context) ([]Rules, error) {
	rs, err := e.client.SelectorRules.Query().All(ctx)
	if err != nil {
		return nil, err
	}
	res := []Rules{}
	for _, v := range rs {
		res = append(res, Rules{
			Name:    v.Name,
			Keyword: v.Keyword,
			Runner:  v.Runner,
			Builder: v.Builder,
			Load:    v.Load,
		})
	}
	return res, nil
}
