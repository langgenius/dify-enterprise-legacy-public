package oss

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestChecksumCrc32(t *testing.T) {
	data := []byte("hello world")
	checksum := checksumCrc32(data)
	assert.Equal(t, "DUoRhQ==", checksum)
}
