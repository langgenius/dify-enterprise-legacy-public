package apprunnerroute

import (
	"testing"

	"github.com/google/uuid"
	"k8s.io/apimachinery/pkg/util/validation"
)

func TestBuildIsolatedAppRunnerName_DeterministicAndBounded(t *testing.T) {
	env := uuid.MustParse("12345678-aaaa-bbbb-cccc-111111111111")
	deployment := uuid.MustParse("87654321-dddd-eeee-ffff-222222222222")

	got := BuildIsolatedAppRunnerName(env, deployment)
	if got != BuildIsolatedAppRunnerName(env, deployment) {
		t.Fatalf("name is not deterministic")
	}
	if len(got) > 63 {
		t.Fatalf("name %q exceeds 63-char k8s label limit (%d)", got, len(got))
	}
	if errs := validation.IsDNS1123Label(got); len(errs) > 0 {
		t.Fatalf("name %q is not a valid RFC 1123 label: %v", got, errs)
	}
	const want = "apprunner-12345678-87654321-eca95a88"
	if got != want {
		t.Fatalf("name = %q, want %q", got, want)
	}
}

func TestBuildIsolatedAppRunnerName_NoCollisionAcrossInputs(t *testing.T) {
	seen := make(map[string]struct{})
	envs := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	deployments := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	for _, env := range envs {
		for _, deployment := range deployments {
			name := BuildIsolatedAppRunnerName(env, deployment)
			if _, dup := seen[name]; dup {
				t.Fatalf("collision on %q for env=%s deployment=%s", name, env, deployment)
			}
			seen[name] = struct{}{}
		}
	}

	envA := uuid.MustParse("aaaaaaaa-0000-0000-0000-000000000001")
	envB := uuid.MustParse("aaaaaaaa-0000-0000-0000-000000000002")
	deployment := uuid.New()
	if BuildIsolatedAppRunnerName(envA, deployment) == BuildIsolatedAppRunnerName(envB, deployment) {
		t.Fatalf("prefix-colliding environments produced the same name")
	}
}
