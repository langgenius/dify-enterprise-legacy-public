package account

import "strings"

// emailProvider describes how a consumer mailbox provider treats equivalent addresses.
type emailProvider struct {
	canonicalDomain string
	normalizeLocal  func(local string) string
}

var protonTransparentChars = strings.NewReplacer(".", "", "_", "", "-", "")

func stripTag(local string) string {
	before, _, _ := strings.Cut(local, "+")
	return before
}

func stripGmailDots(local string) string {
	return strings.ReplaceAll(stripTag(local), ".", "")
}

func stripProtonChars(local string) string {
	return protonTransparentChars.Replace(stripTag(local))
}

// emailProviders mirrors Dify core's api/services/account_email.py. Keep the two in sync.
var emailProviders = map[string]emailProvider{
	"gmail.com":      {canonicalDomain: "gmail.com", normalizeLocal: stripGmailDots},
	"googlemail.com": {canonicalDomain: "gmail.com", normalizeLocal: stripGmailDots},
	"outlook.com":    {canonicalDomain: "outlook.com", normalizeLocal: stripTag},
	"hotmail.com":    {canonicalDomain: "hotmail.com", normalizeLocal: stripTag},
	"live.com":       {canonicalDomain: "live.com", normalizeLocal: stripTag},
	"msn.com":        {canonicalDomain: "msn.com", normalizeLocal: stripTag},
	"icloud.com":     {canonicalDomain: "icloud.com", normalizeLocal: stripTag},
	"me.com":         {canonicalDomain: "icloud.com", normalizeLocal: stripTag},
	"mac.com":        {canonicalDomain: "icloud.com", normalizeLocal: stripTag},
	"protonmail.com": {canonicalDomain: "protonmail.com", normalizeLocal: stripProtonChars},
	"proton.me":      {canonicalDomain: "proton.me", normalizeLocal: stripProtonChars},
	"pm.me":          {canonicalDomain: "pm.me", normalizeLocal: stripProtonChars},
	"protonmail.ch":  {canonicalDomain: "protonmail.ch", normalizeLocal: stripProtonChars},
}

// NormalizeEmail returns the value Dify core stores in accounts.normalized_email.
func NormalizeEmail(email string) string {
	normalized := pythonLower(email)
	at := strings.LastIndex(normalized, "@")
	if at < 0 {
		return normalized
	}
	provider, ok := emailProviders[normalized[at+1:]]
	if !ok {
		return normalized
	}
	return provider.normalizeLocal(normalized[:at]) + "@" + provider.canonicalDomain
}
