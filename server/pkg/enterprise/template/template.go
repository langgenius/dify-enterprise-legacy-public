package template

import (
	_ "embed"
	"fmt"

	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
)

var (
	Manager = newMailManager()

	//go:embed email_generate_backup_code_en-US.html
	GenerateBackupCodeMailTemplateEN string
	//go:embed email_generate_backup_code_zh-CN.html
	GenerateBackupCodeMailTemplateCN string

	//go:embed email_mfa_enabled_en-US.html
	EnableUserMFAMailTemplateEN string
	//go:embed email_mfa_enabled_zh-CN.html
	EnableUserMFAMailTemplateCN string

	//go:embed email_mfa_modified_en-US.html
	ModifyUserMFAMailTemplateEN string
	//go:embed email_mfa_modified_zh-CN.html
	ModifyUserMFAMailTemplateCN string

	//go:embed email_mfa_disabled_zh-CN.html
	DisableUserMFAMailTemplateCN string
	//go:embed email_mfa_disabled_en-US.html
	DisableUserMFAMailTemplateEN string
)

const (
	GenerateBackupCodeMailTemplate = mailTemplateType(iota)
	EnableUserMFAMailTemplate
	ModifyUserMFAMailTemplate
	DisableUserMFAMailTemplate
)

func registerTemplates(m *mailManager) {
	m.factory.RegisterTemplate(GenerateBackupCodeMailTemplate, &mailTemplate{
		// SubjectCN: "您已创建两步验证备用验证码",
		SubjectCN: "You have created 2FA backup codes",
		SubjectEN: "You have created 2FA backup codes",
		BodyEN:    GenerateBackupCodeMailTemplateEN,
		// BodyCN:    GenerateBackupCodeMailTemplateCN,
		BodyCN: GenerateBackupCodeMailTemplateEN,
	})

	m.factory.RegisterTemplate(EnableUserMFAMailTemplate, &mailTemplate{
		// SubjectCN: "您已启用两步验证",
		SubjectCN: "You have enabled 2FA",
		SubjectEN: "You have enabled 2FA",
		BodyEN:    EnableUserMFAMailTemplateEN,
		// BodyCN:    EnableUserMFAMailTemplateCN,
		BodyCN: EnableUserMFAMailTemplateEN,
	})

	m.factory.RegisterTemplate(ModifyUserMFAMailTemplate, &mailTemplate{
		// SubjectCN: "您已修改两步验证配置",
		SubjectCN: "You have modified 2FA configuration",
		SubjectEN: "You have modified 2FA configuration",
		BodyEN:    ModifyUserMFAMailTemplateEN,
		// BodyCN:    ModifyUserMFAMailTemplateCN,
		BodyCN: ModifyUserMFAMailTemplateEN,
	})

	m.factory.RegisterTemplate(DisableUserMFAMailTemplate, &mailTemplate{
		// SubjectCN: "您已关闭两步验证",
		SubjectCN: "You have disabled 2FA",
		SubjectEN: "You have disabled 2FA",
		BodyEN:    DisableUserMFAMailTemplateEN,
		// BodyCN:    DisableUserMFAMailTemplateCN,
		BodyCN: DisableUserMFAMailTemplateEN,
	})

}

type mailManager struct {
	factory mailTemplateFactory
}

func newMailManager() *mailManager {
	m := &mailManager{
		factory: newMailTemplateFactory(),
	}
	registerTemplates(m)
	return m
}

func (mm *mailManager) BuildDifyMail(to []string, lang string, mt mailTemplateType, subst map[string]string) (*gen.InnerMailPayload, error) {
	mailTemplate, err := mm.factory.GetTemplate(mt)
	if err != nil {
		return nil, err
	}
	body := mailTemplate.BodyEN
	subject := mailTemplate.SubjectEN
	if lang == "zh-CN" {
		body = mailTemplate.BodyCN
		subject = mailTemplate.SubjectCN
	}
	mail := &gen.InnerMailPayload{To: to, Subject: subject, Body: body}
	if subst != nil {
		substitutions := make(map[string]any, len(subst))
		for k, v := range subst {
			substitutions[k] = v
		}
		mail.Substitutions = &substitutions
	}
	return mail, nil
}

/** Inner code */

type mailTemplate struct {
	SubjectEN string
	SubjectCN string
	BodyEN    string
	BodyCN    string
}

type mailTemplateType int

type mailTemplateFactory interface {
	GetTemplate(mt mailTemplateType) (*mailTemplate, error)
	RegisterTemplate(mt mailTemplateType, t *mailTemplate) error
}

type mailTemplateFactoryImpl struct {
	templates map[mailTemplateType]*mailTemplate
}

func newMailTemplateFactory() mailTemplateFactory {
	return &mailTemplateFactoryImpl{
		templates: make(map[mailTemplateType]*mailTemplate),
	}
}

func (m *mailTemplateFactoryImpl) GetTemplate(mt mailTemplateType) (*mailTemplate, error) {
	t, ok := m.templates[mt]
	if !ok {
		return nil, fmt.Errorf("mail template not found")
	}
	return t, nil
}

func (m *mailTemplateFactoryImpl) RegisterTemplate(mt mailTemplateType, t *mailTemplate) error {
	m.templates[mt] = t
	return nil
}
