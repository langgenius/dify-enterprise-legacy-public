package apprunner

import (
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

const (
	modulePrefix  = "github.com/langgenius/dify-enterprise/"
	apprunnerRoot = modulePrefix + "pkg/apprunner"
)

// The runner shares appdeploy's contract packages, but it is a separate binary
// that reports to the control plane rather than being one. Reaching a database
// is the obvious breach; naming the control plane's own decision packages is the
// subtler one, because a runner that can read them can start deciding.
var forbiddenApprunnerPrefixes = []string{
	modulePrefix + "pkg/enterprise/",
	modulePrefix + "pkg/appdeploy/biz/",
	modulePrefix + "pkg/appdeploy/data/",
	modulePrefix + "pkg/appdeploy/k8s/",
	modulePrefix + "pkg/appdeploy/server/",
	modulePrefix + "pkg/appdeploy/service/",
	modulePrefix + "pkg/appdeploy/worker/",
	modulePrefix + "pkg/data/",
}

var apprunnerPackages = []string{
	apprunnerRoot,
	apprunnerRoot + "/worker",
	apprunnerRoot + "/server",
	apprunnerRoot + "/telemetry",
}

func TestApprunnerDoesNotDependOnTheControlPlane(t *testing.T) {
	pkgs, err := packages.Load(&packages.Config{
		Mode: packages.NeedName | packages.NeedImports | packages.NeedDeps,
	}, apprunnerPackages...)
	if err != nil {
		t.Fatalf("load pkg/apprunner: %v", err)
	}
	if packages.PrintErrors(pkgs) > 0 {
		t.Fatalf("pkg/apprunner has load errors")
	}
	if len(pkgs) == 0 {
		t.Fatalf("load pkg/apprunner returned no packages; the guard would pass vacuously")
	}

	seen := map[string]bool{}
	var walk func(p *packages.Package)
	walk = func(p *packages.Package) {
		for path, dep := range p.Imports {
			if seen[path] {
				continue
			}
			seen[path] = true
			for _, forbidden := range forbiddenApprunnerPrefixes {
				if strings.HasPrefix(path, forbidden) {
					t.Errorf("%s imports %s: pkg/apprunner may share appdeploy's contract packages but not the control plane itself", p.PkgPath, path)
					break
				}
			}
			walk(dep)
		}
	}
	for _, p := range pkgs {
		walk(p)
	}
}
