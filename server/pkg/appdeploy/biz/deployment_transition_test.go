package biz

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestDeploymentControlStateTransitions(t *testing.T) {
	servingID := uuid.New()
	candidateID := uuid.New()
	replacedID := uuid.New()

	tests := []struct {
		name       string
		state      DeploymentControlState
		transition func(DeploymentControlState) (DeploymentTransition, error)
		want       DeploymentControlState
	}{
		{
			name: "admit initial candidate",
			state: DeploymentControlState{
				Admission:  AdmissionStateOpen,
				Generation: 0,
			},
			transition: func(state DeploymentControlState) (DeploymentTransition, error) {
				return state.AdmitCandidate(candidateID)
			},
			want: DeploymentControlState{
				CandidateRevisionID: &candidateID,
				Admission:           AdmissionStateOpen,
				Generation:          1,
			},
		},
		{
			name: "admit replacement candidate",
			state: DeploymentControlState{
				ServingRevisionID: &servingID,
				Admission:         AdmissionStateOpen,
				Generation:        7,
			},
			transition: func(state DeploymentControlState) (DeploymentTransition, error) {
				return state.AdmitCandidate(candidateID)
			},
			want: DeploymentControlState{
				ServingRevisionID:   &servingID,
				CandidateRevisionID: &candidateID,
				Admission:           AdmissionStateOpen,
				Generation:          8,
			},
		},
		{
			name: "close admission",
			state: DeploymentControlState{
				ServingRevisionID:   &servingID,
				CandidateRevisionID: &candidateID,
				Admission:           AdmissionStateOpen,
				Generation:          7,
			},
			transition: DeploymentControlState.CloseAdmission,
			want: DeploymentControlState{
				ServingRevisionID:   &servingID,
				CandidateRevisionID: &candidateID,
				Admission:           AdmissionStateClosed,
				Generation:          7,
			},
		},
		{
			name: "clear candidate revision",
			state: DeploymentControlState{
				ServingRevisionID:   &servingID,
				CandidateRevisionID: &candidateID,
				Admission:           AdmissionStateOpen,
				Generation:          7,
			},
			transition: DeploymentControlState.ClearCandidate,
			want: DeploymentControlState{
				ServingRevisionID: &servingID,
				Admission:         AdmissionStateOpen,
				Generation:        8,
			},
		},
		{
			name: "abort closed candidate revision",
			state: DeploymentControlState{
				ServingRevisionID:   &servingID,
				CandidateRevisionID: &candidateID,
				Admission:           AdmissionStateClosed,
				Generation:          7,
			},
			transition: DeploymentControlState.AbortClosedCandidate,
			want: DeploymentControlState{
				ServingRevisionID: &servingID,
				Admission:         AdmissionStateOpen,
				Generation:        8,
			},
		},
		{
			name: "force undeploy idle deployment",
			state: DeploymentControlState{
				ServingRevisionID: &servingID,
				Admission:         AdmissionStateOpen,
				Generation:        7,
			},
			transition: func(state DeploymentControlState) (DeploymentTransition, error) {
				return state.ForceUndeploy(candidateID)
			},
			want: DeploymentControlState{
				ServingRevisionID:   &servingID,
				CandidateRevisionID: &candidateID,
				Admission:           AdmissionStateClosed,
				Generation:          8,
			},
		},
		{
			name: "force undeploy replaces open candidate",
			state: DeploymentControlState{
				ServingRevisionID:   &servingID,
				CandidateRevisionID: &replacedID,
				Admission:           AdmissionStateOpen,
				Generation:          7,
			},
			transition: func(state DeploymentControlState) (DeploymentTransition, error) {
				return state.ForceUndeploy(candidateID)
			},
			want: DeploymentControlState{
				ServingRevisionID:   &servingID,
				CandidateRevisionID: &candidateID,
				Admission:           AdmissionStateClosed,
				Generation:          8,
			},
		},
		{
			name: "force undeploy replaces closed candidate",
			state: DeploymentControlState{
				ServingRevisionID:   &servingID,
				CandidateRevisionID: &replacedID,
				Admission:           AdmissionStateClosed,
				Generation:          7,
			},
			transition: func(state DeploymentControlState) (DeploymentTransition, error) {
				return state.ForceUndeploy(candidateID)
			},
			want: DeploymentControlState{
				ServingRevisionID:   &servingID,
				CandidateRevisionID: &candidateID,
				Admission:           AdmissionStateClosed,
				Generation:          8,
			},
		},
		{
			name: "commit initial revision",
			state: DeploymentControlState{
				CandidateRevisionID: &candidateID,
				Admission:           AdmissionStateClosed,
				Generation:          1,
			},
			transition: DeploymentControlState.CommitCandidate,
			want: DeploymentControlState{
				ServingRevisionID: &candidateID,
				Admission:         AdmissionStateOpen,
				Generation:        2,
			},
		},
		{
			name: "commit replacement revision",
			state: DeploymentControlState{
				ServingRevisionID:   &servingID,
				CandidateRevisionID: &candidateID,
				Admission:           AdmissionStateClosed,
				Generation:          7,
			},
			transition: DeploymentControlState.CommitCandidate,
			want: DeploymentControlState{
				ServingRevisionID: &candidateID,
				Admission:         AdmissionStateOpen,
				Generation:        8,
			},
		},
		{
			name: "commit undeploy",
			state: DeploymentControlState{
				ServingRevisionID:   &servingID,
				CandidateRevisionID: &candidateID,
				Admission:           AdmissionStateClosed,
				Generation:          7,
			},
			transition: DeploymentControlState.CommitUndeploy,
			want: DeploymentControlState{
				Admission:  AdmissionStateOpen,
				Generation: 8,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transition, err := tt.transition(tt.state)
			require.NoError(t, err)

			from, to, err := transition.States()
			require.NoError(t, err)
			require.True(t, from.Equal(tt.state))
			require.True(t, to.Equal(tt.want))
		})
	}
}

func TestDeploymentControlStateRejectsInvalidTransitions(t *testing.T) {
	servingID := uuid.New()
	candidateID := uuid.New()
	zeroID := uuid.Nil

	openWithCandidate := DeploymentControlState{
		ServingRevisionID:   &servingID,
		CandidateRevisionID: &candidateID,
		Admission:           AdmissionStateOpen,
		Generation:          4,
	}
	closedWithCandidate := openWithCandidate
	closedWithCandidate.Admission = AdmissionStateClosed
	openWithoutCandidate := openWithCandidate
	openWithoutCandidate.CandidateRevisionID = nil
	closedWithoutCandidate := openWithoutCandidate
	closedWithoutCandidate.Admission = AdmissionStateClosed

	tests := []struct {
		name       string
		transition func() (DeploymentTransition, error)
	}{
		{"negative generation", func() (DeploymentTransition, error) {
			state := openWithoutCandidate
			state.Generation = -1
			return state.AdmitCandidate(candidateID)
		}},
		{"unknown admission", func() (DeploymentTransition, error) {
			state := openWithoutCandidate
			state.Admission = AdmissionState("UNKNOWN")
			return state.AdmitCandidate(candidateID)
		}},
		{"zero serving revision", func() (DeploymentTransition, error) {
			state := openWithoutCandidate
			state.ServingRevisionID = &zeroID
			return state.AdmitCandidate(candidateID)
		}},
		{"zero candidate revision", func() (DeploymentTransition, error) {
			state := openWithCandidate
			state.CandidateRevisionID = &zeroID
			return state.CloseAdmission()
		}},
		{"same revision in both roles", func() (DeploymentTransition, error) {
			state := openWithCandidate
			state.CandidateRevisionID = state.ServingRevisionID
			return state.CloseAdmission()
		}},
		{"admit zero revision", func() (DeploymentTransition, error) {
			return openWithoutCandidate.AdmitCandidate(uuid.Nil)
		}},
		{"admit while closed", func() (DeploymentTransition, error) {
			return closedWithoutCandidate.AdmitCandidate(candidateID)
		}},
		{"admit over existing candidate", func() (DeploymentTransition, error) {
			return openWithCandidate.AdmitCandidate(uuid.New())
		}},
		{"admit serving revision", func() (DeploymentTransition, error) {
			return openWithoutCandidate.AdmitCandidate(servingID)
		}},
		{"close already closed", closedWithCandidate.CloseAdmission},
		{"close without candidate", openWithoutCandidate.CloseAdmission},
		{"clear while closed", closedWithCandidate.ClearCandidate},
		{"clear without candidate", openWithoutCandidate.ClearCandidate},
		{"abort while open", openWithCandidate.AbortClosedCandidate},
		{"abort without candidate", closedWithoutCandidate.AbortClosedCandidate},
		{"force undeploy without serving", func() (DeploymentTransition, error) {
			state := openWithoutCandidate
			state.ServingRevisionID = nil
			return state.ForceUndeploy(uuid.New())
		}},
		{"force undeploy zero revision", func() (DeploymentTransition, error) {
			return openWithoutCandidate.ForceUndeploy(uuid.Nil)
		}},
		{"force undeploy serving revision", func() (DeploymentTransition, error) {
			return openWithoutCandidate.ForceUndeploy(servingID)
		}},
		{"commit while open", openWithCandidate.CommitCandidate},
		{"commit without candidate", closedWithoutCandidate.CommitCandidate},
		{"undeploy while open", openWithCandidate.CommitUndeploy},
		{"undeploy without serving", func() (DeploymentTransition, error) {
			state := closedWithCandidate
			state.ServingRevisionID = nil
			return state.CommitUndeploy()
		}},
		{"undeploy without candidate", closedWithoutCandidate.CommitUndeploy},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.transition()
			require.ErrorIs(t, err, ErrDeploymentConflict)
		})
	}
}

// Phase and validate must read the same state as illegal, or a snapshot no
// classifier can act on would still build transitions.
func TestDeploymentControlStateRejectsClosedWithoutCandidate(t *testing.T) {
	state := DeploymentControlState{Admission: AdmissionStateClosed, Generation: 4}

	require.ErrorIs(t, state.validate(), ErrDeploymentConflict)
	require.Equal(t, ControlPhaseInvalid, state.Phase())
}

func TestDeploymentTransitionIsImmutable(t *testing.T) {
	servingID := uuid.New()
	candidateID := uuid.New()
	state := DeploymentControlState{
		ServingRevisionID: &servingID,
		Admission:         AdmissionStateOpen,
		Generation:        5,
	}

	transition, err := state.AdmitCandidate(candidateID)
	require.NoError(t, err)

	servingID = uuid.New()
	state.Generation = 99
	from, to, err := transition.States()
	require.NoError(t, err)
	require.EqualValues(t, 5, from.Generation)
	require.NotEqual(t, servingID, *from.ServingRevisionID)
	require.Equal(t, candidateID, *to.CandidateRevisionID)

	*from.ServingRevisionID = uuid.New()
	*to.CandidateRevisionID = uuid.New()
	fromAgain, toAgain, err := transition.States()
	require.NoError(t, err)
	require.NotEqual(t, *from.ServingRevisionID, *fromAgain.ServingRevisionID)
	require.Equal(t, candidateID, *toAgain.CandidateRevisionID)
}

func TestInvalidDeploymentTransitionCannotBeRead(t *testing.T) {
	var transition DeploymentTransition

	_, _, err := transition.States()
	require.ErrorIs(t, err, ErrInvalidArgument)
}

func TestAdmitCandidateCmdRejectsInvalidTransition(t *testing.T) {
	cmd := AdmitCandidateCmd{
		DeploymentID:               uuid.New(),
		ExpectedEnvironmentVersion: 1,
	}

	_, _, err := cmd.Validate()
	require.ErrorIs(t, err, ErrInvalidArgument)

	candidateID := uuid.New()
	transition, err := (DeploymentControlState{
		CandidateRevisionID: &candidateID,
		Admission:           AdmissionStateOpen,
	}).ClearCandidate()
	require.NoError(t, err)
	cmd.Transition = transition
	_, _, err = cmd.Validate()
	require.ErrorIs(t, err, ErrInvalidArgument)
}

func TestDeploymentControlStatePhase(t *testing.T) {
	servingID := uuid.New()
	candidateID := uuid.New()

	tests := []struct {
		name  string
		state DeploymentControlState
		want  ControlPhase
	}{
		{
			name:  "idle",
			state: DeploymentControlState{Admission: AdmissionStateOpen, Generation: 3},
			want:  ControlPhaseIdle,
		},
		{
			name: "candidate open",
			state: DeploymentControlState{
				ServingRevisionID:   &servingID,
				CandidateRevisionID: &candidateID,
				Admission:           AdmissionStateOpen,
				Generation:          5,
			},
			want: ControlPhaseCandidateOpen,
		},
		{
			name: "candidate closed",
			state: DeploymentControlState{
				CandidateRevisionID: &candidateID,
				Admission:           AdmissionStateClosed,
				Generation:          5,
			},
			want: ControlPhaseCandidateClosed,
		},
		{
			name:  "closed without candidate",
			state: DeploymentControlState{Admission: AdmissionStateClosed, Generation: 4},
			want:  ControlPhaseInvalid,
		},
		{
			name: "overlapping roles",
			state: DeploymentControlState{
				ServingRevisionID:   &servingID,
				CandidateRevisionID: &servingID,
				Admission:           AdmissionStateOpen,
				Generation:          2,
			},
			want: ControlPhaseInvalid,
		},
		{
			name:  "negative generation",
			state: DeploymentControlState{Admission: AdmissionStateOpen, Generation: -1},
			want:  ControlPhaseInvalid,
		},
		{
			name:  "unknown admission",
			state: DeploymentControlState{Admission: AdmissionState("draining"), Generation: 1},
			want:  ControlPhaseInvalid,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			require.Equal(t, test.want, test.state.Phase())
		})
	}
}

func TestDeploymentTransitionsAcrossControlPhaseGrid(t *testing.T) {
	servingID := uuid.New()
	candidateID := uuid.New()
	incomingID := uuid.New()

	states := []struct {
		name  string
		phase ControlPhase
		state DeploymentControlState
	}{
		{
			name:  "idle",
			phase: ControlPhaseIdle,
			state: DeploymentControlState{ServingRevisionID: &servingID, Admission: AdmissionStateOpen, Generation: 4},
		},
		{
			name:  "candidate open",
			phase: ControlPhaseCandidateOpen,
			state: DeploymentControlState{
				ServingRevisionID:   &servingID,
				CandidateRevisionID: &candidateID,
				Admission:           AdmissionStateOpen,
				Generation:          5,
			},
		},
		{
			name:  "candidate closed",
			phase: ControlPhaseCandidateClosed,
			state: DeploymentControlState{
				ServingRevisionID:   &servingID,
				CandidateRevisionID: &candidateID,
				Admission:           AdmissionStateClosed,
				Generation:          5,
			},
		},
		{
			name:  "invalid closed without candidate",
			phase: ControlPhaseInvalid,
			state: DeploymentControlState{Admission: AdmissionStateClosed, Generation: 4},
		},
		{
			name:  "invalid overlapping roles",
			phase: ControlPhaseInvalid,
			state: DeploymentControlState{
				ServingRevisionID:   &servingID,
				CandidateRevisionID: &servingID,
				Admission:           AdmissionStateOpen,
				Generation:          5,
			},
		},
	}
	transitions := []struct {
		name    string
		apply   func(DeploymentControlState) (DeploymentTransition, error)
		allowed map[string]bool
	}{
		{
			name: "admit candidate",
			apply: func(state DeploymentControlState) (DeploymentTransition, error) {
				return state.AdmitCandidate(incomingID)
			},
			allowed: map[string]bool{"idle": true},
		},
		{
			name:    "close admission",
			apply:   DeploymentControlState.CloseAdmission,
			allowed: map[string]bool{"candidate open": true},
		},
		{
			name:    "clear candidate",
			apply:   DeploymentControlState.ClearCandidate,
			allowed: map[string]bool{"candidate open": true},
		},
		{
			name:    "abort closed candidate",
			apply:   DeploymentControlState.AbortClosedCandidate,
			allowed: map[string]bool{"candidate closed": true},
		},
		{
			name:    "commit candidate",
			apply:   DeploymentControlState.CommitCandidate,
			allowed: map[string]bool{"candidate closed": true},
		},
		{
			name:    "commit undeploy",
			apply:   DeploymentControlState.CommitUndeploy,
			allowed: map[string]bool{"candidate closed": true},
		},
	}
	for _, state := range states {
		t.Run(state.name, func(t *testing.T) {
			require.Equal(t, state.phase, state.state.Phase())
			for _, transition := range transitions {
				t.Run(transition.name, func(t *testing.T) {
					got, err := transition.apply(state.state)
					if !transition.allowed[state.name] {
						require.ErrorIs(t, err, ErrDeploymentConflict)
						return
					}
					require.NoError(t, err)
					from, _, err := got.States()
					require.NoError(t, err)
					require.True(t, from.Equal(state.state))
				})
			}
		})
	}
}
