package dbprovider

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRetrieve_RejectsWrongScheme(t *testing.T) {
	// The DB-from-env behaviour is covered by common.DataSourceFromEnv tests;
	// here we only assert the scheme-routing contract.
	p := &Provider{}
	_, err := p.Retrieve(context.Background(), "postgres:", nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), `uri must start with "db:"`)
}

func TestScheme(t *testing.T) {
	require.Equal(t, "db", (&Provider{}).Scheme())
}
