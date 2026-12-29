package main

import (
	"os"

	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/data/migration"
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
)

func runMigrate(args []string) error {
	return migration.RunCLI(args, os.Stdout, func(path string) (*migration.Runner, func(), error) {
		bc, cleanup := bootstrap.MustLoadConfig[conf.Bootstrap](path, bootstrap.WithEnvSource())
		cfg := bc.GetData()
		ds, err := common.ConfigFromDbInstance(cfg.GetDbInstance(), cfg.GetEnterpriseDb())
		if err != nil {
			return nil, cleanup, err
		}
		dsn, err := ds.GetSource()
		if err != nil {
			return nil, cleanup, err
		}
		r, err := migration.Open(cfg.GetDbInstance().GetEngine(), dsn)
		return r, cleanup, err
	})
}
