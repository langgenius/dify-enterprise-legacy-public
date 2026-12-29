package appdeploy

import (
	"errors"
	"time"
)

const (
	MaxWorkflowExecutionTime            = 24 * time.Hour
	DefaultWorkflowMaxExecutionSteps    = 500
	AssignmentReconcileMaxAge           = time.Minute
	RuntimeCancelGrace                  = 5 * time.Second
	RuntimeRetirementFinalizeTimeout    = 40 * time.Second
	RuntimeRetirementForcePruneInterval = 2*AssignmentReconcileMaxAge + RuntimeRetirementFinalizeTimeout
)

type RuntimePolicy struct {
	WorkflowMaxExecutionTime  time.Duration
	WorkflowMaxExecutionSteps int64
}

func (p RuntimePolicy) Validate() error {
	if p.WorkflowMaxExecutionTime.Milliseconds() < 1 || p.WorkflowMaxExecutionTime > MaxWorkflowExecutionTime {
		return errors.New("workflow max execution time must be between one millisecond and 24 hours")
	}
	if p.WorkflowMaxExecutionSteps < 1 {
		return errors.New("workflow max execution steps must be at least one")
	}
	return nil
}

func ValidateAssignmentReconcileInterval(interval time.Duration) error {
	if interval <= 0 || interval > AssignmentReconcileMaxAge {
		return errors.New("assignment reconcile interval must be greater than zero and at most one minute")
	}
	return nil
}

// SSRFProxy is the forward proxy a runner sends every request whose URL it did
// not choose through. A runner without one refuses those requests outright.
type SSRFProxy struct {
	AllURL   string
	HTTPURL  string
	HTTPSURL string
}

// Configured reports whether the proxy can route a request: one url covering
// every scheme, or one for each of http and https.
func (p SSRFProxy) Configured() bool {
	return p.AllURL != "" || (p.HTTPURL != "" && p.HTTPSURL != "")
}
