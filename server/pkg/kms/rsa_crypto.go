package kms

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
)

const (
	// HybridPrefix is the prefix for hybrid encrypted data
	HybridPrefix = "HYBRID:"
	// AESKeySize is the size of AES key in bytes
	AESKeySize = 16
	// EAXNonceSize is the size of EAX nonce in bytes (compatible with Python)
	EAXNonceSize = 16
	// EAXTagSize is the size of EAX authentication tag in bytes
	EAXTagSize = 16
)

// EncryptDecoder holds RSA key and cipher for batch decryption operations.
type EncryptDecoder struct {
	RSAKey     *rsa.PrivateKey
	RSAPublic  *rsa.PublicKey
	OAEPCipher *PKCS1OAEPCipher
}

// hybridEncrypt performs RSA + AES-EAX hybrid encryption (compatible with Python)
func hybridEncrypt(plaintext []byte, publicKey *rsa.PublicKey) ([]byte, error) {
	// Generate random AES key
	aesKey := make([]byte, AESKeySize)
	if _, err := rand.Read(aesKey); err != nil {
		return nil, fmt.Errorf("failed to generate AES key: %w", err)
	}

	// Encrypt plaintext with AES-EAX (Python compatible)
	ciphertext, nonce, tag, err := aesEAXEncrypt(aesKey, plaintext)
	if err != nil {
		return nil, fmt.Errorf("failed to encrypt with AES-EAX: %w", err)
	}

	// Create PKCS#1 OAEP cipher using our implementation (like Python)
	oaep, err := newOAEPCipher(publicKey)
	if err != nil {
		return nil, fmt.Errorf("failed to create OAEP cipher: %w", err)
	}

	// Encrypt AES key with RSA using our PKCS#1 OAEP implementation
	encryptedAESKey, err := oaep.Encrypt(aesKey)
	if err != nil {
		return nil, fmt.Errorf("failed to encrypt AES key: %w", err)
	}

	// Combine: HYBRID: + encrypted_aes_key + nonce + tag + ciphertext (Python format)
	result := make([]byte, 0, len(HybridPrefix)+len(encryptedAESKey)+len(nonce)+len(tag)+len(ciphertext))
	result = append(result, []byte(HybridPrefix)...)
	result = append(result, encryptedAESKey...)
	result = append(result, nonce...)
	result = append(result, tag...)
	result = append(result, ciphertext...)

	return result, nil
}

// HybridDecryptWithDecoder performs RSA + AES-EAX hybrid decryption using a pre-created decoder.
// Exported for backward compatibility with utils.DecryptTokenWithDecoding.
func HybridDecryptWithDecoder(encryptedData []byte, decoder *EncryptDecoder) ([]byte, error) {
	// Check for hybrid prefix
	if !strings.HasPrefix(string(encryptedData), HybridPrefix) {
		// Legacy RSA-only decryption using our implementation
		return decoder.OAEPCipher.Decrypt(encryptedData)
	}

	// Remove prefix
	data := encryptedData[len(HybridPrefix):]

	// Calculate RSA key size in bytes
	rsaKeySize := decoder.RSAKey.Size()

	// Validate data length
	if len(data) < rsaKeySize+EAXNonceSize+EAXTagSize {
		return nil, errors.New("encrypted data too short")
	}

	// Extract components (Python EAX format: enc_aes_key + nonce + tag + ciphertext)
	encryptedAESKey := data[:rsaKeySize]
	nonce := data[rsaKeySize : rsaKeySize+EAXNonceSize]
	tag := data[rsaKeySize+EAXNonceSize : rsaKeySize+EAXNonceSize+EAXTagSize]
	ciphertext := data[rsaKeySize+EAXNonceSize+EAXTagSize:]

	// Decrypt AES key with RSA using our PKCS#1 OAEP implementation
	aesKey, err := decoder.OAEPCipher.Decrypt(encryptedAESKey)
	if err != nil {
		return nil, fmt.Errorf("failed to decrypt AES key: %w", err)
	}

	// Decrypt ciphertext with AES-EAX
	plaintext, err := aesEAXDecrypt(aesKey, ciphertext, nonce, tag)
	if err != nil {
		return nil, fmt.Errorf("failed to decrypt with AES-EAX: %w", err)
	}

	return plaintext, nil
}

// aesEAXEncrypt performs AES-EAX encryption (100% compatible with Python's pycryptodome EAX)
func aesEAXEncrypt(key, plaintext []byte) (ciphertext, nonce, tag []byte, err error) {
	// Generate random nonce (16 bytes to match Python EAX default)
	nonce = make([]byte, EAXNonceSize)
	if _, err = rand.Read(nonce); err != nil {
		return nil, nil, nil, fmt.Errorf("failed to generate nonce: %w", err)
	}

	// Create AES cipher
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to create AES cipher: %w", err)
	}

	// EAX mode implementation to exactly match pycryptodome EAX
	// EAX uses OMAC (CMAC) with specific prefixes for different inputs

	// Step 1: Create OMAC tag for nonce with prefix 0 (type 0)
	omacNonce, err := eaxOMAC(block, 0, nonce)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to process nonce with OMAC: %w", err)
	}

	// Step 2: Create CTR mode using omacNonce as IV
	ctr := cipher.NewCTR(block, omacNonce[:aes.BlockSize])
	ciphertext = make([]byte, len(plaintext))
	ctr.XORKeyStream(ciphertext, plaintext)

	// Step 3: Create OMAC tag for header (empty in our case) with prefix 1 (type 1)
	omacHeader, err := eaxOMAC(block, 1, []byte{})
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to process header with OMAC: %w", err)
	}

	// Step 4: Create OMAC tag for ciphertext with prefix 2 (type 2)
	omacCiphertext, err := eaxOMAC(block, 2, ciphertext)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to process ciphertext with OMAC: %w", err)
	}

	// Step 5: XOR all three OMAC results to get final authentication tag
	// tag = OMAC(0||nonce) XOR OMAC(1||header) XOR OMAC(2||ciphertext)
	tag = make([]byte, aes.BlockSize)
	for i := range aes.BlockSize {
		tag[i] = omacNonce[i] ^ omacHeader[i] ^ omacCiphertext[i]
	}

	if len(tag) > EAXTagSize {
		tag = tag[:EAXTagSize]
	}

	return ciphertext, nonce, tag, nil
}

// aesEAXDecrypt performs AES-EAX decryption (100% compatible with Python's pycryptodome implementation)
func aesEAXDecrypt(key, ciphertext, nonce, tag []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("failed to create AES cipher: %w", err)
	}

	omacNonce, err := eaxOMAC(block, 0, nonce)
	if err != nil {
		return nil, fmt.Errorf("failed to process nonce with OMAC: %w", err)
	}

	omacHeader, err := eaxOMAC(block, 1, []byte{})
	if err != nil {
		return nil, fmt.Errorf("failed to process header with OMAC: %w", err)
	}

	omacCiphertext, err := eaxOMAC(block, 2, ciphertext)
	if err != nil {
		return nil, fmt.Errorf("failed to process ciphertext with OMAC: %w", err)
	}

	expectedTag := make([]byte, aes.BlockSize)
	for i := range aes.BlockSize {
		expectedTag[i] = omacNonce[i] ^ omacHeader[i] ^ omacCiphertext[i]
	}

	if len(expectedTag) > EAXTagSize {
		expectedTag = expectedTag[:EAXTagSize]
	}

	if !hmac.Equal(tag, expectedTag) {
		return nil, errors.New("authentication tag verification failed")
	}

	ctr := cipher.NewCTR(block, omacNonce[:aes.BlockSize])
	plaintext := make([]byte, len(ciphertext))
	ctr.XORKeyStream(plaintext, ciphertext)

	return plaintext, nil
}

// eaxOMAC implements OMAC for EAX mode with type prefix (100% compatible with pycryptodome)
func eaxOMAC(block cipher.Block, t byte, data []byte) ([]byte, error) {
	typeBlock := make([]byte, aes.BlockSize)
	typeBlock[aes.BlockSize-1] = t

	prefixedData := make([]byte, len(typeBlock)+len(data))
	copy(prefixedData, typeBlock)
	copy(prefixedData[len(typeBlock):], data)

	return cmac(block, prefixedData)
}

// cmac implements CMAC (OMAC1) algorithm
func cmac(block cipher.Block, data []byte) ([]byte, error) {
	blockSize := block.BlockSize()

	k1, k2 := generateSubkeys(block)

	if len(data) == 0 {
		data = make([]byte, blockSize)
	}

	numBlocks := (len(data) + blockSize - 1) / blockSize
	if len(data)%blockSize == 0 && len(data) != 0 {
		numBlocks = len(data) / blockSize
	}

	cbc := make([]byte, blockSize)
	for i := 0; i < numBlocks-1; i++ {
		start := i * blockSize
		end := start + blockSize
		currentBlock := data[start:end]

		for j := range blockSize {
			cbc[j] ^= currentBlock[j]
		}
		block.Encrypt(cbc, cbc)
	}

	lastBlockStart := (numBlocks - 1) * blockSize
	lastBlock := make([]byte, blockSize)

	if len(data)%blockSize == 0 && len(data) != 0 {
		copy(lastBlock, data[lastBlockStart:])
		for j := range blockSize {
			lastBlock[j] ^= k1[j]
		}
	} else {
		copy(lastBlock, data[lastBlockStart:])
		lastBlock[len(data)%blockSize] = 0x80
		for j := range blockSize {
			lastBlock[j] ^= k2[j]
		}
	}

	for j := range blockSize {
		cbc[j] ^= lastBlock[j]
	}
	block.Encrypt(cbc, cbc)

	return cbc, nil
}

// generateSubkeys generates K1 and K2 subkeys for CMAC
func generateSubkeys(block cipher.Block) ([]byte, []byte) {
	blockSize := block.BlockSize()

	L := make([]byte, blockSize)
	block.Encrypt(L, make([]byte, blockSize))

	k1 := make([]byte, blockSize)
	copy(k1, L)
	leftShift(k1)
	if L[0]&0x80 != 0 {
		k1[blockSize-1] ^= 0x87
	}

	k2 := make([]byte, blockSize)
	copy(k2, k1)
	leftShift(k2)
	if k1[0]&0x80 != 0 {
		k2[blockSize-1] ^= 0x87
	}

	return k1, k2
}

// leftShift performs left shift by 1 bit on byte array
func leftShift(data []byte) {
	carry := byte(0)
	for i := len(data) - 1; i >= 0; i-- {
		newCarry := data[i] >> 7
		data[i] = (data[i] << 1) | carry
		carry = newCarry
	}
}

// ParseRSAPublicKey parses a PEM-encoded RSA public key
func ParseRSAPublicKey(pemData string) (*rsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(pemData))
	if block == nil {
		return nil, errors.New("failed to decode PEM block")
	}

	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("failed to parse public key: %w", err)
	}

	rsaPub, ok := pub.(*rsa.PublicKey)
	if !ok {
		return nil, errors.New("not an RSA public key")
	}

	return rsaPub, nil
}

// ParseRSAPrivateKey parses a PEM-encoded RSA private key
func ParseRSAPrivateKey(pemData string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(pemData))
	if block == nil {
		return nil, errors.New("failed to decode PEM block")
	}

	priv, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		// Try PKCS8 format
		privInterface, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("failed to parse private key: %w", err)
		}

		rsaPriv, ok := privInterface.(*rsa.PrivateKey)
		if !ok {
			return nil, errors.New("not an RSA private key")
		}
		return rsaPriv, nil
	}

	return priv, nil
}

// GenerateKeyPair generates a new 2048-bit RSA key pair.
// Returns (privateKey, publicKeyPEM, error).
func GenerateKeyPair() (*rsa.PrivateKey, string, error) {
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, "", fmt.Errorf("failed to generate RSA key pair: %w", err)
	}

	publicKeyBytes, err := x509.MarshalPKIXPublicKey(&privateKey.PublicKey)
	if err != nil {
		return nil, "", fmt.Errorf("failed to marshal public key: %w", err)
	}

	publicKeyPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "PUBLIC KEY",
		Bytes: publicKeyBytes,
	})

	return privateKey, string(publicKeyPEM), nil
}

// ExportPrivateKeyPEM exports a private key to PEM format
func ExportPrivateKeyPEM(privateKey *rsa.PrivateKey) string {
	privateKeyBytes := x509.MarshalPKCS1PrivateKey(privateKey)
	privateKeyPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: privateKeyBytes,
	})
	return string(privateKeyPEM)
}

// ObfuscatedToken obfuscates a token for safe display in logs or UI.
// Keeps first 6 and last 2 characters, replaces middle with asterisks.
func ObfuscatedToken(token string) string {
	if token == "" {
		return token
	}
	if len(token) <= 8 {
		return strings.Repeat("*", 20)
	}
	return token[:6] + strings.Repeat("*", 12) + token[len(token)-2:]
}
