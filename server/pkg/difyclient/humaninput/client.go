package humaninput

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-resty/resty/v2"
)

const BasePath = "/inner/api/enterprise/human-input/v2"
const maxResponseBytes = 8 << 20
const maxRequestDuration = 30 * time.Second

type Error struct {
	Status int    `json:"-"`
	Code   string `json:"code"`
}

func (e *Error) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("Dify Human Input request failed (status=%d)", e.Status)
	}
	return fmt.Sprintf("Dify Human Input request failed (status=%d, code=%s)", e.Status, e.Code)
}

var ErrInvalidResponse = errors.New("invalid Dify Human Input response")

type Client struct {
	client *resty.Client
}

func NewClient(httpClient *http.Client, baseURL, apiKey string) (*Client, error) {
	endpoint, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}
	endpoint = endpoint.JoinPath(BasePath)
	query := endpoint.Query()
	endpoint.RawQuery = ""
	endpoint.ForceQuery = false
	endpoint.Fragment = ""
	endpoint.RawFragment = ""

	transportClient := *httpClient
	if transportClient.Transport == nil {
		transportClient.Transport = http.DefaultTransport
	}
	if transportClient.Timeout <= 0 || transportClient.Timeout > maxRequestDuration {
		transportClient.Timeout = maxRequestDuration
	}

	client := resty.NewWithClient(&transportClient).
		SetBaseURL(endpoint.String()).
		SetHeader("X-Inner-Api-Key", apiKey).
		SetResponseBodyLimit(maxResponseBytes).
		SetRetryCount(0).
		SetError(Error{}).
		OnBeforeRequest(func(_ *resty.Client, request *resty.Request) error {
			request.ForceContentType("application/json")
			return nil
		}).
		OnAfterResponse(checkResponse)
	client.QueryParam = query
	return &Client{client: client}, nil
}

func checkResponse(_ *resty.Client, response *resty.Response) error {
	if response.StatusCode() == http.StatusOK {
		return nil
	}
	failure, ok := response.Error().(*Error)
	if !ok {
		failure = &Error{}
	}
	failure.Status = response.StatusCode()
	return failure
}

type ControlPlane interface {
	ListChannelProviders(ctx context.Context) (*ProvidersResponse, error)
	ListChannels(ctx context.Context) (*ChannelsResponse, error)
	GetChannel(ctx context.Context, id ChannelId) (*ChannelDetail, error)
	CreateChannel(ctx context.Context, command ChannelCommand) (*ChannelResponse, error)
	UpdateChannel(ctx context.Context, id ChannelId, command ChannelCommand) (*ChannelResponse, error)
	DeleteChannel(ctx context.Context, id ChannelId, version string) (*DeleteChannelResponse, error)
	ReplaceChannel(ctx context.Context, id ChannelId, command ChannelCommand) (*ChannelResponse, error)
	TestChannel(ctx context.Context, command ChannelCommand) (*TestResponse, error)
	TestSavedChannel(ctx context.Context, id ChannelId, command ChannelCommand) (*TestResponse, error)
	BatchGetMemberIMContacts(ctx context.Context, accountIDs []string) (*MemberIMContactsResponse, error)
	GetContact(ctx context.Context, id ContactId) (*ContactDetail, error)
	ListIdentities(ctx context.Context, query PageQuery) (*Page[Identity], error)
	SetBinding(ctx context.Context, id ContactId, command SetBindingCommand) (*ContactResponse, error)
	DeleteBinding(ctx context.Context, id ContactId) (*DeleteBindingResponse, error)
	CreateSyncRun(ctx context.Context, command CreateSyncCommand) (*SyncResponse, error)
	GetLatestSyncRun(ctx context.Context) (*SyncResponse, error)
	ListLatestSyncResults(ctx context.Context, result SyncResultType, query PageQuery) (*Page[SyncResult], error)
}

var _ ControlPlane = (*Client)(nil)

func (c *Client) ListChannelProviders(ctx context.Context) (*ProvidersResponse, error) {
	var result *ProvidersResponse
	_, err := c.client.R().SetContext(ctx).SetResult(&result).Get("/channel-providers")
	return result, err
}

func (c *Client) ListChannels(ctx context.Context) (*ChannelsResponse, error) {
	var result *ChannelsResponse
	_, err := c.client.R().SetContext(ctx).SetResult(&result).Get("/channels")
	return result, err
}

func (c *Client) GetChannel(ctx context.Context, id ChannelId) (*ChannelDetail, error) {
	if !validResourceID(string(id)) {
		return nil, &Error{Status: 400, Code: "invalid_param"}
	}
	var result *ChannelDetail
	_, err := c.client.R().
		SetContext(ctx).
		SetPathParam("id", string(id)).
		SetResult(&result).
		Get("/channels/{id}")
	return result, err
}

func (c *Client) CreateChannel(ctx context.Context, command ChannelCommand) (*ChannelResponse, error) {
	var result *ChannelResponse
	_, err := c.client.R().
		SetContext(ctx).
		SetBody(command).
		SetResult(&result).
		Post("/channels")
	return result, err
}

func (c *Client) UpdateChannel(ctx context.Context, id ChannelId, command ChannelCommand) (*ChannelResponse, error) {
	if !validResourceID(string(id)) {
		return nil, &Error{Status: 400, Code: "invalid_param"}
	}
	var result *ChannelResponse
	_, err := c.client.R().
		SetContext(ctx).
		SetPathParam("id", string(id)).
		SetBody(command).
		SetResult(&result).
		Patch("/channels/{id}")
	return result, err
}

func (c *Client) DeleteChannel(ctx context.Context, id ChannelId, version string) (*DeleteChannelResponse, error) {
	if !validResourceID(string(id)) {
		return nil, &Error{Status: 400, Code: "invalid_param"}
	}
	var result *DeleteChannelResponse
	_, err := c.client.R().
		SetContext(ctx).
		SetPathParam("id", string(id)).
		SetQueryParam("expected_config_version", version).
		SetResult(&result).
		Delete("/channels/{id}")
	return result, err
}

func (c *Client) ReplaceChannel(ctx context.Context, id ChannelId, command ChannelCommand) (*ChannelResponse, error) {
	if !validResourceID(string(id)) {
		return nil, &Error{Status: 400, Code: "invalid_param"}
	}
	var result *ChannelResponse
	_, err := c.client.R().
		SetContext(ctx).
		SetPathParam("id", string(id)).
		SetBody(command).
		SetResult(&result).
		Post("/channels/{id}:replace")
	return result, err
}

func (c *Client) TestChannel(ctx context.Context, command ChannelCommand) (*TestResponse, error) {
	var result *TestResponse
	_, err := c.client.R().
		SetContext(ctx).
		SetBody(command).
		SetResult(&result).
		Post("/channels:test")
	return result, err
}

func (c *Client) TestSavedChannel(ctx context.Context, id ChannelId, command ChannelCommand) (*TestResponse, error) {
	if !validResourceID(string(id)) {
		return nil, &Error{Status: 400, Code: "invalid_param"}
	}
	var result *TestResponse
	_, err := c.client.R().
		SetContext(ctx).
		SetPathParam("id", string(id)).
		SetBody(command).
		SetResult(&result).
		Post("/channels/{id}:test")
	return result, err
}

func (c *Client) BatchGetMemberIMContacts(ctx context.Context, accountIDs []string) (*MemberIMContactsResponse, error) {
	payload := struct {
		AccountIDs []string `json:"account_ids"`
	}{AccountIDs: accountIDs}
	var result *MemberIMContactsResponse
	_, err := c.client.R().
		SetContext(ctx).
		SetBody(payload).
		SetResult(&result).
		Post("/contacts:batch-get-by-account-ids")
	return result, err
}

func (c *Client) GetContact(ctx context.Context, id ContactId) (*ContactDetail, error) {
	if !validResourceID(string(id)) {
		return nil, &Error{Status: 400, Code: "invalid_param"}
	}
	var result *ContactDetail
	_, err := c.client.R().
		SetContext(ctx).
		SetPathParam("id", string(id)).
		SetResult(&result).
		Get("/contacts/{id}")
	return result, err
}

func (c *Client) ListIdentities(ctx context.Context, query PageQuery) (*Page[Identity], error) {
	var result *Page[Identity]
	_, err := c.client.R().
		SetContext(ctx).
		SetQueryParams(pageQuery(query, true)).
		SetResult(&result).
		Get("/identities")
	return result, err
}

func (c *Client) SetBinding(ctx context.Context, id ContactId, command SetBindingCommand) (*ContactResponse, error) {
	if !validResourceID(string(id)) {
		return nil, &Error{Status: 400, Code: "invalid_param"}
	}
	var result *ContactResponse
	_, err := c.client.R().
		SetContext(ctx).
		SetPathParam("id", string(id)).
		SetBody(command).
		SetResult(&result).
		Put("/contacts/{id}/bindings")
	return result, err
}

func (c *Client) DeleteBinding(ctx context.Context, id ContactId) (*DeleteBindingResponse, error) {
	if !validResourceID(string(id)) {
		return nil, &Error{Status: 400, Code: "invalid_param"}
	}
	var result *DeleteBindingResponse
	_, err := c.client.R().
		SetContext(ctx).
		SetPathParam("id", string(id)).
		SetResult(&result).
		Delete("/contacts/{id}/bindings")
	return result, err
}

func (c *Client) CreateSyncRun(ctx context.Context, command CreateSyncCommand) (*SyncResponse, error) {
	var result *SyncResponse
	_, err := c.client.R().
		SetContext(ctx).
		SetBody(command).
		SetResult(&result).
		Post("/sync-runs")
	return result, err
}

func (c *Client) GetLatestSyncRun(ctx context.Context) (*SyncResponse, error) {
	var result *SyncResponse
	_, err := c.client.R().SetContext(ctx).SetResult(&result).Get("/sync-runs/latest")
	return result, err
}

func (c *Client) ListLatestSyncResults(ctx context.Context, result SyncResultType, query PageQuery) (*Page[SyncResult], error) {
	var response *Page[SyncResult]
	_, err := c.client.R().
		SetContext(ctx).
		SetQueryParams(pageQuery(query, false)).
		SetQueryParam("result", string(result)).
		SetResult(&response).
		Get("/sync-runs/latest/records")
	return response, err
}

func validResourceID(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, "/\\?#%")
}

func pageQuery(query PageQuery, keyword bool) map[string]string {
	values := map[string]string{"page": strconv.Itoa(int(query.Page)), "limit": strconv.Itoa(int(query.Limit))}
	if keyword && query.Keyword != "" {
		values["keyword"] = query.Keyword
	}
	return values
}
