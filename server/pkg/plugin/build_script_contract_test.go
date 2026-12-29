package plugin

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
)

const buildScriptPath = "../../../docs/plugin-external-build/build.sh"

// Runs the customer-facing build.sh in --dry-run mode against a fixture package
// and asserts it derives the exact image reference the connector expects.
// The manifest uses a quoted name and CRLF line endings on purpose: legal YAML
// the platform parser accepts must not change the derived reference.
func TestBuildScriptDerivationMatchesGo(t *testing.T) {
	for _, bin := range []string{"bash", "unzip"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s not available", bin)
		}
	}

	const (
		name     = "aws"
		version  = "0.0.1"
		checksum = "9f2f2c397f9ce07eb4dfd226ba24a1e4f4b3f0f6b56b6f7a5b6c7d8e9fa0b1c2"
		prefix   = "registry.example.com/dify-plugins"
	)

	dir := t.TempDir()
	pkgName := fmt.Sprintf("langgenius@%s@%s@%s.difypkg", name, version, checksum)
	pkgPath := filepath.Join(dir, pkgName)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	mf, err := zw.Create("manifest.yaml")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(mf, "name: \"%s\"\r\nversion: %s\r\n", name, version)
	rq, err := zw.Create("requirements.txt")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(rq, "requests")
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pkgPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	// stub docker (preflight check only in dry-run) and the dify CLI,
	// which only has to emit the checksum somewhere in its output
	stub := filepath.Join(dir, "bin")
	if err := os.MkdirAll(stub, 0o755); err != nil {
		t.Fatal(err)
	}
	writeStub := func(name, body string) {
		if err := os.WriteFile(filepath.Join(stub, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeStub("docker", "#!/bin/sh\nexit 0\n")
	writeStub("dify", fmt.Sprintf("#!/bin/sh\necho \"INFO plugin checksum: %s\"\n", checksum))

	cmd := exec.Command("bash", buildScriptPath,
		"--pkg", pkgPath,
		"--prefix", prefix,
		"--base-image", "base:1",
		"--dry-run")
	cmd.Env = append(os.Environ(), "PATH="+stub+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build.sh --dry-run failed: %v\n%s", err, out)
	}

	m := regexp.MustCompile(`IMAGE: (\S+)`).FindSubmatch(out)
	if m == nil {
		t.Fatalf("no IMAGE line in build.sh output:\n%s", out)
	}
	got := string(m[1])

	plg, err := ParseName(pkgName)
	if err != nil {
		t.Fatalf("ParseName: %v", err)
	}
	want := prefix + "/" + plg.ImageNameWithTag()
	if got != want {
		t.Errorf("build.sh derived %q, connector expects %q", got, want)
	}
}
