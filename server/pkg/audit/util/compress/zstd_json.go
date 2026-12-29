package compress

import (
	"bytes"
	"io"
	"sync"

	"github.com/klauspost/compress/zstd"
)

type ZstdCompressor struct {
	encoderPool sync.Pool
	decoderPool sync.Pool
}

func NewZstdCompressor() *ZstdCompressor {
	return &ZstdCompressor{
		encoderPool: sync.Pool{
			New: func() any {
				enc, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedBetterCompression))
				if err != nil {
					panic("failed to create zstd encoder: " + err.Error())
				}
				return enc
			},
		},
		decoderPool: sync.Pool{
			New: func() any {
				dec, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(0))
				if err != nil {
					panic("failed to create zstd decoder: " + err.Error())
				}
				return dec
			},
		},
	}
}

func (z *ZstdCompressor) getDecoder() *zstd.Decoder {
	return z.decoderPool.Get().(*zstd.Decoder)
}

func (z *ZstdCompressor) putDecoder(dec *zstd.Decoder) {
	// Do NOT call dec.Close() before putting back into pool
	z.decoderPool.Put(dec)
}

// Compress implements Compressor.
func (z *ZstdCompressor) Compress(data []byte) ([]byte, error) {
	enc := z.encoderPool.Get().(*zstd.Encoder)
	defer z.encoderPool.Put(enc)
	return enc.EncodeAll(data, make([]byte, 0, len(data))), nil
}

// Decompress implements Compressor.
func (z *ZstdCompressor) Decompress(data []byte) ([]byte, error) {
	dec := z.getDecoder()
	defer z.putDecoder(dec)
	return dec.DecodeAll(data, nil)
}

// DecompressToBuffer decompresses zstd-compressed data into the provided buffer.
func (z *ZstdCompressor) DecompressToBuffer(data []byte, buf *bytes.Buffer) error {
	r := bytes.NewReader(data)
	decoder := z.getDecoder()
	defer z.putDecoder(decoder)

	// Reuse the decoder with the new stream
	if err := decoder.Reset(r); err != nil {
		return err
	}

	_, err := io.Copy(buf, decoder)
	return err
}

func (z *ZstdCompressor) Close() error {
	// No resources to close for zstd
	return nil
}
