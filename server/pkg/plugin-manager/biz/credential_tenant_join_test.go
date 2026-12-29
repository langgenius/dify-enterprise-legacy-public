package biz

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
)

// joinLister answers List and records what it was asked. Any other method of the
// interface panics on the nil embedded value, which is what the tests want: the
// runtime policy check must not reach for anything else.
type joinLister struct {
	pc.CredentialTenantJoinCommonUsecase
	joins     []*pc.CredentialTenantJoin
	err       error
	selectors []*pc.CredentialTenantJoinSelector
}

func (l *joinLister) List(_ context.Context, selector *pc.CredentialTenantJoinSelector) ([]*pc.CredentialTenantJoin, error) {
	l.selectors = append(l.selectors, selector)
	return l.joins, l.err
}

func TestHasCredentialTenantJoin(t *testing.T) {
	tests := []struct {
		name  string
		joins []*pc.CredentialTenantJoin
		want  bool
	}{
		{"a credential the enterprise allocated", []*pc.CredentialTenantJoin{{ID: "join-1", DifyCredentialId: "dify-cred-1"}}, true},
		{"a credential a workspace added itself", nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lister := &joinLister{joins: tc.joins}
			// No workspace usecase: loading a workspace here would dereference nil.
			uc := &CredentialTenantJoinUsecase{credentialTenantJoinUsecase: lister}

			got, err := uc.HasCredentialTenantJoin(context.Background(), "dify-cred-1")

			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
			require.Len(t, lister.selectors, 1)
			assert.Equal(t, pc.CredentialTenantJoinSelector{DifyCredentialId: "dify-cred-1"}, *lister.selectors[0])
		})
	}
}

func TestHasCredentialTenantJoin_ReturnsTheLookupError(t *testing.T) {
	lookupErr := errors.New("database unavailable")
	uc := &CredentialTenantJoinUsecase{credentialTenantJoinUsecase: &joinLister{err: lookupErr}}

	got, err := uc.HasCredentialTenantJoin(context.Background(), "dify-cred-1")

	require.ErrorIs(t, err, lookupErr)
	assert.False(t, got)
}
