package biz

import (
	"log/slog"

	"context"
	"encoding/json"
	"time"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/util/password"
)

// PasswordPolicyRepo defines persistence operations.
type PasswordPolicyRepo interface {
	Get(ctx context.Context) (*PasswordPolicy, error)
	Upsert(ctx context.Context, policy *PasswordPolicy) (*PasswordPolicy, error)
	GetEncryptionKey() []byte
}

// PasswordPolicy represents enterprise password strategy.
type PasswordPolicy struct {
	MinLength        int
	RequireDigit     bool
	RequireLowercase bool
	RequireUppercase bool
	RequireSpecial   bool
	ForbidRepeated   bool
	ForbidSequential bool
	ExpiryEnabled    bool
	ExpiryDays       int
	ReminderDays     int
	UpdatedBy        string
	UpdatedAt        time.Time
}

// DefaultPasswordPolicy returns baseline configuration matching legacy behaviour.
func DefaultPasswordPolicy() *PasswordPolicy {
	return &PasswordPolicy{
		MinLength:        9,
		RequireDigit:     true,
		RequireLowercase: true,
		RequireUppercase: false,
		RequireSpecial:   false,
		ForbidRepeated:   false,
		ForbidSequential: false,
		ExpiryEnabled:    false,
		ExpiryDays:       90,
		ReminderDays:     7,
	}
}

// ToPasswordUtilPolicy converts to util layer policy struct.
func (p *PasswordPolicy) ToPasswordUtilPolicy() password.Policy {
	return password.Policy{
		MinLength:        p.MinLength,
		RequireDigit:     p.RequireDigit,
		RequireLower:     p.RequireLowercase,
		RequireUpper:     p.RequireUppercase,
		RequireSpecial:   p.RequireSpecial,
		ForbidRepeated:   p.ForbidRepeated,
		ForbidSequential: p.ForbidSequential,
	}
}

// MarshalJSON marshals to storage schema.
func (p *PasswordPolicy) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		MinLength        int  `json:"min_length"`
		RequireDigit     bool `json:"require_digit"`
		RequireLowercase bool `json:"require_lowercase"`
		RequireUppercase bool `json:"require_uppercase"`
		RequireSpecial   bool `json:"require_special"`
		ForbidRepeated   bool `json:"forbid_repeated"`
		ForbidSequential bool `json:"forbid_sequential"`
		ExpiryEnabled    bool `json:"expiry_enabled"`
		ExpiryDays       int  `json:"expiry_days"`
		ReminderDays     int  `json:"reminder_days"`
	}{
		MinLength:        p.MinLength,
		RequireDigit:     p.RequireDigit,
		RequireLowercase: p.RequireLowercase,
		RequireUppercase: p.RequireUppercase,
		RequireSpecial:   p.RequireSpecial,
		ForbidRepeated:   p.ForbidRepeated,
		ForbidSequential: p.ForbidSequential,
		ExpiryEnabled:    p.ExpiryEnabled,
		ExpiryDays:       p.ExpiryDays,
		ReminderDays:     p.ReminderDays,
	})
}

// UnmarshalJSON implements custom parsing from storage.
func (p *PasswordPolicy) UnmarshalJSON(data []byte) error {
	aux := &struct {
		MinLength        int  `json:"min_length"`
		RequireDigit     bool `json:"require_digit"`
		RequireLowercase bool `json:"require_lowercase"`
		RequireUppercase bool `json:"require_uppercase"`
		RequireSpecial   bool `json:"require_special"`
		ForbidRepeated   bool `json:"forbid_repeated"`
		ForbidSequential bool `json:"forbid_sequential"`
		ExpiryEnabled    bool `json:"expiry_enabled"`
		ExpiryDays       int  `json:"expiry_days"`
		ReminderDays     int  `json:"reminder_days"`
	}{}
	if err := json.Unmarshal(data, aux); err != nil {
		return err
	}
	p.MinLength = aux.MinLength
	p.RequireDigit = aux.RequireDigit
	p.RequireLowercase = aux.RequireLowercase
	p.RequireUppercase = aux.RequireUppercase
	p.RequireSpecial = aux.RequireSpecial
	p.ForbidRepeated = aux.ForbidRepeated
	p.ForbidSequential = aux.ForbidSequential
	p.ExpiryEnabled = aux.ExpiryEnabled
	p.ExpiryDays = aux.ExpiryDays
	p.ReminderDays = aux.ReminderDays
	return nil
}

// PasswordPolicyUsecase coordinates business rules.
type PasswordPolicyUsecase struct {
	repo   PasswordPolicyRepo
	logger *slog.Logger
}

func NewPasswordPolicyUsecase(repo PasswordPolicyRepo, logger *slog.Logger) *PasswordPolicyUsecase {
	return &PasswordPolicyUsecase{
		repo:   repo,
		logger: logger,
	}
}

func (uc *PasswordPolicyUsecase) Current(ctx context.Context) (*PasswordPolicy, error) {
	return uc.repo.Get(ctx)
}

func (uc *PasswordPolicyUsecase) Update(ctx context.Context, policy *PasswordPolicy) (*PasswordPolicy, error) {
	current, err := uc.repo.Get(ctx)
	if err != nil {
		return nil, err
	}
	if err := uc.normalize(policy, current); err != nil {
		return nil, err
	}
	return uc.repo.Upsert(ctx, policy)
}

func (uc *PasswordPolicyUsecase) normalize(incoming, current *PasswordPolicy) error {
	defaults := DefaultPasswordPolicy()

	if incoming.MinLength < 8 {
		return errors.ErrorPasswordTooWeak
	}
	if incoming.ExpiryDays <= 0 {
		incoming.ExpiryDays = defaults.ExpiryDays
	}
	incoming.ReminderDays = defaults.ReminderDays

	if incoming.UpdatedAt.IsZero() {
		incoming.UpdatedAt = time.Now().UTC()
	}
	return nil
}

// GetPasswordStrength calculates password strength score (0-4) without user context.
// For context-aware checking, use GetPasswordStrengthWithContext.
func (uc *PasswordPolicyUsecase) GetPasswordStrength(pwd string) int {
	return password.GetStrengthScore(pwd, nil)
}

// GetPasswordStrengthWithContext calculates password strength score (0-4) with user context.
// This is more accurate as it can detect passwords based on user information.
func (uc *PasswordPolicyUsecase) GetPasswordStrengthWithContext(pwd, email, name string) v1.PasswordStrengthLevel {
	score := password.GetStrengthScore(pwd, &password.UserContext{
		Email: email,
		Name:  name,
	})
	switch score {
	case 0, 1:
		return v1.PasswordStrengthLevel_PASSWORD_STRENGTH_LEVEL_WEAK
	case 2, 3:
		return v1.PasswordStrengthLevel_PASSWORD_STRENGTH_LEVEL_MEDIUM
	case 4:
		return v1.PasswordStrengthLevel_PASSWORD_STRENGTH_LEVEL_STRONG
	default:
		return v1.PasswordStrengthLevel_PASSWORD_STRENGTH_LEVEL_WEAK
	}
}
