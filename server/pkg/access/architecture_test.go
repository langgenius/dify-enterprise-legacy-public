package access

import (
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

// pkg/access is the neutral leaf both appdeploy and enterprise depend on; the
// appdeploy-must-not-reach-enterprise guard only checks direct imports, so a
// repo-internal import smuggled in here would leak transitively and unseen.
func TestAccessIsLeaf(t *testing.T) {
	pkgs, err := packages.Load(&packages.Config{
		Mode: packages.NeedName | packages.NeedImports,
	}, "github.com/langgenius/dify-enterprise/pkg/access")
	if err != nil {
		t.Fatalf("load access: %v", err)
	}
	if packages.PrintErrors(pkgs) > 0 {
		t.Fatal("access has load errors")
	}
	for _, p := range pkgs {
		for imp := range p.Imports {
			if strings.HasPrefix(imp, "github.com/langgenius/dify-enterprise/") {
				t.Errorf("access imports %s: keep pkg/access a zero-dependency leaf", imp)
			}
		}
	}
}
