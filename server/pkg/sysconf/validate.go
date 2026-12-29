package sysconf

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/url"
	"strings"
)

func isPlaintextScheme(scheme string) bool {
	return scheme == "http" || scheme == "grpc"
}

// IsPlaintextEndpoint reports whether the configured endpoint URL uses an
// http/grpc (non-TLS) scheme. Returns false for malformed URLs.
func IsPlaintextEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	return isPlaintextScheme(strings.ToLower(u.Scheme))
}

func validateValidPEM(pemStr string) error {
	block, _ := pem.Decode([]byte(pemStr))
	if block == nil {
		return errors.New("failed to decode PEM block")
	}
	_, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return err
	}
	return nil
}

func validateValidKeyPEM(pemStr string) error {
	block, _ := pem.Decode([]byte(pemStr))
	if block == nil {
		return errors.New("failed to decode PEM block")
	}
	// Try parsing as PKCS1 private key
	_, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err == nil {
		return nil
	}
	// Try parsing as PKCS8 private key
	_, err = x509.ParsePKCS8PrivateKey(block.Bytes)
	if err == nil {
		return nil
	}
	// Try parsing as EC private key
	_, err = x509.ParseECPrivateKey(block.Bytes)
	if err == nil {
		return nil
	}
	return errors.New("failed to parse private key")
}

func validateTlsConfig(scheme string, tls *OtelExporterTlsConfig) error {
	if isPlaintextScheme(scheme) {
		return nil
	}
	if tls.InsecureSkipVerify {
		return nil
	}

	// try to decode the pem encoded strings
	if err := validateValidPEM(tls.CAPem); err != nil {
		return err
	}
	if tls.ClientCertPem != "" {
		if err := validateValidPEM(tls.ClientCertPem); err != nil {
			return err
		}
	}
	if tls.ClientKeyPem != "" {
		if err := validateValidKeyPEM(tls.ClientKeyPem); err != nil {
			return err
		}
	}
	return nil
}

func validateCompression(compression string) error {
	if compression != "gzip" && compression != "none" {
		return errors.New("compression must be one of gzip or none")
	}
	return nil
}

func parseEndpoint(endpoint string) (*url.URL, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, errors.New("endpoint is not a valid URL: " + err.Error())
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "grpc", "grpcs":
	case "":
		return nil, errors.New("endpoint must include a scheme (http, https, grpc, grpcs)")
	default:
		return nil, errors.New("endpoint scheme must be one of http, https, grpc, grpcs")
	}
	if u.Host == "" {
		return nil, errors.New("endpoint host is empty")
	}
	if u.User != nil {
		return nil, errors.New("endpoint must not include userinfo; pass credentials via headers instead")
	}
	return u, nil
}

func (o *OtelExporterEndpoint) Validate() error {
	if !o.Enabled {
		// for disabled endpoints, we don't need to validate anything
		return nil
	}
	u, err := parseEndpoint(o.Endpoint)
	if err != nil {
		return err
	}
	if err := validateTlsConfig(strings.ToLower(u.Scheme), &o.TLS); err != nil {
		return err
	}
	if err := validateCompression(o.Compression); err != nil {
		return err
	}
	return nil
}
