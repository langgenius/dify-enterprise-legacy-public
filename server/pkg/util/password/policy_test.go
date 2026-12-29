package password

import "testing"

func TestComputeMetricsAndValidate(t *testing.T) {
	p := Policy{
		MinLength:        8,
		RequireDigit:     true,
		RequireLower:     true,
		RequireUpper:     true,
		RequireSpecial:   true,
		ForbidRepeated:   true,
		ForbidSequential: true,
	}

	okPwd := "Aa1!bdfg"
	metrics := ComputeMetrics(okPwd)
	if metrics.Length != len([]rune(okPwd)) || !metrics.HasDigit || !metrics.HasLower || !metrics.HasUpper || !metrics.HasSpecial {
		t.Fatalf("unexpected metrics: %+v", metrics)
	}

	err := Validate(p, okPwd)
	if err != nil {
		t.Fatalf("expected password valid, got error: %v", err)
	}

	badPwd := "aaaa1111"
	err = Validate(p, badPwd)
	if err == nil {
		t.Fatalf("expected invalid password")
	}

	if MetricsMeetPolicy(metrics, p) != true {
		t.Fatalf("metrics should satisfy policy")
	}
}
