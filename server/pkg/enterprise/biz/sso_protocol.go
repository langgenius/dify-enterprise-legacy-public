package biz

type SSOProtocol string

const (
	ProtocolSAML   SSOProtocol = "saml"
	ProtocolOIDC   SSOProtocol = "oidc"
	ProtocolOAuth2 SSOProtocol = "oauth2"
)
