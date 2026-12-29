package auth

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/go-kratos/kratos/v3/errors"
	km "github.com/go-kratos/kratos/v3/middleware"
	"github.com/go-kratos/kratos/v3/transport"
	"github.com/langgenius/dify-enterprise/pkg/auth/jwtctx"

	goJwt "github.com/golang-jwt/jwt/v5"
)

var (
	ErrUnauthorized = errors.Unauthorized("UNAUTHORIZED", "Unauthorized")
)

const (
	CookieAccessToken    = "access_token"
	CookieWebAccessToken = "webapp_access_token"
	CookieRefreshToken   = "refresh_token"
	CookieCsrfToken      = "csrf_token"

	HeaderCsrfToken = "X-CSRF-Token"
)

type tokenVerifier struct {
	jwtKey         string
	verifier       func(token string, key string) (goJwt.Claims, bool)
	tokenExtractor func(HeaderReader) string
	validateCsrf   bool
}

type HeaderReader interface {
	Get(key string) string
}

func extractFromCookie(header HeaderReader, cookieName string) string {
	cookieHeader := header.Get("Cookie")
	cookies, err := http.ParseCookie(cookieHeader)
	if err != nil {
		return ""
	}
	ret := ""
	for _, cookie := range cookies {
		if cookie.Name == cookieName || cookie.Name == fmt.Sprintf("__Host-%s", cookieName) {
			ret = cookie.Value
		}
	}
	return ret
}

func extractTokenFromCookie(header HeaderReader) string {
	return extractFromCookie(header, CookieAccessToken)
}

func WebAppAccessTokenFromCookie(header HeaderReader) string {
	return extractFromCookie(header, CookieWebAccessToken)
}

func verifyCsrfToken(tokenStr string, key string) (goJwt.Claims, bool) {
	token, err := goJwt.ParseWithClaims(tokenStr, &CsrfClaims{}, func(token *goJwt.Token) (any, error) {
		return []byte(key), nil
	})
	if err != nil || !token.Valid {
		return nil, false
	}
	return token.Claims, true
}

func extractTokenFromHeader(header HeaderReader) string {
	tokenLine := header.Get("Authorization")
	if tokenLine == "" {
		return ""
	}
	tokenParts := strings.SplitN(tokenLine, " ", 2)
	if len(tokenParts) < 2 || !strings.EqualFold(tokenParts[0], "Bearer") {
		return ""
	}
	return tokenParts[1]
}

func FromCookie() *tokenVerifier {
	return &tokenVerifier{
		jwtKey:         "",
		verifier:       nil,
		tokenExtractor: extractTokenFromCookie,
		validateCsrf:   false,
	}
}

func FromHeader() *tokenVerifier {
	return &tokenVerifier{
		jwtKey:         "",
		verifier:       nil,
		tokenExtractor: extractTokenFromHeader,
		validateCsrf:   false,
	}
}

func FromCookieOrHeader() *tokenVerifier {
	return &tokenVerifier{
		jwtKey:   "",
		verifier: nil,
		// for backward compatibility
		tokenExtractor: func(header HeaderReader) string {
			token := extractTokenFromCookie(header)
			if token == "" {
				return extractTokenFromHeader(header)
			}
			return token
		},
		validateCsrf: false,
	}
}

func (b *tokenVerifier) WithValidateCsrf(valideCsrfToken bool) *tokenVerifier {
	b.validateCsrf = valideCsrfToken
	return b
}

func (b *tokenVerifier) WithKey(jwtKey string) *tokenVerifier {
	b.jwtKey = jwtKey
	return b
}

func (b *tokenVerifier) WithVerifier(verifier func(token string, key string) (goJwt.Claims, bool)) *tokenVerifier {
	b.verifier = verifier
	return b
}

func (b *tokenVerifier) VerifyAccessToken(header HeaderReader) (goJwt.Claims, error) {
	token := b.tokenExtractor(header)
	claim, ok := b.verifier(token, b.jwtKey)
	if !ok {
		return nil, ErrUnauthorized
	}
	return claim, nil
}

func (b *tokenVerifier) VerifyAccessTokenWithContext(ctx context.Context, header HeaderReader) (context.Context, error) {
	claim, err := b.VerifyAccessToken(header)
	if err != nil {
		return nil, err
	}
	return jwtctx.NewContext(ctx, claim), nil
}

// VerifyCsrfToken to ensure that the CSRF token is from the session where user is logged in
// claims is the verified access token claims
func (b *tokenVerifier) VerifyCsrfToken(header HeaderReader, claim goJwt.Claims) error {
	if claim == nil {
		return ErrUnauthorized
	}
	csrfToken := header.Get(HeaderCsrfToken)
	if csrfToken == "" {
		return ErrUnauthorized
	}
	userId, err := extractUserIdFromClaims(claim)
	if err != nil {
		return err
	}
	csrfClaims, ok := verifyCsrfToken(csrfToken, b.jwtKey)
	if !ok {
		return ErrUnauthorized
	}
	if csrfClaims.(*CsrfClaims).Sub != userId {
		return ErrUnauthorized
	}
	return nil
}

func (b *tokenVerifier) AsMiddleware() km.Middleware {
	return func() km.Middleware {
		return func(handler km.Handler) km.Handler {
			return func(ctx context.Context, req any) (reply any, err error) {
				if tr, ok := transport.FromServerContext(ctx); ok {
					jwtToken := b.tokenExtractor(tr.RequestHeader())
					claim, ok := b.verifier(jwtToken, b.jwtKey)
					if !ok {
						return nil, ErrUnauthorized
					}
					ctx = jwtctx.NewContext(ctx, claim)
					if b.validateCsrf {
						err = b.VerifyCsrfToken(tr.RequestHeader(), claim)
						if err != nil {
							return nil, err
						}
					}
					return handler(ctx, req)
				}
				return nil, ErrUnauthorized
			}

		}
	}()
}
