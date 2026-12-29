package biz

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/pkg/errors"
	goredis "github.com/redis/go-redis/v9"

	berror "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/util/contextkeys"
	"github.com/langgenius/dify-enterprise/pkg/util/password"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

const (
	loginTestEmail    = "admin@example.com"
	loginTestPassword = "Right-pass1"
	loginTestIP       = "10.0.0.1"
	loginTestLimit    = 6
)

type loginTestRepo struct {
	UserRepo
	user    User
	findErr error
}

func (r *loginTestRepo) FindUserByEmail(_ context.Context, email string) (*User, error) {
	if r.findErr != nil {
		return nil, r.findErr
	}
	if email != r.user.Email {
		return nil, berror.ErrorUserEmailNotFound
	}
	user := r.user
	return &user, nil
}

func newLoginTestUsecase(t *testing.T) (*UserUsecase, *loginTestRepo) {
	t.Helper()
	salt := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef"))
	hash, err := password.HashPBKDF2(loginTestPassword, salt)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	repo := &loginTestRepo{user: User{ID: "1", Email: loginTestEmail, Salt: salt, Password: hash, PasswordStrengthCipher: "set"}}
	client := goredis.NewClient(&goredis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { _ = client.Close() })
	return &UserUsecase{
		repo:                              repo,
		logger:                            slog.New(slog.NewTextHandler(io.Discard, nil)),
		redis:                             redisutil.NewDifyRedis(client),
		failedEmailPasswordLoginRateLimit: loginTestLimit,
	}, repo
}

func attemptLogin(uc *UserUsecase, email, encodedPassword string) error {
	ctx := context.WithValue(context.Background(), contextkeys.ClientIPKey, loginTestIP)
	_, err := uc.Login(ctx, &LoginReq{Email: email, EncodedPassword: encodedPassword})
	return err
}

func encodeLoginPassword(plain string) string {
	return base64.StdEncoding.EncodeToString([]byte(plain))
}

func TestLogin_CountsEveryFailedAttempt(t *testing.T) {
	tests := []struct {
		name     string
		email    string
		password func(attempt int) string
	}{
		{"wrong password", loginTestEmail, func(i int) string { return encodeLoginPassword(fmt.Sprintf("wrong-%d", i)) }},
		{"password is not base64", loginTestEmail, func(i int) string { return fmt.Sprintf("%d", 10+i) }},
		{"empty password", loginTestEmail, func(int) string { return "" }},
		{"unknown email", "nobody@example.com", func(i int) string { return encodeLoginPassword(fmt.Sprintf("wrong-%d", i)) }},
		{"unknown email and password is not base64", "nobody@example.com", func(int) string { return "!" }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc, _ := newLoginTestUsecase(t)
			for i := range loginTestLimit {
				if err := attemptLogin(uc, tt.email, tt.password(i)); !errors.Is(err, berror.ErrorEmailOrPasswordIncorrect) {
					t.Fatalf("attempt %d: err = %v, want %v", i+1, err, berror.ErrorEmailOrPasswordIncorrect)
				}
			}
			if err := attemptLogin(uc, tt.email, encodeLoginPassword(loginTestPassword)); !errors.Is(err, berror.ErrorSysUserRateLimitExceeded) {
				t.Fatalf("attempt over limit: err = %v, want %v", err, berror.ErrorSysUserRateLimitExceeded)
			}
		})
	}
}

func TestLogin_ParallelAttemptsCannotExceedLimit(t *testing.T) {
	uc, _ := newLoginTestUsecase(t)
	const attempts = 50
	results := make(chan error, attempts)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range attempts {
		wg.Go(func() {
			<-start
			results <- attemptLogin(uc, loginTestEmail, encodeLoginPassword(fmt.Sprintf("wrong-%d", i)))
		})
	}
	close(start)
	wg.Wait()
	close(results)

	checked := 0
	for err := range results {
		if errors.Is(err, berror.ErrorEmailOrPasswordIncorrect) {
			checked++
		} else if !errors.Is(err, berror.ErrorSysUserRateLimitExceeded) {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if checked != loginTestLimit {
		t.Fatalf("passwords checked = %d, want %d", checked, loginTestLimit)
	}
}

func TestLogin_SuccessClearsFailedAttempts(t *testing.T) {
	uc, _ := newLoginTestUsecase(t)
	for round := range 2 {
		for i := range loginTestLimit - 1 {
			if err := attemptLogin(uc, loginTestEmail, encodeLoginPassword("wrong")); !errors.Is(err, berror.ErrorEmailOrPasswordIncorrect) {
				t.Fatalf("round %d attempt %d: err = %v", round, i+1, err)
			}
		}
		if err := attemptLogin(uc, loginTestEmail, encodeLoginPassword(loginTestPassword)); err != nil {
			t.Fatalf("round %d: correct password rejected: %v", round, err)
		}
	}
}

func TestLogin_InternalErrorsDoNotCount(t *testing.T) {
	uc, repo := newLoginTestUsecase(t)
	repo.findErr = berror.ErrorDatabase
	for i := range loginTestLimit * 2 {
		if err := attemptLogin(uc, loginTestEmail, encodeLoginPassword(loginTestPassword)); !errors.Is(err, berror.ErrorDatabase) {
			t.Fatalf("attempt %d: err = %v, want %v", i+1, err, berror.ErrorDatabase)
		}
	}
	repo.findErr = nil
	if err := attemptLogin(uc, loginTestEmail, encodeLoginPassword(loginTestPassword)); err != nil {
		t.Fatalf("login after outage: %v", err)
	}
}
