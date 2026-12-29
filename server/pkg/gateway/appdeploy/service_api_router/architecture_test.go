package service_api_router_test

import (
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

const (
	modulePrefix  = "github.com/langgenius/dify-enterprise/"
	gatewayBinary = modulePrefix + "cmd/gateway"
)

// The gateway talks to enterprise over HTTP; anything that reaches a database
// from inside the Caddy binary is a layering mistake, not a shortcut.
var forbiddenGatewayPrefixes = []string{
	modulePrefix + "pkg/enterprise/",
	modulePrefix + "pkg/appdeploy/biz",
	modulePrefix + "pkg/appdeploy/data",
	modulePrefix + "pkg/data",
}

// The app-deploy data plane forwards on a decision Enterprise already took. It
// must not be able to name an environment or deployment status at all: a router
// that can read the control-plane model is a router that can start deciding
// again.
var appDeployGatewayPackages = []string{
	modulePrefix + "pkg/gateway/appdeploy/service_api_router",
	modulePrefix + "pkg/gateway/appdeploy/webapp_router",
	modulePrefix + "pkg/gateway/appdeploy/runtimeproxy",
	modulePrefix + "pkg/gateway/appdeploy/taskroute",
}

const controlPlaneModel = modulePrefix + "pkg/appdeploy"

// TestGatewayDoesNotLinkEnterpriseMonolith ensures the service API router does
// not pull the persistence stack into the Caddy gateway binary.
func TestGatewayDoesNotLinkEnterpriseMonolith(t *testing.T) {
	walkDependencies(t, gatewayBinary, func(path string) {
		for _, forbidden := range forbiddenGatewayPrefixes {
			if strings.HasPrefix(path, forbidden) {
				t.Errorf("%s transitively imports %s: the gateway must not link the enterprise monolith", gatewayBinary, path)
			}
		}
	})
}

// go-jose/v3 has no fix for CVE-2026-116587. Ensure it cannot return to the
// gateway's production imports through Caddy's Smallstep dependencies.
func TestGatewayDoesNotLinkGoJoseV3(t *testing.T) {
	walkDependencies(t, gatewayBinary, func(path string) {
		if path == "github.com/go-jose/go-jose/v3" || strings.HasPrefix(path, "github.com/go-jose/go-jose/v3/") {
			t.Errorf("%s transitively imports vulnerable %s", gatewayBinary, path)
		}
	})
}

func TestAppDeployRoutersDoNotReadTheControlPlaneModel(t *testing.T) {
	for _, pkg := range appDeployGatewayPackages {
		t.Run(pkg, func(t *testing.T) {
			walkDependencies(t, pkg, func(path string) {
				if path == controlPlaneModel {
					t.Errorf("%s transitively imports %s: availability is decided where the cache is filled", pkg, path)
				}
			})
		})
	}
}

func walkDependencies(t *testing.T, root string, check func(path string)) {
	t.Helper()
	pkgs, err := packages.Load(&packages.Config{
		Mode: packages.NeedName | packages.NeedImports | packages.NeedDeps,
	}, root)
	if err != nil {
		t.Fatalf("load %s: %v", root, err)
	}
	if packages.PrintErrors(pkgs) > 0 {
		t.Fatalf("%s has load errors", root)
	}
	if len(pkgs) == 0 {
		t.Fatalf("load %s returned no packages; the guard would pass vacuously", root)
	}

	seen := map[string]bool{}
	var walk func(p *packages.Package)
	walk = func(p *packages.Package) {
		for path, dep := range p.Imports {
			if seen[path] {
				continue
			}
			seen[path] = true
			check(path)
			walk(dep)
		}
	}
	for _, p := range pkgs {
		walk(p)
	}
}
