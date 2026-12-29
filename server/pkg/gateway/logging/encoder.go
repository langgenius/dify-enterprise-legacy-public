package logging

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
	"go.uber.org/zap/buffer"
	"go.uber.org/zap/zapcore"
)

func init() {
	caddy.RegisterModule(SchemaEncoder{})
}

// SchemaEncoder encodes log entries according to the target JSON schema
type SchemaEncoder struct {
	zapcore.Encoder `json:"-"`
	Service         string `json:"service,omitempty"`
}

// CaddyModule returns the Caddy module information
func (SchemaEncoder) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "caddy.logging.encoders.schema",
		New: func() caddy.Module { return new(SchemaEncoder) },
	}
}

func encodeDuration(d time.Duration, enc zapcore.PrimitiveArrayEncoder) {
	enc.AppendInt64(d.Milliseconds())
}

func encodeTime(t time.Time, enc zapcore.PrimitiveArrayEncoder) {
	enc.AppendString(t.Format(time.RFC3339))
}

func encodeLevel(l zapcore.Level, enc zapcore.PrimitiveArrayEncoder) {
	enc.AppendString(levelToSeverity(l))
}

// Provision sets up the encoder
func (e *SchemaEncoder) Provision(ctx caddy.Context) error {
	if e.Service == "" {
		e.Service = "gateway"
	}

	// Read LOG_FORMAT environment variable
	logFormat := strings.ToLower(os.Getenv("LOG_FORMAT"))
	commonConfig := zapcore.EncoderConfig{
		EncodeDuration: encodeDuration,
		TimeKey:        "ts",
		EncodeTime:     encodeTime,
		LevelKey:       "severity",
		EncodeLevel:    encodeLevel,
		MessageKey:     "message",
	}
	switch logFormat {
	case "text":
		e.Encoder = &schemaEncoderCore{
			service: e.Service,
			// Console Encoder may also contain json fields.
			delegate: zapcore.NewConsoleEncoder(commonConfig),
		}
	case "json":
		e.Encoder = &schemaEncoderCore{
			service:  e.Service,
			delegate: zapcore.NewJSONEncoder(commonConfig),
		}
	default:
		return fmt.Errorf("invalid log format: %s", logFormat)
	}
	return nil
}

func (e *SchemaEncoder) Cleanup() error {
	if e.Encoder != nil {
		e.Encoder = nil
	}
	return nil
}

// UnmarshalCaddyfile sets up the encoder from Caddyfile
func (e *SchemaEncoder) UnmarshalCaddyfile(d *caddyfile.Dispenser) error {
	for d.Next() {
		for d.NextBlock(0) {
			switch d.Val() {
			case "service":
				if !d.NextArg() {
					return d.ArgErr()
				}
				e.Service = d.Val()
			}
		}
	}
	return nil
}

// schemaEncoderCore implements the actual encoding logic
type schemaEncoderCore struct {
	service  string
	delegate zapcore.Encoder
}

// Clone creates a copy of the encoder
func (e *schemaEncoderCore) Clone() zapcore.Encoder {
	clone := &schemaEncoderCore{
		service:  e.service,
		delegate: e.delegate.Clone(),
	}
	return clone
}

// EncodeEntry encodes a log entry according to the configured format
func (e *schemaEncoderCore) EncodeEntry(entry zapcore.Entry, fields []zapcore.Field) (*buffer.Buffer, error) {
	e.delegate.AddString("service", e.service)
	for _, field := range fields {
		field.AddTo(e)
	}
	return e.delegate.EncodeEntry(entry, make([]zapcore.Field, 0))
}

// AddArray implements ObjectEncoder
func (e *schemaEncoderCore) AddArray(key string, arr zapcore.ArrayMarshaler) error {
	return e.delegate.AddArray(key, arr)
}

// AddObject implements ObjectEncoder
func (e *schemaEncoderCore) AddObject(key string, obj zapcore.ObjectMarshaler) error {
	return e.delegate.AddObject(key, obj)
}

// AddBinary implements ObjectEncoder
func (e *schemaEncoderCore) AddBinary(key string, val []byte) {
	e.delegate.AddBinary(key, val)
}

// AddByteString implements ObjectEncoder
func (e *schemaEncoderCore) AddByteString(key string, val []byte) {
	e.delegate.AddByteString(key, val)
}

// AddBool implements ObjectEncoder
func (e *schemaEncoderCore) AddBool(key string, val bool) {
	e.delegate.AddBool(key, val)
}

// AddComplex128 implements ObjectEncoder
func (e *schemaEncoderCore) AddComplex128(key string, val complex128) {
	e.delegate.AddComplex128(key, val)
}

// AddComplex64 implements ObjectEncoder
func (e *schemaEncoderCore) AddComplex64(key string, val complex64) {
	e.delegate.AddComplex64(key, val)
}

// AddDuration implements ObjectEncoder
func (e *schemaEncoderCore) AddDuration(key string, val time.Duration) {
	if key == "duration" {
		key = "latency_ms"
	}
	e.delegate.AddDuration(key, val)
}

// AddFloat64 implements ObjectEncoder
func (e *schemaEncoderCore) AddFloat64(key string, val float64) {
	e.delegate.AddFloat64(key, val)
}

// AddFloat32 implements ObjectEncoder
func (e *schemaEncoderCore) AddFloat32(key string, val float32) {
	e.delegate.AddFloat32(key, val)
}

// AddInt implements ObjectEncoder
func (e *schemaEncoderCore) AddInt(key string, val int) {
	e.delegate.AddInt(key, val)
}

// AddInt64 implements ObjectEncoder
func (e *schemaEncoderCore) AddInt64(key string, val int64) {
	e.delegate.AddInt64(key, val)
}

// AddInt32 implements ObjectEncoder
func (e *schemaEncoderCore) AddInt32(key string, val int32) {
	e.delegate.AddInt32(key, val)
}

// AddInt16 implements ObjectEncoder
func (e *schemaEncoderCore) AddInt16(key string, val int16) {
	e.delegate.AddInt16(key, val)
}

// AddInt8 implements ObjectEncoder
func (e *schemaEncoderCore) AddInt8(key string, val int8) {
	e.delegate.AddInt8(key, val)
}

// AddString implements ObjectEncoder
func (e *schemaEncoderCore) AddString(key, val string) {
	e.delegate.AddString(key, val)
}

// AddTime implements ObjectEncoder
func (e *schemaEncoderCore) AddTime(key string, val time.Time) {
	e.delegate.AddTime(key, val)
}

// AddUint implements ObjectEncoder
func (e *schemaEncoderCore) AddUint(key string, val uint) {
	e.delegate.AddUint(key, val)
}

// AddUint64 implements ObjectEncoder
func (e *schemaEncoderCore) AddUint64(key string, val uint64) {
	e.delegate.AddUint64(key, val)
}

// AddUint32 implements ObjectEncoder
func (e *schemaEncoderCore) AddUint32(key string, val uint32) {
	e.delegate.AddUint32(key, val)
}

// AddUint16 implements ObjectEncoder
func (e *schemaEncoderCore) AddUint16(key string, val uint16) {
	e.delegate.AddUint16(key, val)
}

// AddUint8 implements ObjectEncoder
func (e *schemaEncoderCore) AddUint8(key string, val uint8) {
	e.delegate.AddUint8(key, val)
}

// AddUintptr implements ObjectEncoder
func (e *schemaEncoderCore) AddUintptr(key string, val uintptr) {
	e.delegate.AddUintptr(key, val)
}

// AddReflected implements ObjectEncoder
func (e *schemaEncoderCore) AddReflected(key string, val any) error {
	return e.delegate.AddReflected(key, val)
}

// OpenNamespace implements ObjectEncoder
func (e *schemaEncoderCore) OpenNamespace(key string) {
	e.delegate.OpenNamespace(key)
}

// levelToSeverity converts zap level to schema severity string
func levelToSeverity(level zapcore.Level) string {
	switch level {
	case zapcore.DebugLevel:
		return "DEBUG"
	case zapcore.InfoLevel:
		return "INFO"
	case zapcore.WarnLevel:
		return "WARN"
	case zapcore.ErrorLevel:
		return "ERROR"
	case zapcore.DPanicLevel, zapcore.PanicLevel, zapcore.FatalLevel:
		return "FATAL"
	default:
		return "INFO"
	}
}

var (
	_ caddy.Module          = (*SchemaEncoder)(nil)
	_ caddy.Provisioner     = (*SchemaEncoder)(nil)
	_ caddyfile.Unmarshaler = (*SchemaEncoder)(nil)
	_ zapcore.Encoder       = (*schemaEncoderCore)(nil)
)
