package biz_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func TestRunnerJoinTokenRoundTrip(t *testing.T) {
	runnerID := uuid.New()
	issued, err := biz.NewRunnerJoinToken(runnerID)
	token, digest := issued.Token, issued.Digest
	require.NoError(t, err)

	got, err := biz.RunnerIDFromJoinToken(token)
	require.NoError(t, err)
	require.Equal(t, runnerID, got)
	require.True(t, biz.VerifyRunnerJoinToken(token, digest))
}

func TestVerifyRunnerJoinTokenRejectsMalformedDigest(t *testing.T) {
	issued, err := biz.NewRunnerJoinToken(uuid.New())
	token := issued.Token
	require.NoError(t, err)

	for _, digest := range []string{
		"",
		"md5:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"sha256:not-hex",
		"sha256:00",
	} {
		require.False(t, biz.VerifyRunnerJoinToken(token, digest), digest)
	}
}

func TestRunnerJoinTokenRejectsMalformedValues(t *testing.T) {
	for _, token := range []string{
		"",
		"dify_runner_join.v1.not-a-uuid.secret",
		"dify_runner_join.v1." + uuid.NewString() + ".short",
		"other.v1." + uuid.NewString() + ".AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	} {
		_, err := biz.RunnerIDFromJoinToken(token)
		require.ErrorIs(t, err, biz.ErrInvalidRunnerJoinToken)
	}
}

func TestRunnerJoinTokenRejectsDifferentRunner(t *testing.T) {
	issued, err := biz.NewRunnerJoinToken(uuid.New())
	token, digest := issued.Token, issued.Digest
	require.NoError(t, err)
	otherIssued, err := biz.NewRunnerJoinToken(uuid.New())
	other := otherIssued.Token
	require.NoError(t, err)

	require.False(t, biz.VerifyRunnerJoinToken(other, digest))
	require.True(t, biz.VerifyRunnerJoinToken(token, digest))
}
