package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	_ "github.com/go-kratos/kratos/contrib/encoding/json/v3"
	khttp "github.com/go-kratos/kratos/v3/transport/http"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	hi "github.com/langgenius/dify-enterprise/pkg/difyclient/humaninput"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestHumanInputContactHTTPForwarding(t *testing.T) {
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		require.Equal(t, "/inner/api/enterprise/human-input/v2/contacts/contact-1", r.URL.Path)
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "inner-test-key", r.Header.Get("X-Inner-Api-Key"))
		require.Empty(t, r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"contact":{"id":"contact-1","name":"Ada","email":null,"avatar_url":"","joined_at":1577836800,"im_bindings":[{"id":"binding-1","provider":"lark"}]},"im_binding_details":[{"id":"binding-1","provider":"lark","identity":{"id":"identity-1","provider_user_id":"user-1","display_name":"Ada","email":null}}]}`))
	}))
	defer upstream.Close()
	client, err := difyclient.NewForConfig(&difyclient.DifyConfig{Endpoint: upstream.URL, ApiKey: "inner-test-key", Timeout: time.Second})
	require.NoError(t, err)
	server := khttp.NewServer()
	v1.RegisterEnterpriseContactHTTPServer(server, NewHumanInputService(client, nil))
	response := httptest.NewRecorder()
	server.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/dashboard/api/integrations/im/contacts/contact-1", nil))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, 1, calls)
	var payload v1.GetContactResponse
	require.NoError(t, protojson.Unmarshal(response.Body.Bytes(), &payload))
	contact := payload.GetContact()
	require.Equal(t, "contact-1", contact.GetId())
	require.Equal(t, int64(1577836800), contact.GetJoinedAt().GetSeconds())
	require.Empty(t, contact.GetEmail())
	require.Len(t, contact.GetImBindings(), 1)
	require.Equal(t, v1.IMProvider_IM_PROVIDER_LARK, contact.GetImBindings()[0].GetProvider())
	require.Len(t, payload.GetImBindingDetails(), 1)
	require.Equal(t, "identity-1", payload.GetImBindingDetails()[0].GetIdentity().GetId())
}

func TestHumanInputMaskForwardsExplicitEdits(t *testing.T) {
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		require.Equal(t, "PATCH", r.Method)
		require.Equal(t, "/inner/api/enterprise/human-input/v2/channels/channel-1", r.URL.Path)
		var payload map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
		require.Equal(t, map[string]any{
			"expected_config_version": "opaque+version",
			"credentials":             map[string]any{"provider": "slack", "client_id": map[string]any{"type": "unchanged"}, "client_secret": "new-secret", "signing_secret": map[string]any{"type": "unchanged"}, "bot_token": map[string]any{"type": "unchanged"}, "app_token": nil},
		}, payload)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"summary":{"id":"channel-1","provider":"slack","status":"connected","status_description":"","display_identifier":"client","config_version":"next-version","webhook_url":null,"created_at":1,"updated_at":2}}`))
	}))
	defer upstream.Close()
	client, err := difyclient.NewForConfig(&difyclient.DifyConfig{Endpoint: upstream.URL, Timeout: time.Second})
	require.NoError(t, err)
	server := khttp.NewServer()
	v1.RegisterEnterpriseIMChannelHTTPServer(server, NewHumanInputService(client, nil))
	request := httptest.NewRequest("PATCH", "/v1/dashboard/api/integrations/im/channels/channel-1", strings.NewReader(`{"expectedConfigVersion":"opaque+version","credentials":{"slack":{"clientId":"ignored","clientSecret":"new-secret"}},"updateMask":"slack.clientSecret,slack.appToken"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request.WithContext(context.Background()))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, 1, calls)
	require.Contains(t, response.Body.String(), "next-version")
	require.NotContains(t, response.Body.String(), "new-secret")
}

func TestHumanInputProviderCredentialMapping(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"feishu", `{"feishu":{"appId":"app","appSecret":"secret"}}`, `{"provider":"feishu","app_id":"app","app_secret":"secret","verification_token":null,"encrypt_key":null}`},
		{"lark", `{"lark":{"appId":"app","appSecret":"secret","verificationToken":"verify","encryptKey":"encrypt"}}`, `{"provider":"lark","app_id":"app","app_secret":"secret","verification_token":"verify","encrypt_key":"encrypt"}`},
		{"slack", `{"slack":{"clientId":"client","clientSecret":"secret","signingSecret":"sign","botToken":"xoxb-token"}}`, `{"provider":"slack","client_id":"client","client_secret":"secret","signing_secret":"sign","bot_token":"xoxb-token","app_token":null}`},
		{"ding_talk", `{"dingTalk":{"corpId":"corp","clientId":"client","clientSecret":"secret"}}`, `{"provider":"ding_talk","corp_id":"corp","client_id":"client","client_secret":"secret"}`},
		{"ms_teams", `{"msTeams":{"tenantId":"00000000-0000-0000-0000-000000000001","clientId":"00000000-0000-0000-0000-000000000002","clientSecret":"secret"}}`, `{"provider":"ms_teams","tenant_id":"00000000-0000-0000-0000-000000000001","client_id":"00000000-0000-0000-0000-000000000002","client_secret":"secret"}`},
		{"we_com", `{"weCom":{"corpId":"corp","agentId":"123","secret":"secret"}}`, `{"provider":"we_com","corp_id":"corp","agent_id":"123","secret":"secret"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := &v1.IMChannelCredentials{}
			require.NoError(t, protojson.Unmarshal([]byte(tc.input), input))
			value, err := credentialsToDify(input, nil)
			require.NoError(t, err)
			data, err := json.Marshal(value)
			require.NoError(t, err)
			require.JSONEq(t, tc.want, string(data))
		})
	}
}
func TestHumanInputProviderConfigurationMapping(t *testing.T) {
	const redacted = `{"type":"redacted"}`
	for _, tc := range []struct {
		provider string
		fields   string
		want     string
	}{
		{"feishu", `"app_id":"app","app_secret":` + redacted + `,"verification_token":null,"encrypt_key":` + redacted,
			`{"feishu":{"appId":"app","hasEncryptKey":true}}`},
		{"lark", `"app_id":"app","app_secret":` + redacted + `,"verification_token":` + redacted + `,"encrypt_key":null`,
			`{"lark":{"appId":"app","hasVerificationToken":true}}`},
		{"slack", `"client_id":"client","client_secret":` + redacted + `,"signing_secret":` + redacted + `,"bot_token":` + redacted + `,"app_token":` + redacted,
			`{"slack":{"clientId":"client","hasAppToken":true}}`},
		{"ding_talk", `"corp_id":"corp","client_id":"client","client_secret":` + redacted,
			`{"dingTalk":{"corpId":"corp","clientId":"client"}}`},
		{"ms_teams", `"tenant_id":"tenant","client_id":"client","client_secret":` + redacted,
			`{"msTeams":{"tenantId":"tenant","clientId":"client"}}`},
		{"we_com", `"corp_id":"corp","agent_id":"123","secret":` + redacted,
			`{"weCom":{"corpId":"corp","agentId":"123"}}`},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprintf(w, `{
					"summary":{"id":"channel","provider":%q,"status":"connected","config_version":"version","created_at":1,"updated_at":2},
					"credentials":{"provider":%q,%s}
				}`, tc.provider, tc.provider, tc.fields)
			}))
			t.Cleanup(upstream.Close)
			client, err := difyclient.NewForConfig(&difyclient.DifyConfig{Endpoint: upstream.URL, Timeout: time.Second})
			require.NoError(t, err)

			response, err := NewHumanInputService(client, nil).GetIMChannel(context.Background(), &v1.GetIMChannelRequest{ChannelId: "channel"})
			require.NoError(t, err)
			data, err := protojson.Marshal(response.Credentials)
			require.NoError(t, err)
			require.JSONEq(t, tc.want, string(data))
		})
	}
}

func TestHumanInputCredentialFormatsAreForwarded(t *testing.T) {
	for _, test := range []struct{ name, input, want string }{
		{"whitespace", `{"feishu":{"appId":"app","appSecret":" "}}`, `{"provider":"feishu","app_id":"app","app_secret":" ","verification_token":null,"encrypt_key":null}`},
		{"Slack tokens", `{"slack":{"clientId":"client","clientSecret":"secret","signingSecret":"sign","botToken":"invalid","appToken":"invalid"}}`, `{"provider":"slack","client_id":"client","client_secret":"secret","signing_secret":"sign","bot_token":"invalid","app_token":"invalid"}`},
		{"Teams IDs", `{"msTeams":{"tenantId":"tenant","clientId":"client","clientSecret":"secret"}}`, `{"provider":"ms_teams","tenant_id":"tenant","client_id":"client","client_secret":"secret"}`},
		{"WeCom agent ID", `{"weCom":{"corpId":"corp","agentId":"agent","secret":"secret"}}`, `{"provider":"we_com","corp_id":"corp","agent_id":"agent","secret":"secret"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			value := &v1.IMChannelCredentials{}
			require.NoError(t, protojson.Unmarshal([]byte(test.input), value))
			credentials, err := credentialsToDify(value, nil)
			require.NoError(t, err)
			body, err := json.Marshal(credentials)
			require.NoError(t, err)
			require.JSONEq(t, test.want, string(body))
		})
	}
}

func TestHumanInputSyncResultOneofs(t *testing.T) {
	const contact = `"contact":{"id":"contact","name":"Ada","email":null,"avatar_url":"","created_at":1}`
	const entry = `"entry":{"provider_user_id":"user","display_name":"","email":null}`
	const identity = `"last_known_identity":{"identity_id":"identity","provider_user_id":"user","display_name":null,"email":""}`
	for _, tc := range []struct {
		bucket         hi.SyncResultType
		payload, field string
	}{
		{"added", `{` + contact + `,` + entry + `}`, "added"},
		{"not_matched", `{"entry":null}`, "notMatched"},
		{"failed", `{"entry":null,"reason":"Provider entry unavailable"}`, "failed"},
		{"skipped", `{` + contact + `,"entry":null}`, "skipped"},
		{"removed", `{` + contact + `,` + identity + `,"reason":"not_present_in_directory"}`, "removed"},
		{"removed", `{` + contact + `,` + identity + `,"reason":"binding_invalidated"}`, "removed"},
		{"removed", `{` + contact + `,` + identity + `,"reason":"binding_replaced"}`, "removed"},
	} {
		t.Run(string(tc.bucket)+tc.payload, func(t *testing.T) {
			var record hi.SyncResult
			body := fmt.Sprintf(`{"id":"result","result":{"type":%q,%s}`, tc.bucket, tc.payload[1:])
			require.NoError(t, json.Unmarshal([]byte(body), &record))
			result, err := resultFromDify(record, tc.bucket)
			require.NoError(t, err)
			encoded, err := protojson.Marshal(result)
			require.NoError(t, err)
			var fields map[string]any
			require.NoError(t, json.Unmarshal(encoded, &fields))
			require.Len(t, fields, 2)
			require.Contains(t, fields, tc.field)
			if result.GetAdded() != nil {
				require.NotNil(t, result.GetAdded().Entry.DisplayName)
				require.Nil(t, result.GetAdded().Entry.Email)
			}
			if result.GetFailed() != nil {
				require.Equal(t, "Provider entry unavailable", result.GetFailed().Reason)
			}
			if result.GetRemoved() != nil {
				require.NotZero(t, result.GetRemoved().Reason)
				require.Nil(t, result.GetRemoved().LastKnownIdentity.DisplayName)
				require.NotNil(t, result.GetRemoved().LastKnownIdentity.Email)
			}
		})
	}
	for _, bucket := range []hi.SyncResultType{hi.SyncResultTypeAdded, hi.SyncResultTypeRemoved, hi.SyncResultTypeSkipped} {
		var record hi.SyncResult
		body := fmt.Sprintf(`{"id":"result","result":{"type":%q}}`, bucket)
		require.NoError(t, json.Unmarshal([]byte(body), &record))
		_, err := resultFromDify(record, bucket)
		require.Error(t, err)
	}
}

func TestHumanInputSyncResultRejectsMissingOrUnknownType(t *testing.T) {
	for _, body := range []string{
		`{"id":"result"}`,
		`{"id":"result","result":null}`,
		`{"id":"result","result":{}}`,
		`{"id":"result","result":{"type":"unknown"}}`,
	} {
		var record hi.SyncResult
		require.ErrorIs(t, json.Unmarshal([]byte(body), &record), hi.ErrInvalidResponse, body)
	}
}
