package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	khttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/langgenius/dify-enterprise/pkg/account"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/service"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
)

type memberIMContactsRepo struct {
	account.MemberRepo
	list func(account.ListOption) ([]*account.Account, *account.Pagination, error)
}

func (r memberIMContactsRepo) ListAll(_ context.Context, option account.ListOption) ([]*account.Account, *account.Pagination, error) {
	return r.list(option)
}

type memberIMContactsWorkspaceRepo struct{ workspace.WorkspaceRepo }

func (r memberIMContactsWorkspaceRepo) FindByAccountID(context.Context, string) ([]*account.AccountInWorkspace, error) {
	return nil, nil
}

func (r memberIMContactsWorkspaceRepo) FindByAccountIDs(context.Context, []string) (map[string]*workspace.AccountWorkspacesSummary, error) {
	return map[string]*workspace.AccountWorkspacesSummary{}, nil
}

type memberIMContactsGroupRepo struct{ biz.MemberGroupJoinRepo }

func (r memberIMContactsGroupRepo) List(context.Context, *biz.MemberGroupJoinSelector, int, int) ([]*biz.MemberGroupJoin, error) {
	return nil, nil
}

func (r memberIMContactsGroupRepo) FindAllByMemberIDs(context.Context, []string) (map[string][]*biz.MemberGroup, error) {
	return map[string][]*biz.MemberGroup{}, nil
}

func (r memberIMContactsGroupRepo) BatchCountMembersByGroupIDs(context.Context, []string) (map[string]int, error) {
	return nil, nil
}

func TestListMembersIMContacts(t *testing.T) {
	const (
		boundID        = "00000000-0000-0000-0000-000000000001"
		unboundID      = "00000000-0000-0000-0000-000000000002"
		membersURL     = "/v1/dashboard/api/members?email=search%40example.com&page_number=2&results_per_page=2&reverse=true"
		boundContact   = `"00000000-0000-0000-0000-000000000001":{"contact_id":"contact-bound","im_bindings":[{"id":"binding-1","provider":"feishu"}]}`
		unboundContact = `"00000000-0000-0000-0000-000000000002":{"contact_id":"contact-unbound","im_bindings":[]}`
	)

	page := []*account.Account{
		{ID: unboundID, Email: "second-search@example.com", Status: "banned"},
		{ID: boundID, Email: "first-search@example.com", Status: "active"},
	}
	for _, test := range []struct {
		name           string
		members        []*account.Account
		upstreamStatus int
		upstreamBody   string
		wantStatus     int
	}{
		{"bound and unbound", page, http.StatusOK, `{"im_contacts_by_account_id":{` + boundContact + "," + unboundContact + `}}`, http.StatusOK},
		{"empty page", nil, http.StatusOK, "", http.StatusOK},
		{"incomplete response", page, http.StatusOK, `{"im_contacts_by_account_id":{` + boundContact + `}}`, http.StatusBadGateway},
		{"unrequested account", page, http.StatusOK, `{"im_contacts_by_account_id":{` + boundContact + `,"other":{"contact_id":"foreign","im_bindings":[]}}}`, http.StatusBadGateway},
		{"missing bindings", page, http.StatusOK, `{"im_contacts_by_account_id":{` + boundContact + `,"` + unboundID + `":{"contact_id":"contact-unbound"}}}`, http.StatusBadGateway},
		{"upstream unavailable", page, http.StatusServiceUnavailable, `{"message":"upstream detail"}`, http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				assert.Equal(t, http.MethodPost, r.Method)
				assert.Equal(t, "/inner/api/enterprise/human-input/v2/contacts:batch-get-by-account-ids", r.URL.Path)
				assert.Equal(t, "inner-key", r.Header.Get("X-Inner-Api-Key"))
				assert.Empty(t, r.URL.RawQuery)
				var payload map[string][]string
				assert.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
				assert.Equal(t, map[string][]string{"account_ids": {unboundID, boundID}}, payload)
				w.WriteHeader(test.upstreamStatus)
				_, _ = fmt.Fprint(w, test.upstreamBody)
			}))
			t.Cleanup(upstream.Close)

			repo := memberIMContactsRepo{list: func(option account.ListOption) ([]*account.Account, *account.Pagination, error) {
				require.Equal(t, pagination.PageOption{PageNumber: 2, ResultPerPage: 2, Reverse: true}, option.PageOption)
				require.Equal(t, "search@example.com", option.Selector.Email)
				return test.members, &account.Pagination{TotalCount: 4, CurrentPage: 2, PerPage: 2, TotalPages: 2}, nil
			}}
			logger := slog.New(slog.DiscardHandler)
			memberUsecase := biz.NewMemberUsecase(nil, nil, repo, memberIMContactsWorkspaceRepo{}, nil, logger,
				&conf.Server{Dify: &conf.Server_Dify{Endpoint: upstream.URL}, Enterprise: &conf.Server_Enterprise{}}, nil, nil, nil, nil)
			webAppUsecase := biz.NewWebAppUsecase(logger, nil, nil, repo, nil, nil, nil, nil, memberIMContactsGroupRepo{}, nil, nil)
			difyClient, err := difyclient.NewForConfig(&difyclient.DifyConfig{Endpoint: upstream.URL, ApiKey: "inner-key", Timeout: time.Second})
			require.NoError(t, err)
			memberService := service.NewMemberService(memberUsecase, webAppUsecase, nil, nil, difyClient)
			server := khttp.NewServer()
			v1.RegisterEnterpriseMemberHTTPServer(server, memberService)
			response := httptest.NewRecorder()
			server.ServeHTTP(response, httptest.NewRequest(http.MethodGet, membersURL, nil))

			require.Equal(t, test.wantStatus, response.Code, response.Body.String())
			if test.wantStatus != http.StatusOK {
				require.Equal(t, int32(1), calls.Load())
				require.NotContains(t, response.Body.String(), "upstream detail")
				return
			}

			var reply v1.ListMembersReply
			require.NoError(t, protojson.Unmarshal(response.Body.Bytes(), &reply))
			require.Equal(t, int32(4), reply.GetPagination().GetTotalCount())
			require.Equal(t, int32(2), reply.GetPagination().GetCurrentPage())
			if len(test.members) == 0 {
				require.Zero(t, calls.Load())
				require.Empty(t, reply.GetData())
				require.Empty(t, reply.GetImContactsByAccountId())
				return
			}

			require.Len(t, reply.GetData(), 2)
			require.Equal(t, unboundID, reply.GetData()[0].GetAccount().GetId())
			require.Equal(t, boundID, reply.GetData()[1].GetAccount().GetId())
			contacts := reply.GetImContactsByAccountId()
			require.Len(t, contacts, 2)
			require.Equal(t, "contact-unbound", contacts[unboundID].GetContactId())
			require.Empty(t, contacts[unboundID].GetImBindings())
			var body struct {
				Contacts map[string]struct {
					Bindings json.RawMessage `json:"imBindings"`
				} `json:"imContactsByAccountId"`
			}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
			require.JSONEq(t, `[]`, string(body.Contacts[unboundID].Bindings))
			require.Equal(t, "contact-bound", contacts[boundID].GetContactId())
			require.Len(t, contacts[boundID].GetImBindings(), 1)
			require.Equal(t, "binding-1", contacts[boundID].GetImBindings()[0].GetId())
			require.Equal(t, v1.IMProvider_IM_PROVIDER_FEISHU, contacts[boundID].GetImBindings()[0].GetProvider())
			require.Equal(t, int32(1), calls.Load())
		})
	}
}
