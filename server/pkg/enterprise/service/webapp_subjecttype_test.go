package service

import (
	"context"
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

func TestNormalizeSubjectType(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{name: "canonical account", in: "account", want: access.SubjectTypeAccount.String()},
		{name: "canonical group", in: "group", want: access.SubjectTypeGroup.String()},
		{name: "contracts account", in: "ACCESS_SUBJECT_TYPE_ACCOUNT", want: access.SubjectTypeAccount.String()},
		{name: "contracts group", in: "ACCESS_SUBJECT_TYPE_GROUP", want: access.SubjectTypeGroup.String()},
		{name: "legacy proto rejected", in: "SUBJECT_TYPE_ACCOUNT", wantErr: true},
		{name: "empty rejected", in: "", wantErr: true},
		{name: "unknown rejected", in: "SUBJECT_TYPE_UNSPECIFIED", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizeSubjectType(tt.in)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got nil", tt.in)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBizSubjectToProto(t *testing.T) {
	acc := &biz.Subject{
		SubjectID:   "acc-1",
		SubjectType: access.SubjectTypeAccount.String(),
		AccountData: &account.AccountData{ID: "acc-1", Name: "n", Email: "e", Avatar: "a"},
	}
	got := bizSubjectToProto(context.Background(), acc)
	if got.SubjectType != access.SubjectTypeAccount.String() {
		t.Fatalf("account type: got %q", got.SubjectType)
	}
	if got.AccountData == nil || got.GroupData != nil {
		t.Fatalf("account payload: got account=%v group=%v", got.AccountData, got.GroupData)
	}

	grp := &biz.Subject{
		SubjectID:   "grp-1",
		SubjectType: access.SubjectTypeGroup.String(),
		GroupData:   &biz.GroupData{ID: "grp-1", Name: "g", GroupSize: 3},
	}
	got = bizSubjectToProto(context.Background(), grp)
	if got.SubjectType != access.SubjectTypeGroup.String() {
		t.Fatalf("group type: got %q", got.SubjectType)
	}
	if got.GroupData == nil || got.AccountData != nil {
		t.Fatalf("group payload: got group=%v account=%v", got.GroupData, got.AccountData)
	}

	unknown := &biz.Subject{SubjectID: "x", SubjectType: "SUBJECT_TYPE_ACCOUNT"}
	got = bizSubjectToProto(context.Background(), unknown)
	if got.AccountData != nil || got.GroupData != nil {
		t.Fatalf("unknown payload should be empty: account=%v group=%v", got.AccountData, got.GroupData)
	}
}
