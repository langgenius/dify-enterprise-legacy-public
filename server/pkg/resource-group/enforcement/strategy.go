package enforcement

import (
	"context"
	"time"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
)

type AdmissionContext struct {
	Now          time.Time
	Marker       string
	GroupID      string
	MembershipID string
	AppID        string
}

type AdmissionResult struct {
	Admitted      bool
	Rollback      func()
	ReleaseOnDone func()
}

type LimitMechanism interface {
	Type() v1.LimitType
	Admit(ctx context.Context, req AdmissionContext, limit Limit) (AdmissionResult, error)
}

type ActionStrategy interface {
	Action() v1.LimitAction
	Apply(ctx context.Context, req AdmissionContext, mech LimitMechanism, limit Limit) Decision
}

type Decision struct {
	Allowed       bool
	Triggered     bool
	Rollback      func()
	ReleaseOnDone func()
	Err           error
}

type blockStrategy struct{}

func (blockStrategy) Action() v1.LimitAction { return v1.LimitAction_LIMIT_ACTION_BLOCK }

func (blockStrategy) Apply(ctx context.Context, req AdmissionContext, mech LimitMechanism, limit Limit) Decision {
	res, err := mech.Admit(ctx, req, limit)
	if err != nil {
		return Decision{Err: err}
	}
	if !res.Admitted {
		if res.Rollback != nil { // mechanisms may omit rollback on denial
			res.Rollback()
		}
		return Decision{Allowed: false, Triggered: true}
	}
	return Decision{Allowed: true, Rollback: res.Rollback, ReleaseOnDone: res.ReleaseOnDone}
}

type trackStrategy struct{}

func (trackStrategy) Action() v1.LimitAction { return v1.LimitAction_LIMIT_ACTION_TRACK }

func (trackStrategy) Apply(ctx context.Context, req AdmissionContext, mech LimitMechanism, limit Limit) Decision {
	res, err := mech.Admit(ctx, req, limit)
	if err != nil {
		return Decision{Err: err}
	}
	return Decision{
		Allowed:       true,
		Triggered:     !res.Admitted,
		Rollback:      res.Rollback,
		ReleaseOnDone: res.ReleaseOnDone,
	}
}

func DefaultStrategies() []ActionStrategy {
	return []ActionStrategy{blockStrategy{}, trackStrategy{}}
}
