package worker

import (
	"fmt"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterpriseent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

type workerTestRepos struct {
	enterprise   basedata.EnterpriseClient
	environments biz.EnvironmentRepo
	deployments  biz.DeploymentRepo
	revisions    biz.DeploymentRevisionRepo
	retirements  biz.RevisionRetirementRepo
	runners      biz.RunnerRepo
}

func mustNewWorkerTestRepos() *workerTestRepos {
	ds := testdb.NewUniqueTestDataSource()
	enterpriseClient, err := basedata.NewEnterpriseClientWithMigrateForTest(ds)
	if err != nil {
		panic(fmt.Errorf("create appdeploy worker test database: %w", err))
	}
	return &workerTestRepos{
		enterprise:   enterpriseClient,
		environments: appdeploydata.NewEnvironmentRepo(enterpriseClient),
		deployments:  appdeploydata.NewDeploymentRepo(enterpriseClient, nil),
		revisions:    appdeploydata.NewDeploymentRevisionRepo(enterpriseClient),
		retirements:  appdeploydata.NewRevisionRetirementRepo(enterpriseClient),
		runners:      appdeploydata.NewRunnerRepo(enterpriseClient),
	}
}

func (r *workerTestRepos) close() error {
	return (*enterpriseent.Client)(r.enterprise).Close()
}
