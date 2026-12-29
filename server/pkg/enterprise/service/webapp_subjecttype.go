package service

import (
	"context"
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/access"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
)

// normalizeSubjectType accepts both the canonical access.SubjectType values and
// the contracts enum names the console frontend still sends over the legacy
// webapp.proto subject_type field (a bare string there, not a typed enum), and
// rejects anything else rather than coercing it.
func normalizeSubjectType(raw string) (string, error) {
	switch raw {
	case access.SubjectTypeAccount.String(), "ACCESS_SUBJECT_TYPE_ACCOUNT":
		return access.SubjectTypeAccount.String(), nil
	case access.SubjectTypeGroup.String(), "ACCESS_SUBJECT_TYPE_GROUP":
		return access.SubjectTypeGroup.String(), nil
	default:
		return "", errors.ErrorInvalidSubjectType
	}
}

func subjectsFromProto(in []*v1.Subject) ([]*biz.Subject, error) {
	out := make([]*biz.Subject, len(in))
	for i, subject := range in {
		subjectType, err := normalizeSubjectType(subject.SubjectType)
		if err != nil {
			return nil, err
		}
		out[i] = &biz.Subject{SubjectID: subject.SubjectId, SubjectType: subjectType}
	}
	return out, nil
}

func bizSubjectToProto(ctx context.Context, subject *biz.Subject) *v1.Subject {
	out := &v1.Subject{
		SubjectId:   subject.SubjectID,
		SubjectType: subject.SubjectType,
	}
	switch subject.SubjectType {
	case access.SubjectTypeGroup.String():
		out.GroupData = &v1.Subject_GroupData{
			Id:        subject.GroupData.ID,
			Name:      subject.GroupData.Name,
			GroupSize: int32(subject.GroupData.GroupSize),
		}
	case access.SubjectTypeAccount.String():
		out.AccountData = &v1.Subject_AccountData{
			Id:     subject.AccountData.ID,
			Name:   subject.AccountData.Name,
			Email:  subject.AccountData.Email,
			Avatar: subject.AccountData.Avatar,
		}
	default:
		slog.ErrorContext(ctx, "unknown webapp acl subject type",
			"subject_type", subject.SubjectType, "subject_id", subject.SubjectID)
	}
	return out
}
