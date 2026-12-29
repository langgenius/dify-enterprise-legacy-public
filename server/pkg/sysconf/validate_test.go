package sysconf

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"testing"
	"time"
)

// generateTestCertificate generates a self-signed certificate for testing
func generateTestCertificate(t *testing.T) []byte {
	t.Helper()

	// Generate private key
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("failed to generate private key: %v", err)
	}

	// Create certificate template
	serialNumber, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		t.Fatalf("failed to generate serial number: %v", err)
	}

	template := x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			Organization: []string{"Test Organization"},
			CommonName:   "test.example.com",
		},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}

	// Create self-signed certificate
	certDER, err := x509.CreateCertificate(rand.Reader, &template, &template, &privateKey.PublicKey, privateKey)
	if err != nil {
		t.Fatalf("failed to create certificate: %v", err)
	}

	return certDER
}

// generateTestKey generates a private key for testing
func generateTestKey(t *testing.T) []byte {
	t.Helper()

	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("failed to generate private key: %v", err)
	}

	return x509.MarshalPKCS1PrivateKey(privateKey)
}

// encodeToPEM encodes certificate or key bytes to PEM format
func encodeToPEM(derBytes []byte, blockType string) string {
	return string(pem.EncodeToMemory(&pem.Block{
		Type:  blockType,
		Bytes: derBytes,
	}))
}

func TestValidateCompression(t *testing.T) {
	tests := []struct {
		name        string
		compression string
		wantErr     bool
	}{
		{
			name:        "valid gzip compression",
			compression: CompressionGzip,
			wantErr:     false,
		},
		{
			name:        "valid none compression",
			compression: CompressionNone,
			wantErr:     false,
		},
		{
			name:        "invalid compression type",
			compression: "deflate",
			wantErr:     true,
		},
		{
			name:        "empty compression",
			compression: "",
			wantErr:     true,
		},
		{
			name:        "invalid compression uppercase",
			compression: "GZIP",
			wantErr:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCompression(tt.compression)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateCompression() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestValidateTlsConfig(t *testing.T) {
	// Generate test certificates
	certDER := generateTestCertificate(t)
	validCAPEM := encodeToPEM(certDER, "CERTIFICATE")
	validCertPEM := encodeToPEM(certDER, "CERTIFICATE")

	keyDER := generateTestKey(t)
	validKeyPEM := encodeToPEM(keyDER, "RSA PRIVATE KEY")

	invalidPEM := "not a valid PEM certificate"

	tests := []struct {
		name    string
		scheme  string
		tls     *OtelExporterTlsConfig
		wantErr bool
	}{
		{
			name:    "plaintext http scheme skips cert validation",
			scheme:  "http",
			tls:     &OtelExporterTlsConfig{},
			wantErr: false,
		},
		{
			name:    "plaintext grpc scheme skips cert validation",
			scheme:  "grpc",
			tls:     &OtelExporterTlsConfig{},
			wantErr: false,
		},
		{
			name:   "https insecure skip verify should pass",
			scheme: "https",
			tls: &OtelExporterTlsConfig{
				InsecureSkipVerify: true,
			},
			wantErr: false,
		},
		{
			name:   "https valid CA PEM only",
			scheme: "https",
			tls: &OtelExporterTlsConfig{
				CAPem: validCAPEM,
			},
			wantErr: false,
		},
		{
			name:   "https valid CA PEM with client cert",
			scheme: "https",
			tls: &OtelExporterTlsConfig{
				CAPem:         validCAPEM,
				ClientCertPem: validCertPEM,
			},
			wantErr: false,
		},
		{
			name:   "https valid CA PEM with client cert and key",
			scheme: "https",
			tls: &OtelExporterTlsConfig{
				CAPem:         validCAPEM,
				ClientCertPem: validCertPEM,
				ClientKeyPem:  validKeyPEM,
			},
			wantErr: false,
		},
		{
			name:   "https invalid CA PEM should fail",
			scheme: "https",
			tls: &OtelExporterTlsConfig{
				CAPem: invalidPEM,
			},
			wantErr: true,
		},
		{
			name:   "https valid CA but invalid client cert should fail",
			scheme: "https",
			tls: &OtelExporterTlsConfig{
				CAPem:         validCAPEM,
				ClientCertPem: invalidPEM,
			},
			wantErr: true,
		},
		{
			name:   "https valid CA and cert but invalid client key should fail",
			scheme: "https",
			tls: &OtelExporterTlsConfig{
				CAPem:         validCAPEM,
				ClientCertPem: validCertPEM,
				ClientKeyPem:  invalidPEM,
			},
			wantErr: true,
		},
		{
			name:    "https empty CA PEM should fail",
			scheme:  "https",
			tls:     &OtelExporterTlsConfig{},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateTlsConfig(tt.scheme, tt.tls)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateTlsConfig() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestOtelExporterEndpoint_Validate(t *testing.T) {
	// Generate test certificates
	certDER := generateTestCertificate(t)
	validCAPEM := encodeToPEM(certDER, "CERTIFICATE")
	validCertPEM := encodeToPEM(certDER, "CERTIFICATE")

	keyDER := generateTestKey(t)
	validKeyPEM := encodeToPEM(keyDER, "RSA PRIVATE KEY")

	invalidPEM := "not a valid PEM certificate"

	tests := []struct {
		name     string
		endpoint *OtelExporterEndpoint
		wantErr  bool
	}{
		{
			name: "valid http endpoint",
			endpoint: &OtelExporterEndpoint{
				Enabled:     true,
				Endpoint:    "http://otel.example.com:4318/v1/metrics",
				Compression: CompressionGzip,
				Protocol:    ExporterProtocolHttpProtobuf,
				Timeout:     30 * time.Second,
			},
			wantErr: false,
		},
		{
			name: "valid https endpoint with CA",
			endpoint: &OtelExporterEndpoint{
				Enabled:     true,
				Endpoint:    "https://otel.example.com:4318/v1/metrics",
				Compression: CompressionNone,
				Protocol:    ExporterProtocolHttpJson,
				Timeout:     30 * time.Second,
				TLS: OtelExporterTlsConfig{
					CAPem: validCAPEM,
				},
			},
			wantErr: false,
		},
		{
			name: "valid grpcs endpoint with skip verify",
			endpoint: &OtelExporterEndpoint{
				Enabled:     true,
				Endpoint:    "grpcs://otel.example.com:4317",
				Compression: CompressionGzip,
				Protocol:    ExporterProtocolGrpc,
				Timeout:     30 * time.Second,
				TLS: OtelExporterTlsConfig{
					InsecureSkipVerify: true,
				},
			},
			wantErr: false,
		},
		{
			name: "AliCloud ARMS-style http endpoint with token path",
			endpoint: &OtelExporterEndpoint{
				Enabled:     true,
				Endpoint:    "http://tracing-analysis-dc-sh.aliyuncs.com/adapt_xyz/api/otlp/traces",
				Compression: CompressionGzip,
				Protocol:    ExporterProtocolHttpProtobuf,
				Timeout:     30 * time.Second,
			},
			wantErr: false,
		},
		{
			name: "missing scheme should fail",
			endpoint: &OtelExporterEndpoint{
				Enabled:     true,
				Endpoint:    "otel.example.com:4318",
				Compression: CompressionGzip,
				Protocol:    ExporterProtocolHttpProtobuf,
				Timeout:     30 * time.Second,
			},
			wantErr: true,
		},
		{
			name: "unsupported scheme should fail",
			endpoint: &OtelExporterEndpoint{
				Enabled:     true,
				Endpoint:    "ftp://otel.example.com:4318",
				Compression: CompressionGzip,
				Protocol:    ExporterProtocolHttpProtobuf,
				Timeout:     30 * time.Second,
			},
			wantErr: true,
		},
		{
			name: "invalid compression should fail",
			endpoint: &OtelExporterEndpoint{
				Enabled:     true,
				Endpoint:    "http://otel.example.com:4318/v1/metrics",
				Compression: "snappy",
				Protocol:    ExporterProtocolHttpProtobuf,
				Timeout:     30 * time.Second,
			},
			wantErr: true,
		},
		{
			name: "invalid TLS config under https should fail",
			endpoint: &OtelExporterEndpoint{
				Enabled:     true,
				Endpoint:    "https://otel.example.com:4318/v1/metrics",
				Compression: CompressionGzip,
				Protocol:    ExporterProtocolHttpProtobuf,
				Timeout:     30 * time.Second,
				TLS: OtelExporterTlsConfig{
					CAPem: invalidPEM,
				},
			},
			wantErr: true,
		},
		{
			name: "endpoint with headers and valid config",
			endpoint: &OtelExporterEndpoint{
				Enabled:     true,
				Endpoint:    "http://otel.example.com:4318/v1/metrics",
				Compression: CompressionGzip,
				Protocol:    ExporterProtocolHttpProtobuf,
				Timeout:     30 * time.Second,
				Headers: map[string]string{
					"Authorization": "Bearer token123",
					"X-Custom":      "value",
				},
			},
			wantErr: false,
		},
		{
			name: "endpoint with mTLS over https",
			endpoint: &OtelExporterEndpoint{
				Enabled:     true,
				Endpoint:    "https://otel.example.com:4318/v1/metrics",
				Compression: CompressionGzip,
				Protocol:    ExporterProtocolHttpProtobuf,
				Timeout:     30 * time.Second,
				TLS: OtelExporterTlsConfig{
					CAPem:         validCAPEM,
					ClientCertPem: validCertPEM,
					ClientKeyPem:  validKeyPEM,
				},
			},
			wantErr: false,
		},
	}

	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.endpoint.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("OtelExporterEndpoint.Validate() index = %d, error = %v, wantErr %v", i, err, tt.wantErr)
			}
		})
	}
}

func TestParseEndpoint(t *testing.T) {
	tests := []struct {
		name     string
		endpoint string
		wantErr  bool
	}{
		{name: "http URL", endpoint: "http://otel.example.com:4318/v1/metrics", wantErr: false},
		{name: "https URL", endpoint: "https://otel.example.com:4318/v1/metrics", wantErr: false},
		{name: "grpc URL", endpoint: "grpc://otel.example.com:4317", wantErr: false},
		{name: "grpcs URL", endpoint: "grpcs://otel.example.com:4317", wantErr: false},
		{name: "ARMS URL", endpoint: "http://tracing-analysis-dc-sh.aliyuncs.com/adapt_xyz/api/otlp/traces", wantErr: false},
		{name: "host:port without scheme", endpoint: "otel.example.com:4318/v1/metrics", wantErr: true},
		{name: "ftp scheme rejected", endpoint: "ftp://otel.example.com:4318", wantErr: true},
		{name: "empty endpoint", endpoint: "", wantErr: true},
		{name: "scheme without host", endpoint: "https://", wantErr: true},
		{name: "userinfo rejected", endpoint: "http://user:pass@otel:4318", wantErr: true},
		{name: "uppercase scheme accepted", endpoint: "HTTPS://otel:4318", wantErr: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseEndpoint(tt.endpoint)
			if (err != nil) != tt.wantErr {
				t.Errorf("parseEndpoint(%q) error = %v, wantErr %v", tt.endpoint, err, tt.wantErr)
			}
		})
	}
}
