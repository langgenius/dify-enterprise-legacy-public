package generator

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"

	config "github.com/langgenius/dify-enterprise/pkg/apis/generator/v1"
)

func TestCompressionRejectsMissingSource(t *testing.T) {
	dst := t.TempDir()
	archive, err := Compression(filepath.Join(t.TempDir(), "missing"), dst, "plugin.tar")
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Compression() error = %v, want os.ErrNotExist", err)
	}
	if archive != "" {
		t.Fatalf("failed compression returned archive %q", archive)
	}
	entries, err := os.ReadDir(dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed compression left %d artifacts", len(entries))
	}
}

func TestCompressionRemovesPartialArchiveOnEntryError(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "a-main.py"), []byte("print('ok')\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// Walk visits a-main.py first, then opening this entry fails after the
	// archive already contains data. No timing-dependent deletion is needed.
	if err := os.Symlink(filepath.Join(src, "missing"), filepath.Join(src, "z-missing")); err != nil {
		t.Fatal(err)
	}
	archive, err := Compression(src, dst, "plugin.tar")
	if !errors.Is(err, os.ErrNotExist) || archive != "" {
		t.Fatalf("Compression() = (%q, %v), want no archive and os.ErrNotExist", archive, err)
	}
	entries, err := os.ReadDir(dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed compression left %d artifacts", len(entries))
	}
}

func TestRunCleansWorkspaceOnInvalidPackage(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "archive")
	pkg := writePluginPackage(t, map[string]string{"main.py": "print('missing manifest')\n"})
	g := new(Generator)
	_, archive, err := g.Run(pkg, dst, true)
	if !errors.Is(err, os.ErrNotExist) || archive != "" {
		t.Fatalf("Run() archive = %q, error = %v, want no archive and os.ErrNotExist", archive, err)
	}
	entries, err := os.ReadDir(dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed build left %d artifacts", len(entries))
	}
}

func TestRunConcurrentBuildsPreserveArtifacts(t *testing.T) {
	g := NewGenerator(&config.Generator{
		Repo: "lambda",
		Python: &config.Python{Versions: map[string]*config.ImageAddr{
			"python3.12": {Lambda: "python:3.12"},
		}},
	})
	dst := filepath.Join(t.TempDir(), "archive")
	const builds = 12
	archives := make([]string, builds)
	buildErrors := make([]error, builds)
	wantFiles := make([]map[string]string, builds)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range builds {
		wantFiles[i] = map[string]string{
			"manifest.yaml":                 "name: plugin\nversion: 1.0.0\nmeta:\n  runner:\n    language: python\n    version: '3.12'\n",
			"main.py":                       fmt.Sprintf("print('build %d')\n", i),
			"requirements.txt":              fmt.Sprintf("dependency%d==1.0\n", i),
			fmt.Sprintf("provider%d.py", i): "provider implementation\n",
		}
		pkg := writePluginPackage(t, wantFiles[i])
		wg.Go(func() {
			<-start
			_, archives[i], buildErrors[i] = g.Run(pkg, dst, true)
		})
	}
	close(start)
	wg.Wait()
	seen := make(map[string]bool)
	for i, archive := range archives {
		if buildErrors[i] != nil {
			t.Fatalf("build %d: %v", i, buildErrors[i])
		}
		if seen[archive] {
			t.Fatalf("build %d overwrote another build's archive: %s", i, archive)
		}
		seen[archive] = true
		files := readBuildArchive(t, archive)
		for name, want := range wantFiles[i] {
			if got := files[name]; got != want {
				t.Errorf("build %d file %s = %q, want %q", i, name, got, want)
			}
		}
		for _, name := range []string{"Dockerfile", "entrypoint.sh", "comparepip.sh"} {
			if files[name] == "" {
				t.Errorf("build %d missing generated %s", i, name)
			}
		}
		if len(files) != 7 {
			t.Errorf("build %d has %d files, want 7", i, len(files))
		}
	}
	entries, err := os.ReadDir(dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != builds {
		t.Fatalf("destination contains %d entries, want only %d archives", len(entries), builds)
	}
}

func writePluginPackage(t *testing.T, files map[string]string) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "plugin.difypkg")
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	w := zip.NewWriter(f)
	for name, content := range files {
		entry, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(entry, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(w.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}
	return name
}

func readBuildArchive(t *testing.T, name string) map[string]string {
	t.Helper()
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	r := tar.NewReader(gz)
	files := make(map[string]string)
	for {
		header, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.FileInfo().IsDir() {
			continue
		}
		content, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		if _, exists := files[header.Name]; exists {
			t.Fatalf("duplicate archive entry %q", header.Name)
		}
		files[header.Name] = string(content)
	}
	// Consume the gzip trailer too, so checksum/truncation errors cannot hide
	// behind tar's end-of-archive marker.
	if _, err := io.Copy(io.Discard, gz); err != nil {
		t.Fatal(err)
	}
	return files
}
