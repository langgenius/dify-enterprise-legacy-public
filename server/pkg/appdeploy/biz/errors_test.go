package biz_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func TestIsolatedProvisionErrors(t *testing.T) {
	first := &biz.IsolatedProvisionError{
		DeploymentID: uuid.New(),
		Kind:         biz.IsolatedProvisionFailureInternal,
		Cause:        errors.New("first"),
	}
	second := &biz.IsolatedProvisionError{
		DeploymentID: uuid.New(),
		Kind:         biz.IsolatedProvisionFailureTargetInvalid,
		Cause:        errors.New("second"),
	}
	tests := map[string]struct {
		err  error
		want []*biz.IsolatedProvisionError
	}{
		"nil":            {err: nil},
		"plain error":    {err: errors.New("list failed")},
		"single":         {err: first, want: []*biz.IsolatedProvisionError{first}},
		"wrapped single": {err: fmt.Errorf("reconcile: %w", first), want: []*biz.IsolatedProvisionError{first}},
		"joined pair":    {err: errors.Join(first, second), want: []*biz.IsolatedProvisionError{first, second}},
		"joined with plain error between": {
			err:  errors.Join(first, errors.New("delete failed"), second),
			want: []*biz.IsolatedProvisionError{first, second},
		},
		"wrapped join": {
			err:  fmt.Errorf("reconcile: %w", errors.Join(first, second)),
			want: []*biz.IsolatedProvisionError{first, second},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			got := biz.IsolatedProvisionErrors(test.err)
			if len(got) != len(test.want) {
				t.Fatalf("got %d errors, want %d", len(got), len(test.want))
			}
			for i := range got {
				if got[i] != test.want[i] {
					t.Fatalf("errors[%d] = %v, want %v", i, got[i], test.want[i])
				}
			}
		})
	}
}
