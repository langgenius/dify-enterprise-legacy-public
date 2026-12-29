package util

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

const (
	verifyOk              int32 = 0
	verifyInvalidInput    int32 = 1
	verifyFailed          int32 = 2
	verifyInternalFailure int32 = 3
)

var (
	ErrVerifyInvalidInput    = errors.New("license verification input is invalid")
	ErrVerifyFailed          = errors.New("license verification failed")
	ErrVerifyInternalFailure = errors.New("license verification internal failure")
)

func Verify(wasmPath, text string, sign []byte) error {
	if text == "" || len(sign) == 0 {
		return ErrVerifyInvalidInput
	}

	ctx := context.Background()
	wasmBytes, err := os.ReadFile(wasmPath)
	if err != nil {
		return err
	}

	rt := wazero.NewRuntime(ctx)
	defer rt.Close(ctx)

	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		return fmt.Errorf("instantiate wasi: %w", err)
	}

	mod, err := rt.InstantiateWithConfig(
		ctx,
		wasmBytes,
		wazero.NewModuleConfig().WithName("dify_verify"),
	)
	if err != nil {
		return fmt.Errorf("instantiate verification wasm: %w", err)
	}

	if initFn := mod.ExportedFunction("_initialize"); initFn != nil {
		if _, err := initFn.Call(ctx); err != nil {
			return fmt.Errorf("initialize verification wasm: %w", err)
		}
	}

	textPtr, err := writeWASMBytes(ctx, mod, []byte(text))
	if err != nil {
		return err
	}
	defer freeWASMBytes(ctx, mod, textPtr, uint32(len(text)))

	signPtr, err := writeWASMBytes(ctx, mod, sign)
	if err != nil {
		return err
	}
	defer freeWASMBytes(ctx, mod, signPtr, uint32(len(sign)))

	code, err := callExportI32(
		ctx,
		mod,
		"verify_v2",
		uint64(textPtr),
		uint64(len(text)),
		uint64(signPtr),
		uint64(len(sign)),
	)
	if err != nil {
		return err
	}

	return verifyCodeError(code)
}

func writeWASMBytes(ctx context.Context, mod api.Module, data []byte) (uint32, error) {
	if len(data) == 0 {
		return 0, ErrVerifyInvalidInput
	}

	results, err := callExport(ctx, mod, "verify_v2_alloc", uint64(len(data)))
	if err != nil {
		return 0, err
	}
	if len(results) != 1 {
		return 0, fmt.Errorf("verification wasm export %q returned %d results, want 1", "verify_v2_alloc", len(results))
	}
	ptr := uint32(results[0])
	if ptr == 0 {
		return 0, ErrVerifyInternalFailure
	}
	if ok := mod.Memory().Write(ptr, data); !ok {
		return 0, fmt.Errorf("write %d bytes to verification wasm memory at offset %d failed", len(data), ptr)
	}

	return ptr, nil
}

func freeWASMBytes(ctx context.Context, mod api.Module, ptr uint32, size uint32) {
	_, _ = callExport(ctx, mod, "verify_v2_free", uint64(ptr), uint64(size))
}

func callExportI32(ctx context.Context, mod api.Module, name string, args ...uint64) (int32, error) {
	results, err := callExport(ctx, mod, name, args...)
	if err != nil {
		return 0, err
	}
	if len(results) != 1 {
		return 0, fmt.Errorf("verification wasm export %q returned %d results, want 1", name, len(results))
	}

	return int32(uint32(results[0])), nil
}

func callExport(ctx context.Context, mod api.Module, name string, args ...uint64) ([]uint64, error) {
	fn := mod.ExportedFunction(name)
	if fn == nil {
		return nil, fmt.Errorf("verification wasm export %q is missing", name)
	}

	results, err := fn.Call(ctx, args...)
	if err != nil {
		return nil, fmt.Errorf("call verification wasm export %q: %w", name, err)
	}

	return results, nil
}

func verifyCodeError(code int32) error {
	switch code {
	case verifyOk:
		return nil
	case verifyInvalidInput:
		return ErrVerifyInvalidInput
	case verifyFailed:
		return ErrVerifyFailed
	case verifyInternalFailure:
		return ErrVerifyInternalFailure
	default:
		return fmt.Errorf("verification wasm returned unknown code %d", code)
	}
}
