//go:build integration

package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"testing"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	hiauth "github.com/langgenius/dify-enterprise/pkg/enterprise/humaninput"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// Run only against the isolated Dify fixture in hack/test_human_input_contract.py.
// That fixture uses real Python controllers/services/repositories and SQLite;
// the provider, dispatch and EE administrator directory are test doubles.
func TestHumanInputDifyIntegration(t *testing.T) {
	endpoint := os.Getenv("HITL_DIFY_TEST_ENDPOINT")
	require.NotEmpty(t, endpoint, "start the isolated Python contract fixture first")
	const current = "00000000-0000-0000-0000-000000000002"
	const original = "00000000-0000-0000-0000-000000000001"
	users := &hitlUsers{names: map[string]string{current: "Current Admin", original: "Original Admin"}}
	srv := hitlHTTP(t, endpoint, users, hiauth.NoopAuditRecorder{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	call := func(method, path, body string, status int, message proto.Message) {
		t.Helper()
		response := hitlRequest(t, srv, method, path, body, current)
		require.Equal(t, status, response.Code, response.Body.String())
		if message != nil {
			require.NoError(t, protojson.Unmarshal(response.Body.Bytes(), message))
		}
	}
	jsonBody := func(payload any) string {
		t.Helper()
		data, err := json.Marshal(payload)
		require.NoError(t, err)
		return string(data)
	}
	providers := &v1.ListIMChannelProvidersResponse{}
	call("GET", "/channel-providers", "", 200, providers)
	require.Len(t, providers.Providers, 6)
	channels := &v1.ListIMChannelsResponse{}
	call("GET", "/channels", "", 200, channels)
	require.Len(t, channels.Channels, 1)
	channel := channels.Channels[0]
	detail := &v1.GetIMChannelResponse{}
	call("GET", "/channels/"+channel.Id, "", 200, detail)
	require.Equal(t, "app-1", detail.Credentials.GetFeishu().AppId)
	contactID := os.Getenv("HITL_DIFY_TEST_CONTACT_ID")
	require.NotEmpty(t, contactID, "seed a contact in the isolated Python contract fixture")
	unbound := &v1.GetContactResponse{}
	call("GET", "/contacts/"+contactID, "", 200, unbound)
	require.Equal(t, int64(1577836800), unbound.Contact.JoinedAt.Seconds)
	require.Empty(t, unbound.Contact.ImBindings)
	identities := &v1.ListIMIdentitiesResponse{}
	call("GET", "/identities", "", 200, identities)
	require.Len(t, identities.Data, 1)
	bound := &v1.SetContactIMBindingResponse{}
	bindingBody := jsonBody(map[string]any{"identityId": identities.Data[0].Id})
	call("PUT", "/contacts/"+contactID+"/bindings", bindingBody, 200, bound)
	require.Len(t, bound.Contact.ImBindings, 1)
	bindingID := bound.Contact.ImBindings[0].Id
	call("PUT", "/contacts/"+contactID+"/bindings", bindingBody, 200, bound)
	require.Equal(t, bindingID, bound.Contact.ImBindings[0].Id)
	contact := &v1.GetContactResponse{}
	call("GET", "/contacts/"+contactID, "", 200, contact)
	require.Len(t, contact.ImBindingDetails, 1)
	require.Equal(t, identities.Data[0].Id, contact.ImBindingDetails[0].Identity.Id)
	call("DELETE", "/contacts/"+contactID+"/bindings", "", 200, nil)
	call("DELETE", "/contacts/"+contactID+"/bindings", "", 404, nil)
	run := &v1.CreateIMSyncRunResponse{}
	call("POST", "/sync-runs", "{}", 200, run)
	require.Equal(t, "Original Admin", run.Run.InitiatorDisplayName)
	latest := &v1.GetLatestIMSyncRunResponse{}
	call("GET", "/sync-runs/latest", "", 200, latest)
	require.Equal(t, run.Run.Id, latest.Run.Id)
	for _, bucket := range []string{"ADDED", "NOT_MATCHED", "FAILED", "REMOVED", "SKIPPED"} {
		page := &v1.ListLatestIMSyncRunResultsResponse{}
		call("GET", "/sync-runs/latest/records?result=IM_SYNC_RESULT_TYPE_"+bucket, "", 200, page)
		require.Equal(t, int32(1), page.Page)
	}
	call("POST", "/channels:test", `{"credentials":{"feishu":{"appId":"app-1","appSecret":"contract-secret"}}}`, 200, &v1.TestIMChannelResponse{})
	call("POST", "/channels/"+channel.Id+":test", jsonBody(map[string]any{"expectedConfigVersion": channel.ConfigVersion, "credentials": map[string]any{"feishu": map[string]any{}}}), 200, &v1.TestIMChannelResponse{})
	update := jsonBody(map[string]any{"expectedConfigVersion": channel.ConfigVersion, "credentials": map[string]any{"feishu": map[string]any{"appSecret": "rotated-secret", "verificationToken": ""}}, "updateMask": "feishu.appSecret,feishu.verificationToken"})
	updated := &v1.IMChannel{}
	call("PATCH", "/channels/"+channel.Id, update, 200, updated)
	require.NotEqual(t, channel.ConfigVersion, updated.ConfigVersion)
	call("PATCH", "/channels/"+channel.Id, update, 409, nil)
	replacement := jsonBody(map[string]any{"expectedConfigVersion": updated.ConfigVersion, "credentials": map[string]any{"feishu": map[string]any{"appId": "app-1", "appSecret": "replacement-secret"}}})
	replaced := &v1.IMChannel{}
	call("POST", "/channels/"+channel.Id+":replace", replacement, 200, replaced)
	require.NotEqual(t, channel.Id, replaced.Id)
	call("GET", "/channels/"+channel.Id, "", 404, nil)
	call("DELETE", "/channels/"+replaced.Id+"?expected_config_version="+replaced.ConfigVersion, "", 200, &v1.DeleteIMChannelResponse{})
	created := &v1.IMChannel{}
	call("POST", "/channels", `{"credentials":{"feishu":{"appId":"app-1","appSecret":"created-secret"}}}`, 200, created)
	call("POST", "/channels", `{"credentials":{"feishu":{"appId":"app-1","appSecret":"created-secret"}}}`, 409, nil)
	call("DELETE", "/channels/"+created.Id+"?expected_config_version="+created.ConfigVersion, "", 200, &v1.DeleteIMChannelResponse{})
	call("GET", "/channels", "", 200, channels)
	require.Empty(t, channels.Channels)
	// Verify Dify's real inner authentication independently of the EE adapter.
	request, err := http.NewRequest("GET", endpoint+"/inner/api/enterprise/human-input/v2/channels", nil)
	require.NoError(t, err)
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, 401, response.StatusCode)
}
