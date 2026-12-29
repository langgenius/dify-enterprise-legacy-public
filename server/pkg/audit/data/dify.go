package data

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/dataset"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyaccount"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyapitoken"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyapp"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difydocument"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difysite"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/tenant"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/tenantaccountjoin"
)

type difyRepo struct {
	data   *Data
	logger *slog.Logger
}

// GetTenantAccountJoin implements biz.DifyRepo.
func (d *difyRepo) ListTenantAccountJoin(ctx context.Context, selector *biz.TenantAccountJoinSelector) ([]*biz.TenantAccountJoin, error) {
	predicates := []predicate.TenantAccountJoin{}
	if selector.TenantID != uuid.Nil {
		predicates = append(predicates, tenantaccountjoin.TenantIDEQ(selector.TenantID))
	}
	if selector.AccountID != uuid.Nil {
		predicates = append(predicates, tenantaccountjoin.AccountIDEQ(selector.AccountID))
	}
	if selector.InvitedBy != uuid.Nil {
		predicates = append(predicates, tenantaccountjoin.InvitedByEQ(selector.InvitedBy))
	}
	if selector.Role != nil {
		predicates = append(predicates, tenantaccountjoin.RoleEQ(*selector.Role))
	}
	joins, err := d.data.difyClient.TenantAccountJoin.Query().
		Where(predicates...).All(ctx)
	if err != nil {
		return nil, err
	}

	ret := make([]*biz.TenantAccountJoin, 0, len(joins))
	for _, join := range joins {
		ret = append(ret, &biz.TenantAccountJoin{
			TenantID:  join.TenantID,
			AccountID: join.AccountID,
			Role:      join.Role,
			InvitedBy: join.InvitedBy,
			Current:   join.Current,
			CreatedAt: join.CreatedAt,
		})
	}

	return ret, nil
}

// GetAccountByEmail implements biz.DifyRepo.
func (d *difyRepo) GetAccountByEmail(ctx context.Context, email string) (*biz.Account, error) {
	account, err := d.data.difyClient.DifyAccount.Query().
		Where(difyaccount.EmailEQ(email)).
		Only(ctx)
	if err != nil {
		// d.logger.Errorf("failed to get account by email %s: %v", email, err)
		return nil, err
	}

	avatar := ""
	if account.Avatar != nil {
		avatar = *account.Avatar
	}
	return &biz.Account{
		ID:           account.ID,
		Email:        account.Email,
		Avatar:       avatar,
		Name:         account.Name,
		Status:       account.Status,
		CreatedAt:    account.CreatedAt,
		LastActiveAt: account.LastActiveAt,
	}, nil
}

// GetApiTokenByID implements biz.DifyRepo.
func (d *difyRepo) GetApiTokenByID(ctx context.Context, tokenID string) (*biz.DifyApiToken, error) {
	token, err := d.data.difyClient.DifyApiToken.Query().
		Where(difyapitoken.IDEQ(uuid.MustParse(tokenID))).
		Only(ctx)
	if err != nil {
		// d.logger.Errorf("failed to get API token by ID %s: %v", tokenID, err)
		return nil, err
	}
	return &biz.DifyApiToken{
		ID:         token.ID,
		AppID:      token.AppID,
		TenantID:   token.TenantID,
		Type:       token.Type,
		Token:      token.Token,
		LastUsedAt: token.LastUsedAt,
		CreatedAt:  token.CreatedAt,
	}, nil
}

// GetTenant implements biz.DifyRepo.
func (d *difyRepo) GetTenantByID(ctx context.Context, tenantID string) (*biz.Tenant, error) {
	tenant, err := d.data.difyClient.Tenant.Query().
		Where(tenant.IDEQ(uuid.MustParse(tenantID))).
		Only(ctx)
	if err != nil {
		// d.logger.Errorf("failed to get tenant by ID %s: %v", tenantID, err)
		return nil, err
	}
	return &biz.Tenant{
		ID:        tenant.ID,
		Name:      tenant.Name,
		Status:    tenant.Status,
		CreatedAt: tenant.CreatedAt,
	}, nil
}

// GetAppByID implements biz.DifyRepo.
func (d *difyRepo) GetAppByID(ctx context.Context, appID string) (*biz.App, error) {
	app, err := d.data.difyClient.DifyApp.Query().
		Where(difyapp.IDEQ(uuid.MustParse(appID))).
		Only(ctx)
	if err != nil {
		// d.logger.Errorf("failed to get app by ID %s: %v", appID, err)
		return nil, err
	}
	return &biz.App{
		ID:        app.ID,
		TenantID:  app.TenantID,
		Name:      app.Name,
		Mode:      app.Mode,
		CreatedAt: app.CreatedAt,
		UpdatedAt: app.UpdatedAt,
		CreatedBy: app.CreatedBy,
	}, nil
}

// GetDatasetByID implements biz.DifyRepo.
func (d *difyRepo) GetDatasetByID(ctx context.Context, datasetID string) (*biz.Dataset, error) {
	dataset, err := d.data.difyClient.Dataset.Query().
		Where(dataset.IDEQ(uuid.MustParse(datasetID))).
		Only(ctx)
	if err != nil {
		// d.logger.Errorf("failed to get dataset by ID %s: %v", datasetID, err)
		return nil, err
	}
	return &biz.Dataset{
		ID:        dataset.ID,
		TenantID:  dataset.TenantID,
		Name:      dataset.Name,
		CreatedAt: dataset.CreatedAt,
		UpdatedAt: dataset.UpdatedAt,
		CreatedBy: dataset.CreatedBy,
	}, nil
}

// GetDocumentByID implements biz.DifyRepo.
func (d *difyRepo) GetDocumentByID(ctx context.Context, documentID string) (*biz.Document, error) {
	document, err := d.data.difyClient.DifyDocument.Query().
		Where(difydocument.IDEQ(uuid.MustParse(documentID))).
		Only(ctx)
	if err != nil {
		// d.logger.Errorf("failed to get document by ID %s: %v", documentID, err)
		return nil, err
	}
	return &biz.Document{
		ID:          document.ID,
		DatasetID:   document.DatasetID,
		TenantID:    document.TenantID,
		CreatedFrom: document.CreatedFrom,
		CreatedBy:   document.CreatedBy,
		CreatedAt:   document.CreatedAt,
		UpdatedAt:   document.UpdatedAt,
		Name:        document.Name,
		FileID:      document.FileID,
	}, nil
}

// GetSiteByID implements biz.DifyRepo.
func (d *difyRepo) GetSiteByID(ctx context.Context, siteID string) (*biz.Site, error) {
	site, err := d.data.difyClient.DifySite.Query().
		Where(difysite.IDEQ(uuid.MustParse(siteID))).
		Only(ctx)
	if err != nil {
		// d.logger.Errorf("failed to get site by ID %s: %v", siteID, err)
		return nil, err
	}
	return &biz.Site{
		ID:        site.ID,
		AppID:     site.AppID,
		Code:      site.Code,
		Title:     site.Title,
		CreatedAt: site.CreatedAt,
		UpdatedAt: site.UpdatedAt,
		CreatedBy: site.CreatedBy,
	}, nil
}

// GetAccountByID implements biz.DifyRepo.
func (d *difyRepo) GetAccountByID(ctx context.Context, userID string) (*biz.Account, error) {
	account, err := d.data.difyClient.DifyAccount.Query().
		Where(difyaccount.IDEQ(uuid.MustParse(userID))).
		Only(ctx)
	if err != nil {
		// d.logger.Errorf("failed to get account by ID %s: %v", userID, err)
		return nil, err
	}

	avatar := ""
	if account.Avatar != nil {
		avatar = *account.Avatar
	}
	return &biz.Account{
		ID:           account.ID,
		Email:        account.Email,
		Avatar:       avatar,
		Name:         account.Name,
		Status:       account.Status,
		CreatedAt:    account.CreatedAt,
		LastActiveAt: account.LastActiveAt,
	}, nil
}

func NewDifyRepo(data *Data, logger *slog.Logger) biz.DifyRepo {
	return &difyRepo{data: data, logger: logger}
}
