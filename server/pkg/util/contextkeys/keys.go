package contextkeys

type contextKey string

const (
	// CallbackRequestKey is used to store SSO callback request in context
	CallbackRequestKey contextKey = "callback-request"
	// ClaimKey is used to store JWT claim in context
	ClaimKey contextKey = "dify-claim"
	// ClientIPKey is used to store extracted client IP in context
	ClientIPKey contextKey = "client-ip"
)
