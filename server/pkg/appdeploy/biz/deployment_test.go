package biz

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

func TestNewDeploymentInitializesDomainState(t *testing.T) {
	ref := DeploymentRef{
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: uuid.New(),
	}
	location := time.FixedZone("test", 8*60*60)
	now := time.Date(2026, time.August, 12, 15, 4, 5, 0, location)

	deployment := NewDeployment(ref, now)

	require.NotEqual(t, uuid.Nil, deployment.ID)
	require.Equal(t, ref, deployment.Ref())
	require.Equal(t, AdmissionStateOpen, deployment.Admission)
	require.EqualValues(t, 0, deployment.Generation)
	require.Equal(t, defaultDeploymentCPU, deployment.IsolatedCPU)
	require.Nil(t, deployment.ServingRevisionID)
	require.Nil(t, deployment.CandidateRevisionID)
	require.Nil(t, deployment.MaxMemoryMiB)
	require.Equal(t, now.UTC(), deployment.CreatedAt)
	require.Equal(t, now.UTC(), deployment.UpdatedAt)
}

func TestDeploymentRoleMatrix(t *testing.T) {
	servingID := uuid.New()
	candidateID := uuid.New()
	servingArtifactID := uuid.New()
	candidateArtifactID := uuid.New()
	serving := &RevisionProjection{
		ID: servingID, Status: appdeploy.RevisionStatusApplied,
		ArtifactID: &servingArtifactID, HasTarget: true,
	}
	preparing := &RevisionProjection{
		ID: candidateID, Status: appdeploy.RevisionStatusPreparing,
		ArtifactID: &candidateArtifactID, HasTarget: true,
	}
	ready := &RevisionProjection{
		ID: candidateID, Status: appdeploy.RevisionStatusReady,
		ArtifactID: &candidateArtifactID, HasTarget: true,
	}
	undeploy := &RevisionProjection{ID: candidateID, Status: appdeploy.RevisionStatusReady}

	tests := []struct {
		name        string
		admission   AdmissionState
		servingID   *uuid.UUID
		candidateID *uuid.UUID
		serving     *RevisionProjection
		candidate   *RevisionProjection
		want        appdeploy.DeploymentStatus
	}{
		{
			name: "no roles", admission: AdmissionStateOpen,
			want: appdeploy.DeploymentStatusUndeployed,
		},
		{
			name: "serving", admission: AdmissionStateOpen,
			servingID: &servingID, serving: serving,
			want: appdeploy.DeploymentStatusRunning,
		},
		{
			name: "initial preparation", admission: AdmissionStateOpen,
			candidateID: &candidateID, candidate: preparing,
			want: appdeploy.DeploymentStatusDeploying,
		},
		{
			name: "initial cutover", admission: AdmissionStateClosed,
			candidateID: &candidateID, candidate: ready,
			want: appdeploy.DeploymentStatusDeploying,
		},
		{
			name: "upgrade preparation", admission: AdmissionStateOpen,
			servingID: &servingID, candidateID: &candidateID,
			serving: serving, candidate: preparing,
			want: appdeploy.DeploymentStatusDeploying,
		},
		{
			name: "upgrade cutover", admission: AdmissionStateClosed,
			servingID: &servingID, candidateID: &candidateID,
			serving: serving, candidate: ready,
			want: appdeploy.DeploymentStatusDeploying,
		},
		{
			name: "undeploy", admission: AdmissionStateOpen,
			servingID: &servingID, candidateID: &candidateID,
			serving: serving, candidate: undeploy,
			want: appdeploy.DeploymentStatusUndeploying,
		},
		{
			name: "failed serving role", admission: AdmissionStateOpen,
			servingID: &servingID,
			serving: &RevisionProjection{
				ID: servingID, Status: appdeploy.RevisionStatusFailed,
				ArtifactID: &servingArtifactID, HasTarget: true,
			},
			want: appdeploy.DeploymentStatusInvalid,
		},
		{
			name: "succeeded candidate role", admission: AdmissionStateOpen,
			candidateID: &candidateID,
			candidate: &RevisionProjection{
				ID: candidateID, Status: appdeploy.RevisionStatusApplied,
				ArtifactID: &candidateArtifactID, HasTarget: true,
			},
			want: appdeploy.DeploymentStatusInvalid,
		},
		{
			name: "same revision in both roles", admission: AdmissionStateOpen,
			servingID: &servingID, candidateID: &servingID,
			serving: serving,
			candidate: &RevisionProjection{
				ID: servingID, Status: appdeploy.RevisionStatusPreparing,
				ArtifactID: &candidateArtifactID, HasTarget: true,
			},
			want: appdeploy.DeploymentStatusInvalid,
		},
		{
			name: "unknown admission", want: appdeploy.DeploymentStatusInvalid,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deployment := &Deployment{
				ServingRevisionID:   tt.servingID,
				CandidateRevisionID: tt.candidateID,
				Admission:           tt.admission,
			}
			require.Equal(t, tt.want, deployment.Status(tt.serving, tt.candidate))
		})
	}
}
