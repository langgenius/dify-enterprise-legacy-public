package generator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const buildScriptPath = "../../../docs/plugin-external-build/build.sh"

// heredocBlock returns the body of the quoted heredoc <<'tag' ... tag in script.
func heredocBlock(t *testing.T, script, tag string) string {
	t.Helper()
	lines := strings.Split(script, "\n")
	start := -1
	for i, l := range lines {
		if strings.Contains(l, "<<'"+tag+"'") {
			start = i + 1
			break
		}
	}
	if start < 0 {
		t.Fatalf("heredoc <<'%s' not found in build.sh", tag)
	}
	for j := start; j < len(lines); j++ {
		if lines[j] == tag {
			return strings.Join(lines[start:j], "\n") + "\n"
		}
	}
	t.Fatalf("heredoc %s not terminated in build.sh", tag)
	return ""
}

func readBuildScript(t *testing.T) string {
	t.Helper()
	script, err := os.ReadFile(filepath.Join(buildScriptPath))
	if err != nil {
		t.Fatalf("read build.sh: %v", err)
	}
	return string(script)
}

// The Dockerfile the script emits is deliberately not identical to the
// generator's: kaniko runs RUN as root and ignores the base image's USER, while
// docker and podman honour it, so build.sh raises privileges for the build steps
// and restores the runtime user. Pinning the embedded heredocs byte-for-byte
// would assert an equality that no longer holds. The entrypoint below has no
// such divergence — it is embedded verbatim.
func TestBuildScriptEntrypointPin(t *testing.T) {
	got := heredocBlock(t, readBuildScript(t), "EMBED_ENTRYPOINT")
	if got != entrypoint {
		t.Errorf("build.sh EMBED_ENTRYPOINT drifted from embedded pkg/generator/entrypoint.sh")
	}
}
