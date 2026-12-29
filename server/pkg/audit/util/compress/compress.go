package compress

import "bytes"

type Compressor interface {
	Compress(data []byte) ([]byte, error)
	Decompress(data []byte) ([]byte, error)
	DecompressToBuffer(data []byte, buf *bytes.Buffer) error
	Close() error
}
