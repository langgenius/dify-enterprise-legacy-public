package biz

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

const runnerJoinTokenPrefix = "dify_runner_join.v1"

type RunnerJoinToken struct {
	Token  string
	Digest string
}

func NewRunnerJoinToken(runnerID uuid.UUID) (RunnerJoinToken, error) {
	if runnerID == uuid.Nil {
		return RunnerJoinToken{}, ErrInvalidArgument
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return RunnerJoinToken{}, fmt.Errorf("generate app-runner join token: %w", err)
	}
	token := runnerJoinTokenPrefix + "." + runnerID.String() + "." + base64.RawURLEncoding.EncodeToString(secret)
	return RunnerJoinToken{Token: token, Digest: RunnerJoinTokenDigest(token)}, nil
}

func RunnerIDFromJoinToken(token string) (uuid.UUID, error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 4 || parts[0]+"."+parts[1] != runnerJoinTokenPrefix {
		return uuid.Nil, ErrInvalidRunnerJoinToken
	}
	runnerID, err := uuid.Parse(parts[2])
	if err != nil || runnerID == uuid.Nil {
		return uuid.Nil, ErrInvalidRunnerJoinToken
	}
	secret, err := base64.RawURLEncoding.DecodeString(parts[3])
	if err != nil || len(secret) != 32 {
		return uuid.Nil, ErrInvalidRunnerJoinToken
	}
	return runnerID, nil
}

func RunnerJoinTokenDigest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func VerifyRunnerJoinToken(token, digest string) bool {
	if _, err := RunnerIDFromJoinToken(token); err != nil {
		return false
	}
	const digestPrefix = "sha256:"
	if !strings.HasPrefix(digest, digestPrefix) {
		return false
	}
	want, err := hex.DecodeString(strings.TrimPrefix(digest, digestPrefix))
	if err != nil || len(want) != sha256.Size {
		return false
	}
	got := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(got[:], want) == 1
}

type RunnerJoinTokenUsecase struct {
	runners RunnerRepo
}

func NewRunnerJoinTokenUsecase(runners RunnerRepo) *RunnerJoinTokenUsecase {
	return &RunnerJoinTokenUsecase{runners: runners}
}

func (uc *RunnerJoinTokenUsecase) GenerateJoinToken(runnerID uuid.UUID) (RunnerJoinToken, error) {
	return NewRunnerJoinToken(runnerID)
}

func (uc *RunnerJoinTokenUsecase) StoreJoinTokenDigest(ctx context.Context, runnerID uuid.UUID, digest string) error {
	if runnerID == uuid.Nil {
		return ErrInvalidArgument
	}
	if _, err := uc.runners.Get(ctx, runnerID); err != nil {
		return err
	}
	return uc.runners.RotateJoinTokenDigest(ctx, runnerID, digest)
}

func (uc *RunnerJoinTokenUsecase) IssueJoinToken(ctx context.Context, runnerID uuid.UUID) (string, error) {
	issued, err := uc.GenerateJoinToken(runnerID)
	if err != nil {
		return "", err
	}
	if err := uc.StoreJoinTokenDigest(ctx, runnerID, issued.Digest); err != nil {
		return "", err
	}
	return issued.Token, nil
}

func (uc *RunnerJoinTokenUsecase) VerifyJoinToken(ctx context.Context, runnerID uuid.UUID, token string) error {
	tokenRunnerID, err := RunnerIDFromJoinToken(token)
	if err != nil || tokenRunnerID != runnerID {
		return ErrInvalidRunnerJoinToken
	}
	_, err = uc.authenticate(ctx, token)
	return err
}

// AuthenticateRunner resolves the runner a join token was issued to. Unlike
// VerifyJoinToken it reports an unknown runner as an invalid token, so that
// callers serving the runner-facing edge cannot probe which runners exist.
func (uc *RunnerJoinTokenUsecase) AuthenticateRunner(ctx context.Context, token string) (*Runner, error) {
	runner, err := uc.authenticate(ctx, token)
	if err != nil {
		if errors.Is(err, ErrRunnerNotFound) {
			return nil, ErrInvalidRunnerJoinToken
		}
		return nil, err
	}
	return runner, nil
}

func (uc *RunnerJoinTokenUsecase) authenticate(ctx context.Context, token string) (*Runner, error) {
	runnerID, err := RunnerIDFromJoinToken(token)
	if err != nil {
		return nil, ErrInvalidRunnerJoinToken
	}
	runner, err := uc.runners.Get(ctx, runnerID)
	if err != nil {
		return nil, err
	}
	if !VerifyRunnerJoinToken(token, runner.JoinTokenDigest) {
		return nil, ErrInvalidRunnerJoinToken
	}
	return runner, nil
}
