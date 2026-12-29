package service

import (
	"context"

	"google.golang.org/protobuf/types/known/emptypb"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

var _ v1.EnterprisePasswordPolicyServer = (*PasswordPolicyService)(nil)

type PasswordPolicyService struct {
	v1.UnimplementedEnterprisePasswordPolicyServer
	uc  *biz.PasswordPolicyUsecase
	uuc *biz.UserUsecase
}

func NewPasswordPolicyService(uc *biz.PasswordPolicyUsecase, uuc *biz.UserUsecase) *PasswordPolicyService {
	return &PasswordPolicyService{uc: uc, uuc: uuc}
}

func (s *PasswordPolicyService) GetPasswordPolicy(ctx context.Context, _ *emptypb.Empty) (*v1.PasswordPolicyConfig, error) {
	policy, err := s.uc.Current(ctx)
	if err != nil {
		return nil, err
	}
	return toPasswordPolicyConfig(policy), nil
}

func (s *PasswordPolicyService) UpdatePasswordPolicy(ctx context.Context, req *v1.PasswordPolicyConfig) (*v1.PasswordPolicyConfig, error) {
	defaultPolicy := biz.DefaultPasswordPolicy()
	policy := &biz.PasswordPolicy{
		MinLength:        int(req.GetMinLength()),
		RequireDigit:     req.GetRequireDigit(),
		RequireLowercase: req.GetRequireLowercase(),
		RequireUppercase: req.GetRequireUppercase(),
		RequireSpecial:   req.GetRequireSpecial(),
		ForbidRepeated:   req.GetForbidRepeated(),
		ForbidSequential: req.GetForbidSequential(),
		ExpiryEnabled:    req.GetExpiryEnabled(),
		ExpiryDays:       int(req.GetExpiryDays()),
		ReminderDays:     defaultPolicy.ReminderDays,
	}
	updated, err := s.uc.Update(ctx, policy)
	if err != nil {
		return nil, err
	}
	return toPasswordPolicyConfig(updated), nil
}

func toPasswordPolicyConfig(policy *biz.PasswordPolicy) *v1.PasswordPolicyConfig {
	if policy == nil {
		return nil
	}
	return &v1.PasswordPolicyConfig{
		MinLength:        uint32(policy.MinLength),
		RequireDigit:     policy.RequireDigit,
		RequireLowercase: policy.RequireLowercase,
		RequireUppercase: policy.RequireUppercase,
		RequireSpecial:   policy.RequireSpecial,
		ForbidRepeated:   policy.ForbidRepeated,
		ForbidSequential: policy.ForbidSequential,
		ExpiryEnabled:    policy.ExpiryEnabled,
		ExpiryDays:       uint32(policy.ExpiryDays),
	}
}

func (s *PasswordPolicyService) GetPasswordStrength(ctx context.Context, req *v1.PasswordStrengthReq) (*v1.PasswordStrengthReply, error) {
	user, err := s.uuc.CurrentUser(ctx)
	if err != nil {
		return nil, err
	}
	level := s.uc.GetPasswordStrengthWithContext(req.GetPassword(), user.Email, user.Name)
	return &v1.PasswordStrengthReply{
		Level: level,
	}, nil
}
