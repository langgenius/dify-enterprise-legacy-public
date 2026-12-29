package v1

import "fmt"

func (x *ResolveApiTokenRouteRequest) Redact() string {
	if x == nil {
		return "ResolveApiTokenRouteRequest{}"
	}
	return fmt.Sprintf("ResolveApiTokenRouteRequest{token_set:%t}", x.GetToken() != "")
}

func (x *ExchangeTokenRequest) Redact() string {
	if x == nil {
		return "ExchangeTokenRequest{}"
	}
	return fmt.Sprintf("ExchangeTokenRequest{join_token_set:%t}", x.GetJoinToken() != "")
}

func (x *ResolveWebAppRouteRequest) Redact() string {
	if x == nil {
		return "ResolveWebAppRouteRequest{}"
	}
	return fmt.Sprintf(
		"ResolveWebAppRouteRequest{app_code:%q passport_set:%t}",
		x.GetAppCode(),
		x.GetPassport() != "",
	)
}
