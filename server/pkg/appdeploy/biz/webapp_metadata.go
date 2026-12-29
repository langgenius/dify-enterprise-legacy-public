package biz

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/dsl"
)

type AppSiteRepo interface {
	Get(ctx context.Context, tenantID, appID uuid.UUID) (*AppSite, error)
}

type AppSite struct {
	Title               string
	IconType            string
	Icon                string
	IconBackground      string
	IconURL             string
	Description         string
	Copyright           string
	PrivacyPolicy       string
	CustomDisclaimer    string
	DefaultLanguage     string
	ShowWorkflowSteps   bool
	UseIconAsAnswerIcon bool
}

// WebAppChannelPolicy is the channel-level feature policy, independent of the
// app's DSL.
//
// DisabledFeatures are the Dify webapp features this channel cannot serve at
// all: each needs a model call, a moderation pass or a vector store that the
// runner has no route to. They are reported off rather than left out, because
// the Dify web client reads each of these keys unconditionally.
var WebAppChannelPolicy = webAppChannelPolicy{
	Plan:              "",
	CanReplaceLogo:    false,
	RemoveWebAppBrand: false,
	ReplaceWebAppLogo: "",
	DisabledFeatures: []string{
		"text_to_speech",
		"speech_to_text",
		"more_like_this",
		"sensitive_word_avoidance",
		"suggested_questions_after_answer",
		"annotation_reply",
		"retriever_resource",
	},
}

type webAppChannelPolicy struct {
	Plan              string
	CanReplaceLogo    bool
	RemoveWebAppBrand bool
	ReplaceWebAppLogo string
	DisabledFeatures  []string
}

type WebAppMetadataUsecase struct {
	deployments DeploymentRepo
	revisions   DeploymentRevisionRepo
	artifacts   ArtifactRepo
}

func NewWebAppMetadataUsecase(
	deployments DeploymentRepo,
	revisions DeploymentRevisionRepo,
	artifacts ArtifactRepo,
) *WebAppMetadataUsecase {
	return &WebAppMetadataUsecase{
		deployments: deployments,
		revisions:   revisions,
		artifacts:   artifacts,
	}
}

func (uc *WebAppMetadataUsecase) GetParameters(ctx context.Context, ref DeploymentRef) (*dsl.WebAppParameters, error) {
	artifact, err := uc.servingArtifact(ctx, ref)
	if err != nil {
		return nil, err
	}
	parameters, err := dsl.ParseWebAppParameters(artifact.DSL)
	if err != nil {
		return nil, fmt.Errorf("webapp metadata: parse parameters: %w", err)
	}
	return parameters, nil
}

func (uc *WebAppMetadataUsecase) GetToolProviderIDs(ctx context.Context, ref DeploymentRef) ([]string, error) {
	artifact, err := uc.servingArtifact(ctx, ref)
	if err != nil {
		return nil, err
	}
	parsed, err := dsl.ParseApp(artifact.DSL)
	if err != nil {
		return nil, fmt.Errorf("webapp metadata: parse tool metadata: %w", err)
	}
	providerIDs := make([]string, 0, len(parsed.Tools))
	for _, tool := range parsed.Tools {
		providerIDs = append(providerIDs, tool.ProviderID)
	}
	return providerIDs, nil
}

func (uc *WebAppMetadataUsecase) servingArtifact(ctx context.Context, ref DeploymentRef) (*appdeploy.Artifact, error) {
	deployment, err := uc.deployments.GetByRef(ctx, ref)
	if err != nil {
		return nil, err
	}
	if deployment.ServingRevisionID == nil {
		return nil, ErrRevisionNotFound
	}
	revision, err := uc.revisions.Get(ctx, *deployment.ServingRevisionID)
	if err != nil {
		return nil, err
	}
	if !revision.CanServe() {
		return nil, ErrRevisionNotFound
	}
	return uc.artifacts.Get(ctx, revision.Target.ArtifactID)
}
