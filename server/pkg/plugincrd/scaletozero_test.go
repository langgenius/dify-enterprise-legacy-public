package plugincrd

import (
	"reflect"
	"testing"
	"time"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
)

func TestParseScaleToZeroPolicy(t *testing.T) {
	cases := []struct {
		name        string
		annotations map[string]string
		wantEnabled bool
		wantIdle    int
	}{
		{"nil annotations", nil, false, DefaultScaleToZeroIdleSeconds},
		{"empty", map[string]string{}, false, DefaultScaleToZeroIdleSeconds},
		{"enabled default idle", map[string]string{AnnoKeyScaleToZeroEnabled: "true"}, true, DefaultScaleToZeroIdleSeconds},
		{"enabled custom idle", map[string]string{
			AnnoKeyScaleToZeroEnabled:     "true",
			AnnoKeyScaleToZeroIdleSeconds: "120",
		}, true, 120},
		{"not true value", map[string]string{AnnoKeyScaleToZeroEnabled: "1"}, false, DefaultScaleToZeroIdleSeconds},
		{"bad idle falls back", map[string]string{
			AnnoKeyScaleToZeroEnabled:     "true",
			AnnoKeyScaleToZeroIdleSeconds: "abc",
		}, true, DefaultScaleToZeroIdleSeconds},
		{"non-positive idle ignored", map[string]string{
			AnnoKeyScaleToZeroEnabled:     "true",
			AnnoKeyScaleToZeroIdleSeconds: "0",
		}, true, DefaultScaleToZeroIdleSeconds},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := ParseScaleToZeroPolicy(tc.annotations)
			if p.Enabled != tc.wantEnabled {
				t.Errorf("Enabled = %v, want %v", p.Enabled, tc.wantEnabled)
			}
			if p.IdleSeconds != tc.wantIdle {
				t.Errorf("IdleSeconds = %d, want %d", p.IdleSeconds, tc.wantIdle)
			}
			if got := p.IdleTimeout(); got != time.Duration(tc.wantIdle)*time.Second {
				t.Errorf("IdleTimeout = %v, want %v", got, time.Duration(tc.wantIdle)*time.Second)
			}
		})
	}
}

func TestWakeReplicas(t *testing.T) {
	cases := []struct {
		name        string
		annotations map[string]string
		want        int
	}{
		{"nil", nil, DefaultWakeReplicas},
		{"absent", map[string]string{}, DefaultWakeReplicas},
		{"snapshot 3", map[string]string{AnnoKeyScaleToZeroWakeReplicas: "3"}, 3},
		{"bad value", map[string]string{AnnoKeyScaleToZeroWakeReplicas: "x"}, DefaultWakeReplicas},
		{"zero ignored", map[string]string{AnnoKeyScaleToZeroWakeReplicas: "0"}, DefaultWakeReplicas},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := WakeReplicas(tc.annotations); got != tc.want {
				t.Errorf("WakeReplicas = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestApplyScaleToZeroDefault(t *testing.T) {
	cases := []struct {
		name    string
		enabled bool
		idle    int
		want    map[string]string
	}{
		{"disabled", false, 120, nil},
		{"enabled default idle", true, 0, map[string]string{AnnoKeyScaleToZeroEnabled: "true"}},
		{"negative idle skips", true, -1, nil},
		{"enabled custom idle", true, 120, map[string]string{
			AnnoKeyScaleToZeroEnabled:     "true",
			AnnoKeyScaleToZeroIdleSeconds: "120",
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dst := &plugincrdv1.DifyPlugin{}
			ApplyScaleToZeroDefault(dst, tc.enabled, tc.idle)
			if !reflect.DeepEqual(dst.Annotations, tc.want) {
				t.Errorf("Annotations = %v, want %v", dst.Annotations, tc.want)
			}
		})
	}
}

func TestActivityLeaseName(t *testing.T) {
	if got := ActivityLeaseName("openai--2"); got != "scale-to-zero-openai--2" {
		t.Errorf("ActivityLeaseName = %q", got)
	}
}
