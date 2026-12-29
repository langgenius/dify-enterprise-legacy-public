package service

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestDashboardWorkflowVersionToProto_UsesSnapshotWhenVersionUnavailable(t *testing.T) {
	versionID := uuid.New()
	versionNumber := int32(4)

	got := dashboardWorkflowVersionToProto(
		versionID,
		dashboardWorkflowVersionCatalog{},
		dashboardWorkflowVersionSnapshot{
			Version:    "2026-08-04",
			MarkedName: "release",
			Number:     &versionNumber,
			DSLHash:    "sha256:version",
		},
	)

	require.Equal(t, versionID.String(), got.GetId())
	require.Equal(t, "2026-08-04", got.GetVersion())
	require.Equal(t, "release", got.GetMarkedName())
	require.Equal(t, versionNumber, got.GetVersionNumber())
	require.Equal(t, "sha256:version", got.GetDslHash())
}
