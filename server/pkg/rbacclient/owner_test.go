package rbacclient

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

const rolesCatalogJSON = `{"roles":[` +
	`{"id":"owner-1","role_tag":"owner"},` +
	`{"id":"na-1","role_tag":"no_access"},` +
	`{"id":"ed-1","role_tag":"editor"}]}`

type putCall struct {
	account string
	roleIDs []string
}

// ownerTransport serves the GETs TransferOwner makes and records its PUTs;
// failAccount forces that member's PUT to 500, exercising the rollback path.
type ownerTransport struct {
	memberRoles map[string]string // account_id -> ListMemberRoles JSON body
	failAccount string
	puts        []putCall
}

func (o *ownerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	account := r.URL.Query().Get("account_id")
	respond := func(body string) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     make(http.Header),
			Request:    r,
		}, nil
	}

	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/inner/api/rbac/roles":
		return respond(rolesCatalogJSON)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/inner/api/rbac/members/rbac-roles"):
		body := o.memberRoles[account]
		if body == "" {
			body = `{"account_id":"` + account + `","roles":[]}`
		}
		return respond(body)
	case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/inner/api/rbac/members/rbac-roles"):
		var req updateMemberRolesRequest
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &req)
		o.puts = append(o.puts, putCall{account: account, roleIDs: req.RoleIDs})
		if account == o.failAccount {
			return &http.Response{
				StatusCode: http.StatusInternalServerError,
				Body:       io.NopCloser(strings.NewReader("boom")),
				Header:     make(http.Header),
				Request:    r,
			}, nil
		}
		return respond(`{"account_id":"` + account + `","roles":[]}`)
	}
	return respond("{}")
}

func newOwnerTestClient(t *testing.T, tr *ownerTransport) *Client {
	t.Helper()
	c, err := New(Config{Endpoint: "http://rbac.example", APIKey: "secret"})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	c.client.Transport = tr
	return c
}

func TestTransferOwner_PromotesNewOwnerToSoleRole(t *testing.T) {
	tr := &ownerTransport{memberRoles: map[string]string{
		"new-acc": `{"account_id":"new-acc","roles":[{"id":"ed-1","role_tag":"editor"}]}`,
	}}
	c := newOwnerTestClient(t, tr)

	if err := c.TransferOwner(t.Context(), "tenant-1", "old-acc", "new-acc"); err != nil {
		t.Fatalf("transfer owner: %v", err)
	}
	if len(tr.puts) != 2 {
		t.Fatalf("expected 2 replace calls, got %d: %#v", len(tr.puts), tr.puts)
	}
	if tr.puts[0].account != "old-acc" || len(tr.puts[0].roleIDs) != 1 || tr.puts[0].roleIDs[0] != "na-1" {
		t.Fatalf("demote call wrong: %#v", tr.puts[0])
	}
	if tr.puts[1].account != "new-acc" || !sameSet(tr.puts[1].roleIDs, []string{"owner-1"}) {
		t.Fatalf("promote call wrong: %#v", tr.puts[1])
	}
}

func TestTransferOwner_OldOwnerKeepsOtherRoles(t *testing.T) {
	tr := &ownerTransport{memberRoles: map[string]string{
		"old-acc": `{"account_id":"old-acc","roles":[{"id":"owner-1","role_tag":"owner"},{"id":"ed-1","role_tag":"editor"}]}`,
	}}
	c := newOwnerTestClient(t, tr)

	if err := c.TransferOwner(t.Context(), "tenant-1", "old-acc", "new-acc"); err != nil {
		t.Fatalf("transfer owner: %v", err)
	}
	if len(tr.puts) != 2 {
		t.Fatalf("expected 2 replace calls, got %d: %#v", len(tr.puts), tr.puts)
	}
	// Old owner keeps editor, loses owner, and is NOT wiped to no_access.
	if tr.puts[0].account != "old-acc" || len(tr.puts[0].roleIDs) != 1 || tr.puts[0].roleIDs[0] != "ed-1" {
		t.Fatalf("demote call wrong: %#v", tr.puts[0])
	}
}

func TestTransferOwner_BindFails_RollsBackOldOwner(t *testing.T) {
	tr := &ownerTransport{
		memberRoles: map[string]string{
			"old-acc": `{"account_id":"old-acc","roles":[{"id":"owner-1","role_tag":"owner"}]}`,
		},
		failAccount: "new-acc",
	}
	c := newOwnerTestClient(t, tr)

	err := c.TransferOwner(t.Context(), "tenant-1", "old-acc", "new-acc")
	if err == nil {
		t.Fatalf("expected error when bind fails")
	}
	// demote old -> na, bind new (fails), rollback old -> [owner-1]
	if len(tr.puts) != 3 {
		t.Fatalf("expected 3 replace calls, got %d: %#v", len(tr.puts), tr.puts)
	}
	last := tr.puts[2]
	if last.account != "old-acc" || len(last.roleIDs) != 1 || last.roleIDs[0] != "owner-1" {
		t.Fatalf("rollback call wrong: %#v", last)
	}
}

func TestIsWorkspaceOwner(t *testing.T) {
	tr := &ownerTransport{memberRoles: map[string]string{
		"owner-acc":  `{"account_id":"owner-acc","roles":[{"id":"ed-1","role_tag":"editor"},{"id":"owner-1","role_tag":"owner"}]}`,
		"editor-acc": `{"account_id":"editor-acc","roles":[{"id":"ed-1","role_tag":"editor"}]}`,
	}}
	c := newOwnerTestClient(t, tr)

	for _, tc := range []struct {
		account string
		want    bool
	}{
		{"owner-acc", true},
		{"editor-acc", false},
		{"roleless-acc", false},
	} {
		got, err := c.IsWorkspaceOwner(t.Context(), "tenant-1", tc.account)
		if err != nil {
			t.Fatalf("is workspace owner(%s): %v", tc.account, err)
		}
		if got != tc.want {
			t.Fatalf("is workspace owner(%s) = %v, want %v", tc.account, got, tc.want)
		}
	}
}

func TestTransferOwner_MissingBuiltinRole(t *testing.T) {
	c, err := New(Config{Endpoint: "http://rbac.example", APIKey: "secret"})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	c.client.Transport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"roles":[{"id":"ed-1","role_tag":"editor"}]}`)),
			Header:     make(http.Header),
			Request:    r,
		}, nil
	})
	if err := c.TransferOwner(t.Context(), "tenant-1", "old-acc", "new-acc"); err == nil {
		t.Fatalf("expected error when builtin owner/no_access roles are absent")
	}
}

func TestIsOwnerRole(t *testing.T) {
	tr := &ownerTransport{}
	c := newOwnerTestClient(t, tr)

	cases := map[string]bool{
		"owner-1":   true,
		"ed-1":      false,
		"unknown-9": false, // fail-open
	}
	for roleID, want := range cases {
		got, err := c.IsOwnerRole(t.Context(), "tenant-1", roleID)
		if err != nil {
			t.Fatalf("is owner role %s: %v", roleID, err)
		}
		if got != want {
			t.Fatalf("IsOwnerRole(%s) = %v, want %v", roleID, got, want)
		}
	}
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]int{}
	for _, v := range a {
		seen[v]++
	}
	for _, v := range b {
		seen[v]--
	}
	for _, n := range seen {
		if n != 0 {
			return false
		}
	}
	return true
}
