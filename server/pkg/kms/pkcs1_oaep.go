package kms

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"math/big"
)

// PKCS1OAEPCipher represents a PKCS#1 OAEP cipher object.
// Compatible with Python's pycryptodome gmpy2_pkcs10aep_cipher implementation.
type PKCS1OAEPCipher struct {
	privateKey *rsa.PrivateKey
	publicKey  *rsa.PublicKey
	hashFunc   crypto.Hash
	label      []byte
	randFunc   io.Reader
}

// NewPKCS1OAEPCipher creates a new PKCS#1 OAEP cipher
// This is equivalent to the Python new() function
func NewPKCS1OAEPCipher(key any, hashAlgo crypto.Hash, label []byte, randFunc io.Reader) (*PKCS1OAEPCipher, error) {
	if randFunc == nil {
		randFunc = rand.Reader
	}

	if hashAlgo == 0 {
		hashAlgo = crypto.SHA1
	}

	cipher := &PKCS1OAEPCipher{
		hashFunc: hashAlgo,
		label:    make([]byte, len(label)),
		randFunc: randFunc,
	}
	copy(cipher.label, label)

	// Handle different key types
	switch k := key.(type) {
	case *rsa.PrivateKey:
		cipher.privateKey = k
		cipher.publicKey = &k.PublicKey
	case *rsa.PublicKey:
		cipher.publicKey = k
	default:
		return nil, errors.New("unsupported key type")
	}

	return cipher, nil
}

// CanEncrypt checks if encryption is possible
func (c *PKCS1OAEPCipher) CanEncrypt() bool {
	return c.publicKey != nil
}

// CanDecrypt checks if decryption is possible
func (c *PKCS1OAEPCipher) CanDecrypt() bool {
	return c.privateKey != nil
}

// Encrypt encrypts a message using PKCS#1 OAEP
// This implements the exact same logic as the Python gmpy2_pkcs10aep_cipher implementation
func (c *PKCS1OAEPCipher) Encrypt(message []byte) ([]byte, error) {
	if !c.CanEncrypt() {
		return nil, errors.New("cannot encrypt: no public key available")
	}

	// Implement the exact PKCS#1 OAEP algorithm as in Python gmpy2_pkcs10aep_cipher.py
	// to ensure 100% compatibility

	// Get key size and hash length
	modBits := c.publicKey.Size() * 8
	k := (modBits + 7) / 8 // Convert from bits to bytes (ceiling division)
	hLen := c.getHash().Size()
	mLen := len(message)

	// Step 1b - Check message length
	psLen := k - mLen - 2*hLen - 2
	if psLen < 0 {
		return nil, errors.New("plaintext is too long")
	}

	// Step 2a - Generate lHash (Python uses SHA1 explicitly for label hash)
	h := sha1.New()
	h.Write(c.label)
	lHash := h.Sum(nil)

	// Step 2b - Generate PS (padding string)
	ps := make([]byte, psLen)

	// Step 2c - Generate DB = lHash || PS || 0x01 || M
	db := make([]byte, 0, len(lHash)+len(ps)+1+len(message))
	db = append(db, lHash...)
	db = append(db, ps...)
	db = append(db, 0x01)
	db = append(db, message...)

	// Step 2d - Generate random seed
	seed := make([]byte, hLen)
	if _, err := io.ReadFull(c.randFunc, seed); err != nil {
		return nil, fmt.Errorf("failed to generate random seed: %w", err)
	}

	// Step 2e - Generate dbMask = MGF(seed, k - hLen - 1)
	dbMask, err := mgf1(seed, k-hLen-1, c.hashFunc)
	if err != nil {
		return nil, fmt.Errorf("failed to generate DB mask: %w", err)
	}

	// Step 2f - Generate maskedDB = DB XOR dbMask
	maskedDB := make([]byte, len(db))
	for i := 0; i < len(db); i++ {
		maskedDB[i] = db[i] ^ dbMask[i]
	}

	// Step 2g - Generate seedMask = MGF(maskedDB, hLen)
	seedMask, err := mgf1(maskedDB, hLen, c.hashFunc)
	if err != nil {
		return nil, fmt.Errorf("failed to generate seed mask: %w", err)
	}

	// Step 2h - Generate maskedSeed = seed XOR seedMask
	maskedSeed := make([]byte, hLen)
	for i := range hLen {
		maskedSeed[i] = seed[i] ^ seedMask[i]
	}

	// Step 2i - Generate EM = 0x00 || maskedSeed || maskedDB
	em := make([]byte, 0, 1+len(maskedSeed)+len(maskedDB))
	em = append(em, 0x00)
	em = append(em, maskedSeed...)
	em = append(em, maskedDB...)

	// Step 3a - Convert EM to integer (OS2IP)
	emInt := new(big.Int).SetBytes(em)

	// Step 3b - Apply RSA encryption: m = EM^e mod n
	e := big.NewInt(int64(c.publicKey.E))
	n := c.publicKey.N
	cInt := new(big.Int).Exp(emInt, e, n)

	// Step 3c - Convert result back to bytes (I2OSP)
	ciphertext := cInt.FillBytes(make([]byte, k))

	return ciphertext, nil
}

// Decrypt decrypts a message using PKCS#1 OAEP
// This implements the exact same logic as the Python gmpy2_pkcs10aep_cipher implementation
func (c *PKCS1OAEPCipher) Decrypt(ciphertext []byte) ([]byte, error) {
	if !c.CanDecrypt() {
		return nil, errors.New("cannot decrypt: no private key available")
	}

	// Implement the exact PKCS#1 OAEP algorithm as in Python gmpy2_pkcs10aep_cipher.py
	// to ensure 100% compatibility

	// Get key size and hash length
	modBits := c.privateKey.Size() * 8
	k := (modBits + 7) / 8 // Convert from bits to bytes (ceiling division)
	hLen := c.getHash().Size()

	// Step 1b and 1c - Check ciphertext length
	if len(ciphertext) != k || k < hLen+2 {
		return nil, errors.New("ciphertext with incorrect length")
	}

	// Step 2a - Convert ciphertext to integer (OS2IP)
	ctInt := new(big.Int).SetBytes(ciphertext)

	// Step 2b - Apply RSA decryption: m = C^d mod n
	d := c.privateKey.D
	n := c.privateKey.N
	mInt := new(big.Int).Exp(ctInt, d, n)

	// Complete step 2c - Convert result back to bytes (I2OSP)
	em := mInt.FillBytes(make([]byte, k))

	// Step 3a - Generate lHash (Python uses SHA1 explicitly for label hash)
	h := sha1.New()
	h.Write(c.label)
	lHash := h.Sum(nil)

	// Step 3b - Parse EM = Y || maskedSeed || maskedDB
	if len(em) < 1+hLen {
		return nil, errors.New("decryption error: EM too short")
	}

	y := em[0]
	maskedSeed := em[1 : 1+hLen]
	maskedDB := em[1+hLen:]

	// Step 3c - Generate seedMask = MGF(maskedDB, hLen)
	seedMask, err := mgf1(maskedDB, hLen, c.hashFunc)
	if err != nil {
		return nil, errors.New("decryption error: failed to generate seed mask")
	}

	// Step 3d - Generate seed = maskedSeed XOR seedMask
	seed := make([]byte, hLen)
	for i := range hLen {
		seed[i] = maskedSeed[i] ^ seedMask[i]
	}

	// Step 3e - Generate dbMask = MGF(seed, k - hLen - 1)
	dbMask, err := mgf1(seed, k-hLen-1, c.hashFunc)
	if err != nil {
		return nil, errors.New("decryption error: failed to generate DB mask")
	}

	// Step 3f - Generate DB = maskedDB XOR dbMask
	db := make([]byte, len(maskedDB))
	for i := range maskedDB {
		db[i] = maskedDB[i] ^ dbMask[i]
	}

	// Step 3g - Parse DB = lHash' || PS || 0x01 || M
	if len(db) < hLen {
		return nil, errors.New("decryption error: DB too short")
	}

	lHash1 := db[:hLen]

	// Find the 0x01 separator
	onePos := -1
	for i := hLen; i < len(db); i++ {
		if db[i] == 0x01 {
			onePos = i
			break
		} else if db[i] != 0x00 {
			return nil, errors.New("decryption error: invalid padding")
		}
	}

	if onePos == -1 {
		return nil, errors.New("decryption error: 0x01 separator not found")
	}

	// Verify Y, lHash, and padding - use constant time comparison to prevent timing attacks
	invalid := int(y) // Y must be 0

	// Compare hashes in constant time
	for i := range hLen {
		invalid |= int(lHash1[i] ^ lHash[i])
	}

	if invalid != 0 {
		return nil, errors.New("decryption error: hash or padding verification failed")
	}

	// Step 4 - Extract and return message
	if onePos+1 >= len(db) {
		return []byte{}, nil // Empty message
	}

	return db[onePos+1:], nil
}

// getHash returns the hash function for the specified crypto.Hash
func (c *PKCS1OAEPCipher) getHash() hash.Hash {
	switch c.hashFunc {
	case crypto.SHA1:
		return sha1.New()
	case crypto.SHA256:
		return sha256.New()
	default:
		return sha1.New()
	}
}

// mgf1 implements the MGF1 mask generation function
func mgf1(seed []byte, length int, hashFunc crypto.Hash) ([]byte, error) {
	h := newHashFunc(hashFunc)
	hLen := h.Size()

	if length < 0 {
		return nil, errors.New("negative length")
	}

	if length > (1<<32)*hLen {
		return nil, errors.New("length too large")
	}

	result := make([]byte, 0, length)
	counter := 0

	for len(result) < length {
		h.Reset()
		h.Write(seed)

		// Write counter as 4-byte big-endian
		counterBytes := []byte{
			byte(counter >> 24),
			byte(counter >> 16),
			byte(counter >> 8),
			byte(counter),
		}
		h.Write(counterBytes)

		hash := h.Sum(nil)
		result = append(result, hash...)
		counter++
	}

	return result[:length], nil
}

// newHashFunc returns a new hash.Hash for the specified crypto.Hash
func newHashFunc(h crypto.Hash) hash.Hash {
	switch h {
	case crypto.SHA1:
		return sha1.New()
	case crypto.SHA256:
		return sha256.New()
	default:
		return sha1.New()
	}
}

// newOAEPCipher creates a new PKCS#1 OAEP cipher with default settings (SHA1, no label).
func newOAEPCipher(key any) (*PKCS1OAEPCipher, error) {
	return NewPKCS1OAEPCipher(key, crypto.SHA1, nil, nil)
}
