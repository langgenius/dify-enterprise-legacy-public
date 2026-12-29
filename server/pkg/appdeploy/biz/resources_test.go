package biz_test

import (
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

// The dashboard mirrors these two formulas so it can show a floor while the
// operator is still moving the CPU stepper. This table is the contract both
// sides are tested against; changing a number here is a product decision.
func TestRunnerMemoryGoldenValues(t *testing.T) {
	cases := []struct {
		cpu            appdeploy.MilliCPU
		wantMin        int64
		wantDefaultMax int64
	}{
		{500, 448, 640},
		{1000, 512, 768},
		{2000, 640, 1024},
		{4000, 896, 1536},
		{8000, 1408, 2560},
	}
	for _, tc := range cases {
		if got := biz.MinMemoryMiB(tc.cpu); got != tc.wantMin {
			t.Errorf("MinMemoryMiB(%v) = %d, want %d", tc.cpu, got, tc.wantMin)
		}
		if got := biz.DashboardRunnerMemory(tc.cpu, nil).EffectiveMax; got != tc.wantDefaultMax {
			t.Errorf("DashboardRunnerMemory(%v).EffectiveMax = %d, want %d", tc.cpu, got, tc.wantDefaultMax)
		}
	}
}

// A ceiling stored before a CPU raise can sit below the floor the new CPU
// implies; the container still has to start, so the request wins.
func TestResolveRunnerMemoryHoldsLimitAtOrAboveRequest(t *testing.T) {
	stale := int64(512)
	request, limit := biz.ResolveRunnerMemory(4000, &stale, 0)
	if request != 896 || limit != 896 {
		t.Fatalf("resolved = (%d, %d), want (896, 896)", request, limit)
	}
}

func TestValidMaxMemoryMiB(t *testing.T) {
	floor := biz.MinMemoryMiB(2000)
	below := floor - 1
	if biz.ValidMaxMemoryMiB(2000, &below) {
		t.Errorf("ValidMaxMemoryMiB(2, %d) = true, want false (floor is %d)", below, floor)
	}
	if !biz.ValidMaxMemoryMiB(2000, &floor) {
		t.Errorf("ValidMaxMemoryMiB(2, %d) = false, want true", floor)
	}
	if !biz.ValidMaxMemoryMiB(2000, nil) {
		t.Error("ValidMaxMemoryMiB(2, nil) = false, want true (nil means the derived default)")
	}
}

// A pool an operator filled exactly must not read as overdrawn. Every value
// here is reachable from the dashboard, whose CPU step is 0.1.
func TestShareFitsAtTheBoundary(t *testing.T) {
	for a := 1; a <= 60; a++ {
		for b := 1; b <= 60; b++ {
			occupied, want := appdeploy.MilliCPU(a*100), appdeploy.MilliCPU(b*100)
			pool := appdeploy.MilliCPU((a + b) * 100)
			if !biz.ShareFits(pool, occupied, want) {
				t.Errorf("ShareFits(%v, %v, %v) = false, want true: the pool is filled exactly", pool, occupied, want)
			}
			if biz.ShareFits(pool, occupied, want+100) {
				t.Errorf("ShareFits(%v, %v, %v) = true, want false: the pool is overdrawn", pool, occupied, want+100)
			}
		}
	}
}

// A share below the floor still holds its place in the pool and still demands
// the full floor of memory, so it buys nothing and serves nobody.
func TestMilliCPUValid(t *testing.T) {
	for _, cpu := range []appdeploy.MilliCPU{100, 500, 1000, 64_000} {
		if !cpu.Valid() {
			t.Errorf("MilliCPU(%v).Valid() = false, want true", cpu)
		}
	}
	for _, cpu := range []appdeploy.MilliCPU{0, -1, 99} {
		if cpu.Valid() {
			t.Errorf("MilliCPU(%v).Valid() = true, want false", cpu)
		}
	}
}

func TestShareFitsRejectsOverflowAndInvalidTotals(t *testing.T) {
	if biz.ShareFits(appdeploy.MilliCPU(^uint64(0)>>1), appdeploy.MilliCPU(^uint64(0)>>1), 1) {
		t.Fatal("ShareFits accepted a sum that exceeds the pool")
	}
	if biz.ShareFits(1000, 1001, 0) {
		t.Fatal("ShareFits accepted an already overdrawn pool")
	}
}
