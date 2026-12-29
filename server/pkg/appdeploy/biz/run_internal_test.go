package biz

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

var subjectTestEnvironmentID = uuid.MustParse("11111111-1111-4111-8111-111111111111")

func TestEncodeRunSubjectIsStable(t *testing.T) {
	t.Parallel()

	require.Equal(t,
		"AAAAJDExMTExMTExLTExMTEtNDExMS04MTExLTExMTExMTExMTExMQAAAA93ZWJhcHBfZW5kX3VzZXIAAAAkMjIyMjIyMjItMjIyMi00MjIyLTgyMjItMjIyMjIyMjIyMjIy",
		encodeRunSubject(subjectTestEnvironmentID, "webapp_end_user", "22222222-2222-4222-8222-222222222222"),
	)
	require.Equal(t,
		"AAAAJDExMTExMTExLTExMTEtNDExMS04MTExLTExMTExMTExMTExMQAAABBzZXJ2aWNlX2FwaV91c2VyAAAABWFsaWNl",
		encodeRunSubject(subjectTestEnvironmentID, "service_api_user", "alice"),
	)
}

func TestNewRunSubjectMapsPrincipalTypes(t *testing.T) {
	t.Parallel()

	principalID := "22222222-2222-4222-8222-222222222222"
	tests := []struct {
		name          string
		principalType RunPrincipalType
		principal     RunPrincipal
		wantKind      string
		wantSubjectID string
		wantAnonymous bool
	}{
		{
			name:          "anonymous webapp end user",
			principalType: RunPrincipalWebAppEndUser,
			principal:     RunPrincipal{EndUserID: principalID, IsAnonymous: true},
			wantKind:      "webapp_end_user",
			wantSubjectID: principalID,
			wantAnonymous: true,
		},
		{
			name:          "authenticated webapp end user",
			principalType: RunPrincipalWebAppEndUser,
			principal:     RunPrincipal{EndUserID: principalID},
			wantKind:      "webapp_end_user",
			wantSubjectID: principalID,
		},
		{
			name:          "service api user",
			principalType: RunPrincipalServiceAPIUser,
			principal:     RunPrincipal{ServiceAPIUser: "alice"},
			wantKind:      "service_api_user",
			wantSubjectID: "alice",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			principal := test.principal
			principal.Type = test.principalType
			subject, err := newSubject(subjectTestEnvironmentID, principal)

			require.NoError(t, err)
			require.Equal(t,
				encodeRunSubject(subjectTestEnvironmentID, test.wantKind, test.wantSubjectID),
				subject.encoded,
			)
			require.Equal(t, test.wantAnonymous, subject.isAnonymous)
		})
	}
}

func TestNewRunSubjectNormalizesOnlyUUIDs(t *testing.T) {
	t.Parallel()

	canonical := "3b91d0ae-2f5c-4a1e-9d7b-8c6e5f4a3b2d"
	subjects := map[string]struct{}{}
	for _, principalID := range []string{
		canonical,
		strings.ToUpper(canonical),
		"{" + canonical + "}",
	} {
		subject, err := newSubject(subjectTestEnvironmentID, RunPrincipal{
			Type:      RunPrincipalWebAppEndUser,
			EndUserID: principalID,
		})
		require.NoError(t, err)
		subjects[subject.encoded] = struct{}{}
	}
	require.Len(t, subjects, 1)
	require.Contains(t, subjects, encodeRunSubject(subjectTestEnvironmentID, "webapp_end_user", canonical))

	users := map[string]string{}
	for _, user := range []string{"alice", "Alice", "a", " a ", "a "} {
		subject, err := newSubject(subjectTestEnvironmentID, RunPrincipal{
			Type:           RunPrincipalServiceAPIUser,
			ServiceAPIUser: user,
		})
		require.NoError(t, err)
		require.NotContains(t, users, subject.encoded, "user %q collided with %q", user, users[subject.encoded])
		users[subject.encoded] = user
	}
}

func TestNewRunSubjectRejectsUnusableIdentities(t *testing.T) {
	t.Parallel()

	tests := map[string]RunPrincipal{
		"unknown principal type": {Type: "account", EndUserID: uuid.NewString()},
		"empty principal type":   {EndUserID: uuid.NewString()},
		"webapp non uuid":        {Type: RunPrincipalWebAppEndUser, EndUserID: "not-a-uuid"},
		"webapp missing id":      {Type: RunPrincipalWebAppEndUser},
		"service api no user":    {Type: RunPrincipalServiceAPIUser},
		"service api blank user": {Type: RunPrincipalServiceAPIUser, ServiceAPIUser: " \t\n"},
		"service api nul user":   {Type: RunPrincipalServiceAPIUser, ServiceAPIUser: "ali\x00ce"},
		"service api long user": {
			Type:           RunPrincipalServiceAPIUser,
			ServiceAPIUser: strings.Repeat("a", maxRunUserBytes+1),
		},
	}
	for name, principal := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := newSubject(subjectTestEnvironmentID, principal)
			require.ErrorIs(t, err, ErrInvalidArgument)
		})
	}

	subject, err := newSubject(subjectTestEnvironmentID, RunPrincipal{
		Type:           RunPrincipalServiceAPIUser,
		ServiceAPIUser: strings.Repeat("a", maxRunUserBytes),
	})
	require.NoError(t, err)
	require.NotEmpty(t, subject.encoded)
}
