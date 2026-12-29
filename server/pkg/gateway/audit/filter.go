package audit

import (
	"net/http"
	"slices"
	"strings"
)

var DefaultChain = Chain{
	Filters: []Filter{
		MethodFilter{
			WhiteList: []string{
				"GET", "POST", "DELETE", "PATCH", "PUT",
			},
		},
		PrefixFilter{
			WhiteList: []string{
				"/console/api/",
				"/v1/dashboard/api/",
				"/scim/v2/",
				"/admin-api/v1/",
				"/api/",
			},
		},
		ApiFilter{
			Rules: []Apis{
				{
					Name:    "datasetApi",
					Methods: []string{"*"},
					Prefix:  "/console/api/datasets",
				},
				{
					Name:    "appsApi",
					Methods: []string{"*"},
					Prefix:  "/console/api/apps",
				},
				{
					Name:    "enterpriseApi",
					Methods: []string{"*"},
					Prefix:  "/console/api/enterprise",
				},
				{
					Name:    "workspaceApi",
					Methods: []string{"*"},
					Prefix:  "/console/api/workspace",
				},
				{
					Name:    "accountApi",
					Methods: []string{"*"},
					Prefix:  "/console/api/account",
				},
				{
					Name:    "login",
					Methods: []string{"*"},
					Prefix:  "/console/api/login",
				},
				{
					Name:    "emailCodeLogin",
					Methods: []string{"*"},
					Prefix:  "/console/api/email-code-login",
				},
				{
					Name:    "dashboardApi",
					Methods: []string{"*"},
					Prefix:  "/v1/dashboard/api",
				},
				{
					Name:    "scimApi",
					Methods: []string{"*"},
					Prefix:  "/scim/v2",
				},
				{
					Name:    "adminApi",
					Methods: []string{"*"},
					Prefix:  "/admin-api/v1",
				},
				{
					Name:    "webAppLogin",
					Methods: []string{"*"},
					Prefix:  "/api/login",
				},
				{
					Name:    "webAppEmailCodeLogin",
					Methods: []string{"*"},
					Prefix:  "/api/email-code-login",
				},
			},
		},
	},
}

type Chain struct {
	Filters []Filter
}

func (c Chain) Exec(req *http.Request) bool {
	for _, f := range c.Filters {
		if f.Filter(req) {
			continue
		}
		return false
	}
	return true
}

type Filter interface {
	Filter(r *http.Request) bool
}

type MethodFilter struct {
	WhiteList []string
}

func (m MethodFilter) Filter(r *http.Request) bool {
	return slices.Contains(m.WhiteList, r.Method)
}

type PrefixFilter struct {
	WhiteList []string
}

func (p PrefixFilter) Filter(r *http.Request) bool {
	for _, v := range p.WhiteList {
		if strings.HasPrefix(r.URL.Path, v) {
			return true
		}
	}

	return false
}

type Apis struct {
	Name    string
	Methods []string
	Prefix  string
}

type ApiFilter struct {
	Rules []Apis
}

func (a ApiFilter) Filter(r *http.Request) bool {
	reqMethod := strings.ToLower(r.Method)

	for _, rule := range a.Rules {
		if !methodMatch(rule.Methods, reqMethod) {
			continue
		}

		if strings.HasPrefix(r.URL.Path, rule.Prefix) {
			return true
		}
	}
	return false
}

func methodMatch(methods []string, reqMethod string) bool {
	for _, m := range methods {
		m = strings.ToLower(m)
		if m == "*" || m == "all" || m == reqMethod {
			return true
		}
	}
	return false
}
