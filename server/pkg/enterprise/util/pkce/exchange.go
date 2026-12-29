package pkce

import (
	"context"

	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"golang.org/x/oauth2"
)

func ExchangeOauth2OrOidcToken(ctx context.Context, config *oauth2.Config, isPKCE bool, cache *redisutil.Cache, cacheKey string, code string, state string) (*oauth2.Token, error) {
	if isPKCE {
		verifier, err := cache.GetDel(ctx, cacheKey)
		if err != nil {
			return nil, err
		}
		return config.Exchange(
			ctx,
			code,
			oauth2.SetAuthURLParam("state", state),
			oauth2.SetAuthURLParam("code_verifier", verifier),
		)
	}
	return config.Exchange(ctx, code, oauth2.SetAuthURLParam("state", state))
}
