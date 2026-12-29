package oss

import (
	"crypto/sha256"
	"encoding/base64"
	"hash/crc32"
)

func checksumCrc32(data []byte) string {
	h := crc32.New(crc32.MakeTable(crc32.IEEE))
	h.Write(data)
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func checksumSha256(data []byte) string {
	h := sha256.New()
	h.Write(data)
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}
