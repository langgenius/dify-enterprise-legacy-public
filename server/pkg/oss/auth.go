package oss

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
)

const (
	// defaultAccessKey is the fixed access key that must be used for authentication
	defaultAccessKey = "dify-enterprise"
)

// authenticate verifies the request using multiple authentication methods
func authenticate(r *http.Request, innerApiKey string) bool {
	authHeader := r.Header.Get("Authorization")
	if strings.HasPrefix(authHeader, aws4Algorithm) {
		return authenticateAWS4(r, innerApiKey)
	}

	accessKey, secretKey, ok := r.BasicAuth()
	if ok {
		accessKeyMatch := subtle.ConstantTimeCompare([]byte(accessKey), []byte(defaultAccessKey)) == 1
		secretKeyMatch := subtle.ConstantTimeCompare([]byte(secretKey), []byte(innerApiKey)) == 1
		return accessKeyMatch && secretKeyMatch
	}

	if after, ok0 := strings.CutPrefix(authHeader, "Bearer "); ok0 {
		token := after
		return subtle.ConstantTimeCompare([]byte(token), []byte(innerApiKey)) == 1
	}

	return false
}

func authenticateAWS4(r *http.Request, innerApiKey string) bool {
	authHeader := r.Header.Get("Authorization")

	// Parse Authorization header
	// Format: AWS4-HMAC-SHA256 Credential=<access_key>/<date>/<region>/<service>/aws4_request, SignedHeaders=<headers>, Signature=<sig>
	credential, signedHeaders, signature, ok := parseAWS4AuthHeader(authHeader)
	if !ok {
		return false
	}
	accessKey, dateStamp, region, service, _ := parseAWS4Credential(credential)

	if subtle.ConstantTimeCompare([]byte(accessKey), []byte(defaultAccessKey)) != 1 {
		return false
	}

	amzDate := r.Header.Get("X-Amz-Date")
	if amzDate == "" {
		amzDate = r.Header.Get("Date")
	}
	if amzDate == "" {
		return false
	}

	expectedSignature := calculateAWS4Signature(r, innerApiKey, dateStamp, region, service, signedHeaders, amzDate)

	if subtle.ConstantTimeCompare([]byte(signature), []byte(expectedSignature)) != 1 {
		return false
	}

	return true
}

func parseAWS4Credential(credential string) (accessKey, dateStamp, region, service, aws4Request string) {
	parts := strings.Split(credential, "/")
	if len(parts) < 5 {
		return "", "", "", "", ""
	}
	// in our env, the credential can contain slash, so we cannot simply split by slash
	// we need to parse from the end, and the left most is the actual secret key

	reversed := make([]string, len(parts))
	for i := range parts {
		reversed[i] = parts[len(parts)-1-i]
	}
	aws4Request = reversed[0]
	service = reversed[1]
	region = reversed[2]
	dateStamp = reversed[3]

	reversed = reversed[4:]
	// reverse the slice again
	slices.Reverse(reversed)
	accessKey = strings.Join(reversed, "/")
	return
}

func parseAWS4AuthHeader(header string) (credential, signedHeaders, signature string, ok bool) {
	// Remove algorithm prefix
	header = strings.TrimPrefix(header, aws4Algorithm)
	header = strings.TrimSpace(header)

	parts := strings.SplitSeq(header, ",")
	for part := range parts {
		part = strings.TrimSpace(part)
		if after, ok0 := strings.CutPrefix(part, "Credential="); ok0 {
			credential = after
		} else if after, ok0 := strings.CutPrefix(part, "SignedHeaders="); ok0 {
			signedHeaders = after
		} else if after, ok0 := strings.CutPrefix(part, "Signature="); ok0 {
			signature = after
		}
	}

	ok = credential != "" && signedHeaders != "" && signature != ""
	return
}

func calculateAWS4Signature(r *http.Request, innerApiKey, dateStamp, region, service, signedHeaders, amzDate string) string {
	canonicalRequest := createCanonicalRequest(r, signedHeaders)

	credentialScope := fmt.Sprintf("%s/%s/%s/%s", dateStamp, region, service, aws4Request)
	stringToSign := createStringToSign(amzDate, credentialScope, canonicalRequest)

	signingKey := getSignatureKey(innerApiKey, dateStamp, region, service)

	signature := hmacSHA256(signingKey, []byte(stringToSign))
	return hex.EncodeToString(signature)
}

// createCanonicalRequest creates the canonical request string
func createCanonicalRequest(r *http.Request, signedHeaders string) string {
	// HTTP method
	method := r.Method

	// Canonical URI (URL-encoded path)
	canonicalURI := r.URL.Path
	if canonicalURI == "" {
		canonicalURI = "/"
	}

	canonicalQueryString := createCanonicalQueryString(r.URL.Query())

	canonicalHeaders := createCanonicalHeaders(r, signedHeaders)

	signedHeadersList := signedHeaders

	payloadHash := r.Header.Get("X-Amz-Content-Sha256")
	if payloadHash == "" {
		// If not provided, calculate from body (for unsigned payload, use UNSIGNED-PAYLOAD)
		payloadHash = "UNSIGNED-PAYLOAD"
	}

	canonicalRequest := strings.Join([]string{
		method,
		canonicalURI,
		canonicalQueryString,
		canonicalHeaders,
		signedHeadersList,
		payloadHash,
	}, "\n")

	return canonicalRequest
}

func createCanonicalQueryString(query url.Values) string {
	if len(query) == 0 {
		return ""
	}

	// Sort parameters
	keys := make([]string, 0, len(query))
	for k := range query {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var pairs []string
	for _, k := range keys {
		values := query[k]
		sort.Strings(values)
		for _, v := range values {
			pairs = append(pairs, fmt.Sprintf("%s=%s",
				url.QueryEscape(k),
				url.QueryEscape(v)))
		}
	}

	return strings.Join(pairs, "&")
}

func createCanonicalHeaders(r *http.Request, signedHeaders string) string {
	headers := strings.Split(signedHeaders, ";")
	var canonicalHeaders []string

	for _, header := range headers {
		header = strings.ToLower(strings.TrimSpace(header))
		var value string
		if header == "host" {
			value = r.Host
		} else {
			value = r.Header.Get(header)
		}
		// Trim whitespace and reduce multiple spaces to single space
		value = strings.TrimSpace(value)
		canonicalHeaders = append(canonicalHeaders, fmt.Sprintf("%s:%s", header, value))
	}

	return strings.Join(canonicalHeaders, "\n") + "\n"
}

func createStringToSign(amzDate, credentialScope, canonicalRequest string) string {
	// Hash the canonical request
	hash := sha256.Sum256([]byte(canonicalRequest))
	hashedCanonicalRequest := hex.EncodeToString(hash[:])

	return strings.Join([]string{
		aws4Algorithm,
		amzDate,
		credentialScope,
		hashedCanonicalRequest,
	}, "\n")
}

func getSignatureKey(secretKey, dateStamp, region, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secretKey), []byte(dateStamp))
	kRegion := hmacSHA256(kDate, []byte(region))
	kService := hmacSHA256(kRegion, []byte(service))
	kSigning := hmacSHA256(kService, []byte(aws4Request))
	return kSigning
}

func hmacSHA256(key, data []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(data)
	return h.Sum(nil)
}
