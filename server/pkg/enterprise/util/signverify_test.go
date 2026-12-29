package util

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestVerifyWithWASM(t *testing.T) {
	wasmPath := buildTestVerifierWASM(t)

	tests := []struct {
		name    string
		text    string
		sign    []byte
		wantErr error
	}{
		{
			name: "valid signature",
			text: "valid",
			sign: []byte("signature"),
		},
		{
			name:    "signature does not match text",
			text:    "changed",
			sign:    []byte("signature"),
			wantErr: ErrVerifyFailed,
		},
		{
			name:    "empty text",
			text:    "",
			sign:    []byte("signature"),
			wantErr: ErrVerifyInvalidInput,
		},
		{
			name:    "empty signature",
			text:    "valid",
			sign:    nil,
			wantErr: ErrVerifyInvalidInput,
		},
		{
			name:    "wasm reports internal failure",
			text:    "internal",
			sign:    []byte("signature"),
			wantErr: ErrVerifyInternalFailure,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Verify(wasmPath, tt.text, tt.sign)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Verify() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestVerifyMissingWASM(t *testing.T) {
	err := Verify(filepath.Join(t.TempDir(), "missing.wasm"), "valid", []byte("signature"))
	if err == nil {
		t.Fatal("Verify() error = nil, want error")
	}
}

func buildTestVerifierWASM(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	sourcePath := filepath.Join(dir, "main.go")
	wasmPath := filepath.Join(dir, "verifier.wasm")

	source := `package main

import "unsafe"

const (
	verifyOk              int32 = 0
	verifyInvalidInput    int32 = 1
	verifyFailed          int32 = 2
	verifyInternalFailure int32 = 3
)

var allocations = map[uintptr][]byte{}

func main() {}

//go:wasmexport verify_v2_alloc
func verifyV2Alloc(size uint32) unsafe.Pointer {
	if size == 0 {
		return nil
	}
	buf := make([]byte, size)
	ptr := unsafe.Pointer(&buf[0])
	allocations[uintptr(ptr)] = buf
	return ptr
}

//go:wasmexport verify_v2_free
func verifyV2Free(ptr unsafe.Pointer, size uint32) {
	delete(allocations, uintptr(ptr))
}

//go:wasmexport verify_v2
func verifyV2(textPtr unsafe.Pointer, textLen uint32, signPtr unsafe.Pointer, signLen uint32) int32 {
	if textPtr == nil || signPtr == nil || textLen == 0 || signLen == 0 {
		return verifyInvalidInput
	}
	text := string(unsafe.Slice((*byte)(textPtr), textLen))
	sign := string(unsafe.Slice((*byte)(signPtr), signLen))
	if text == "internal" {
		return verifyInternalFailure
	}
	if text == "valid" && sign == "signature" {
		return verifyOk
	}
	return verifyFailed
}
`
	if err := os.WriteFile(sourcePath, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(
		"go",
		"build",
		"-buildmode=c-shared",
		"-o",
		wasmPath,
		sourcePath,
	)
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0")

	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build test verifier wasm: %v\n%s", err, output)
	}

	return wasmPath
}
