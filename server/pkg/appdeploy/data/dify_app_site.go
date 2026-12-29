package data

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyapp"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difysite"
)

const difyImageIconType = "image"

type DifyPublicFileURLSettings struct {
	BaseURL    string
	SigningKey string
}

type difyAppSiteRepo struct {
	client        *difyent.Client
	fileURLSigner *difyPublicFileURLSigner
}

type difyPublicFileURLSigner struct {
	fileURL    *url.URL
	signingKey []byte
	now        func() time.Time
	random     io.Reader
}

func NewDifyAppSiteRepo(
	client basedata.DifyClient,
	settings DifyPublicFileURLSettings,
) (biz.AppSiteRepo, error) {
	if client == nil {
		return nil, fmt.Errorf("dify database client is required")
	}
	fileURLSigner, err := newDifyPublicFileURLSigner(settings)
	if err != nil {
		return nil, err
	}
	return &difyAppSiteRepo{
		client:        (*difyent.Client)(client),
		fileURLSigner: fileURLSigner,
	}, nil
}

func newDifyPublicFileURLSigner(settings DifyPublicFileURLSettings) (*difyPublicFileURLSigner, error) {
	fileURL, err := url.Parse(settings.BaseURL)
	if err != nil || fileURL.Scheme == "" || fileURL.Host == "" {
		return nil, fmt.Errorf("dify public file base URL is invalid")
	}
	if fileURL.Scheme != "http" && fileURL.Scheme != "https" {
		return nil, fmt.Errorf("dify public file base URL must use http or https")
	}
	if settings.SigningKey == "" {
		return nil, fmt.Errorf("dify public file signing key is empty")
	}
	return &difyPublicFileURLSigner{
		fileURL:    fileURL,
		signingKey: []byte(settings.SigningKey),
		now:        time.Now,
		random:     rand.Reader,
	}, nil
}

func (r *difyAppSiteRepo) Get(ctx context.Context, tenantID, appID uuid.UUID) (*biz.AppSite, error) {
	exists, err := r.client.DifyApp.Query().
		Where(difyapp.ID(appID), difyapp.TenantID(tenantID)).
		Exist(ctx)
	if err != nil {
		return nil, fmt.Errorf("get dify app: %w", err)
	}
	if !exists {
		return nil, biz.ErrAppNotFound
	}

	site, err := r.client.DifySite.Query().
		Where(difysite.AppID(appID)).
		First(ctx)
	if difyent.IsNotFound(err) {
		return nil, biz.ErrAppSiteNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get dify app site: %w", err)
	}

	iconURL, err := r.fileURLSigner.iconURL(site.IconType, site.Icon)
	if err != nil {
		return nil, fmt.Errorf("build dify site icon URL: %w", err)
	}
	return &biz.AppSite{
		Title:               site.Title,
		IconType:            site.IconType,
		Icon:                site.Icon,
		IconBackground:      site.IconBackground,
		IconURL:             iconURL,
		Description:         site.Description,
		Copyright:           site.Copyright,
		PrivacyPolicy:       site.PrivacyPolicy,
		CustomDisclaimer:    site.CustomDisclaimer,
		DefaultLanguage:     site.DefaultLanguage,
		ShowWorkflowSteps:   site.ShowWorkflowSteps,
		UseIconAsAnswerIcon: site.UseIconAsAnswerIcon,
	}, nil
}

func (s *difyPublicFileURLSigner) iconURL(iconType, icon string) (string, error) {
	if iconType != difyImageIconType || icon == "" {
		return "", nil
	}
	return s.signedFileURL(icon)
}

func (s *difyPublicFileURLSigner) signedFileURL(fileID string) (string, error) {
	nonceBytes := make([]byte, 16)
	if _, err := io.ReadFull(s.random, nonceBytes); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	timestamp := fmt.Sprintf("%d", s.now().Unix())
	nonce := hex.EncodeToString(nonceBytes)
	payload := fmt.Sprintf("file-preview|%s|%s|%s", fileID, timestamp, nonce)
	signer := hmac.New(sha256.New, s.signingKey)
	_, _ = signer.Write([]byte(payload))
	signature := base64.URLEncoding.EncodeToString(signer.Sum(nil))

	fileURL := s.fileURL.JoinPath("files", fileID, "file-preview")
	query := fileURL.Query()
	query.Set("timestamp", timestamp)
	query.Set("nonce", nonce)
	query.Set("sign", signature)
	fileURL.RawQuery = query.Encode()
	return fileURL.String(), nil
}
