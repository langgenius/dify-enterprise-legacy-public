package random

import (
	"crypto/rand"
	"encoding/base64"
	"math/big"
)

func Random(min int, max int) int {
	res, _ := rand.Int(rand.Reader, big.NewInt(int64(max-min+1)))
	return min + int(res.Int64())
}

func RandomRange(ranges []struct {
	Min int
	Max int
}) int {
	var total int
	for _, r := range ranges {
		total += r.Max - r.Min + 1
	}
	res, _ := rand.Int(rand.Reader, big.NewInt(int64(total)))
	var count int
	for _, r := range ranges {
		count += r.Max - r.Min + 1
		if int(res.Int64()) < count {
			return Random(r.Min, r.Max)
		}
	}
	return 0
}

func RandomString(len int) string {
	var result = make([]byte, len)
	for i := range len {
		result[i] = byte(RandomRange([]struct {
			Min int
			Max int
		}{
			{48, 57},  // 0-9
			{97, 122}, // a-z
		}))
	}
	return string(result)
}

func RandomBytes(len int) []byte {
	var result = make([]byte, len)
	for i := range len {
		result[i] = byte(Random(0, 255))
	}
	return result
}

func RandomURLSafe(len int) (string, error) {
	b := make([]byte, len)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
