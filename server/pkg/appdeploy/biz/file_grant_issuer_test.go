package biz

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type countingFileGrantRepo struct {
	calls int
	grant *FileGrant
}

func (m *countingFileGrantRepo) MintFileGrant(context.Context, MintFileGrantCmd) (*FileGrant, error) {
	m.calls++
	return m.grant, nil
}

func (m *countingFileGrantRepo) ResolveChatMessageFileURL(context.Context, ChatMessageFileResolveQuery) (string, error) {
	return "", nil
}

func (m *countingFileGrantRepo) OpenServiceAPIFile(context.Context, ServiceAPIFileQuery) (*ServiceAPIFile, error) {
	return nil, nil
}

func sessionFileGrantRepo() *countingFileGrantRepo {
	return &countingFileGrantRepo{
		grant: &FileGrant{Grant: "grant-token", ExpiresAt: timeNow().Add(time.Hour)},
	}
}

func sessionGrant(tenantID, appID uuid.UUID, subject string) SessionGrantCmd {
	return SessionGrantCmd{TenantID: tenantID, AppID: appID, Subject: subject}
}

func TestFileGrantIssuer_MintStopsCachingWhenTheCacheIsFull(t *testing.T) {
	tenantID, appID := uuid.New(), uuid.New()
	minter := sessionFileGrantRepo()
	issuer := NewFileGrantIssuer(minter, WebAppPassportTTL(time.Hour))
	ctx := context.Background()

	for n := range fileGrantCacheCapacity {
		_, err := issuer.MintSessionGrant(ctx, sessionGrant(tenantID, appID, fmt.Sprintf("subject-%d", n)))
		require.NoError(t, err)
	}
	require.Len(t, issuer.cached, fileGrantCacheCapacity)

	minted, err := issuer.MintSessionGrant(ctx, sessionGrant(tenantID, appID, "overflow"))
	require.NoError(t, err)
	require.Same(t, minter.grant, minted)
	require.Len(t, issuer.cached, fileGrantCacheCapacity)

	mintedCalls := minter.calls
	reissued, err := issuer.MintSessionGrant(ctx, sessionGrant(tenantID, appID, "overflow"))
	require.NoError(t, err)
	require.Same(t, minter.grant, reissued)
	require.Equal(t, mintedCalls+1, minter.calls, "an uncached subject must mint again")
}

func TestFileGrantIssuer_MintEvictsExpiredEntriesWhenTheCacheIsFull(t *testing.T) {
	tenantID, appID := uuid.New(), uuid.New()
	minter := sessionFileGrantRepo()
	issuer := NewFileGrantIssuer(minter, WebAppPassportTTL(time.Hour))
	ctx := context.Background()

	expired := timeNow().Add(-time.Minute)
	for n := range fileGrantCacheCapacity {
		issuer.cached[fmt.Sprintf("stale-%d", n)] = cachedFileGrant{
			grant:         &FileGrant{Grant: "stale-token"},
			reusableUntil: expired,
		}
	}

	minted, err := issuer.MintSessionGrant(ctx, sessionGrant(tenantID, appID, "fresh"))
	require.NoError(t, err)
	require.Same(t, minter.grant, minted)
	require.Len(t, issuer.cached, 1)

	mintedCalls := minter.calls
	reused, err := issuer.MintSessionGrant(ctx, sessionGrant(tenantID, appID, "fresh"))
	require.NoError(t, err)
	require.Same(t, minter.grant, reused)
	require.Equal(t, mintedCalls, minter.calls)
}
