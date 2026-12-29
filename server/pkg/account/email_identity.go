package account

import (
	"context"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyaccount"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
)

// emailMatches matches the exact address and the same normalized email, most specific first.
func emailMatches(email string) []predicate.DifyAccount {
	return []predicate.DifyAccount{
		difyaccount.Email(email),
		difyaccount.NormalizedEmail(NormalizeEmail(email)),
	}
}

// SameEmail matches every account that holds the same address as email. Case is folded only for
// rows whose normalized_email is not filled yet, so the query can use the normalized_email index.
func SameEmail(email string) predicate.DifyAccount {
	legacyCaseMatch := difyaccount.And(difyaccount.NormalizedEmailIsNil(), difyaccount.EmailEqualFold(email))
	return difyaccount.Or(append(emailMatches(email), legacyCaseMatch)...)
}

// FindAccountBySameEmail returns the account holding email: the exact address first, then the
// oldest normalized match, then the oldest case-insensitive match on any row. The last step also
// finds rows whose normalized_email misses because Go and Python lowercase some letters differently.
func FindAccountBySameEmail(ctx context.Context, client *dify_ent.Client, email string) (*dify_ent.DifyAccount, error) {
	for _, match := range append(emailMatches(email), difyaccount.EmailEqualFold(email)) {
		member, err := client.DifyAccount.Query().
			Where(match).
			Order(dify_ent.Asc(difyaccount.FieldCreatedAt), dify_ent.Asc(difyaccount.FieldID)).
			First(ctx)
		if data.IsNotFound(err) {
			continue
		}
		return member, err
	}
	return nil, errors.ErrorMemberNotFound
}

// EmailTakenByOther reports whether an account other than exceptID holds the same address as
// email. An empty exceptID checks every account.
func EmailTakenByOther(ctx context.Context, client *dify_ent.Client, email, exceptID string) (bool, error) {
	query := client.DifyAccount.Query().Where(SameEmail(email))
	if exceptID != "" {
		id, err := uuid.Parse(exceptID)
		if err != nil {
			return false, err
		}
		query = query.Where(difyaccount.IDNEQ(id))
	}
	return query.Exist(ctx)
}
