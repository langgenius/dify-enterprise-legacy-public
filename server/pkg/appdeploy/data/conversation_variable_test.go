package data

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func newTestConversationVariable(ref biz.DeploymentRef, conversationID uuid.UUID, name string, now time.Time) *biz.ConversationVariable {
	return &biz.ConversationVariable{
		ConversationID: conversationID,
		TenantID:       ref.TenantID,
		AppID:          ref.AppID,
		EnvironmentID:  ref.EnvironmentID,
		Name:           name,
		ValueType:      "string",
		Data:           `"initial"`,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
}

func TestConversationVariableRepo_UpsertInserts(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationVariableRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	conversationID := uuid.New()
	variable := newTestConversationVariable(ref, conversationID, "topic", persistedTime(time.Now()))

	require.NoError(t, repo.Upsert(t.Context(), []*biz.ConversationVariable{variable}))

	all, err := repo.ListByConversation(t.Context(), ref, conversationID)
	require.NoError(t, err)
	require.Len(t, all, 1)
	require.Equal(t, "topic", all[0].Name)
	require.Equal(t, "string", all[0].ValueType)
	require.Equal(t, `"initial"`, all[0].Data)
}

func TestConversationVariableRepo_UpsertUpdatesInPlace(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationVariableRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	conversationID := uuid.New()
	created := persistedTime(time.Now())
	variable := newTestConversationVariable(ref, conversationID, "topic", created)
	description := "Current topic"
	variable.Description = &description
	require.NoError(t, repo.Upsert(t.Context(), []*biz.ConversationVariable{variable}))

	first, err := repo.ListByConversation(t.Context(), ref, conversationID)
	require.NoError(t, err)
	require.Len(t, first, 1)
	firstID := first[0].ID

	updatedAt := persistedTime(created.Add(time.Minute))
	update := newTestConversationVariable(ref, conversationID, "topic", updatedAt)
	update.ValueType = "number"
	update.Data = "42"
	require.NoError(t, repo.Upsert(t.Context(), []*biz.ConversationVariable{update}))

	all, err := repo.ListByConversation(t.Context(), ref, conversationID)
	require.NoError(t, err)
	require.Len(t, all, 1, "same (conversation_id, name) must update in place, not insert a second row")
	require.Equal(t, firstID, all[0].ID)
	require.Equal(t, "number", all[0].ValueType)
	require.Equal(t, "42", all[0].Data)
	require.Equal(t, &description, all[0].Description)
	require.Equal(t, created, all[0].CreatedAt, "an update must not disturb the original created_at")
	require.Equal(t, updatedAt, all[0].UpdatedAt)
}

func TestConversationVariableRepo_UpsertAppliesAWholeBatch(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationVariableRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	conversationID := uuid.New()
	created := persistedTime(time.Now())
	require.NoError(t, repo.Upsert(t.Context(), []*biz.ConversationVariable{
		newTestConversationVariable(ref, conversationID, "step", created),
		newTestConversationVariable(ref, conversationID, "topic", created),
	}))
	existing, err := repo.ListByConversation(t.Context(), ref, conversationID)
	require.NoError(t, err)
	require.Len(t, existing, 2)

	updatedAt := persistedTime(created.Add(time.Minute))
	step := newTestConversationVariable(ref, conversationID, "step", updatedAt)
	step.ValueType = "number"
	step.Data = "2"
	topic := newTestConversationVariable(ref, conversationID, "topic", updatedAt)
	topic.Data = `"refunds"`
	require.NoError(t, repo.Upsert(t.Context(), []*biz.ConversationVariable{
		step, topic, newTestConversationVariable(ref, conversationID, "score", updatedAt),
	}))

	all, err := repo.ListByConversation(t.Context(), ref, conversationID)
	require.NoError(t, err)
	require.Len(t, all, 3)
	require.Equal(t, []string{"score", "step", "topic"}, []string{all[0].Name, all[1].Name, all[2].Name})
	require.Equal(t, `"initial"`, all[0].Data)
	require.Equal(t, existing[0].ID, all[1].ID)
	require.Equal(t, "number", all[1].ValueType)
	require.Equal(t, "2", all[1].Data)
	require.Equal(t, created, all[1].CreatedAt, "an update must not disturb the original created_at")
	require.Equal(t, updatedAt, all[1].UpdatedAt)
	require.Equal(t, existing[1].ID, all[2].ID)
	require.Equal(t, `"refunds"`, all[2].Data)
}

func TestConversationVariableRepo_UpsertRejectsInvalidArgument(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationVariableRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	variable := newTestConversationVariable(ref, uuid.New(), "", persistedTime(time.Now()))

	err := repo.Upsert(t.Context(), []*biz.ConversationVariable{variable})
	require.ErrorIs(t, err, biz.ErrInvalidArgument)
}

func TestConversationVariableRepo_ListByConversationIsScoped(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationVariableRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	now := persistedTime(time.Now())

	inScope := newTestConversationVariable(ref, uuid.New(), "topic", now)
	require.NoError(t, repo.Upsert(t.Context(), []*biz.ConversationVariable{inScope}))
	other := newTestConversationVariable(ref, uuid.New(), "topic", now)
	require.NoError(t, repo.Upsert(t.Context(), []*biz.ConversationVariable{other}))

	all, err := repo.ListByConversation(t.Context(), ref, inScope.ConversationID)
	require.NoError(t, err)
	require.Len(t, all, 1)
	require.Equal(t, inScope.ConversationID, all[0].ConversationID)
}

func TestConversationVariableRepo_ListFiltersAndPaginates(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationVariableRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	conversationID := uuid.New()
	now := persistedTime(time.Now())

	first := newTestConversationVariable(ref, conversationID, "first", now)
	first.ID = uuid.MustParse("00000000-0000-0000-0000-000000000001")
	second := newTestConversationVariable(ref, conversationID, "profile", now)
	second.ID = uuid.MustParse("00000000-0000-0000-0000-000000000002")
	third := newTestConversationVariable(ref, conversationID, "third", now.Add(time.Minute))
	third.ID = uuid.MustParse("00000000-0000-0000-0000-000000000003")
	require.NoError(t, repo.Upsert(t.Context(), []*biz.ConversationVariable{third}))
	require.NoError(t, repo.Upsert(t.Context(), []*biz.ConversationVariable{second}))
	require.NoError(t, repo.Upsert(t.Context(), []*biz.ConversationVariable{first}))

	page, err := repo.List(t.Context(), biz.ConversationVariableListQuery{
		Ref: ref, ConversationID: conversationID, Limit: 2,
	})
	require.NoError(t, err)
	require.Len(t, page, 2)
	require.Equal(t, []uuid.UUID{first.ID, second.ID}, []uuid.UUID{page[0].ID, page[1].ID})

	page, err = repo.List(t.Context(), biz.ConversationVariableListQuery{
		Ref: ref, ConversationID: conversationID, After: &second.ID, Limit: 2,
	})
	require.NoError(t, err)
	require.Len(t, page, 1)
	require.Equal(t, third.ID, page[0].ID)

	filtered, err := repo.List(t.Context(), biz.ConversationVariableListQuery{
		Ref: ref, ConversationID: conversationID, Name: "PRO", Limit: 2,
	})
	require.NoError(t, err)
	require.Len(t, filtered, 1)
	require.Equal(t, second.ID, filtered[0].ID)
}

func TestConversationVariableRepo_ListRejectsCursorOutsideScope(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationVariableRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	now := persistedTime(time.Now())
	inScope := newTestConversationVariable(ref, uuid.New(), "topic", now)
	foreign := newTestConversationVariable(ref, uuid.New(), "topic", now)
	require.NoError(t, repo.Upsert(t.Context(), []*biz.ConversationVariable{inScope}))
	require.NoError(t, repo.Upsert(t.Context(), []*biz.ConversationVariable{foreign}))

	_, err := repo.List(t.Context(), biz.ConversationVariableListQuery{
		Ref: ref, ConversationID: inScope.ConversationID, After: &foreign.ID, Limit: 20,
	})
	require.ErrorIs(t, err, biz.ErrConversationVariableNotFound)
}

func TestConversationVariableRepo_GetAndUpdateValueAreScoped(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewConversationVariableRepo(d.EnterpriseClient())
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	now := persistedTime(time.Now())
	variable := newTestConversationVariable(ref, uuid.New(), "topic", now)
	description := "Current topic"
	variable.Description = &description
	require.NoError(t, repo.Upsert(t.Context(), []*biz.ConversationVariable{variable}))

	stored, err := repo.ListByConversation(t.Context(), ref, variable.ConversationID)
	require.NoError(t, err)
	require.Len(t, stored, 1)
	variableID := stored[0].ID

	updatedAt := now.Add(time.Minute)
	updated, err := repo.UpdateValue(
		t.Context(), ref, variable.ConversationID, variableID, `"billing"`, updatedAt,
	)
	require.NoError(t, err)
	require.Equal(t, `"billing"`, updated.Data)
	require.Equal(t, &description, updated.Description)
	require.Equal(t, now, updated.CreatedAt)
	require.Equal(t, updatedAt, updated.UpdatedAt)

	wrongRef := biz.DeploymentRef{TenantID: uuid.New(), AppID: ref.AppID, EnvironmentID: ref.EnvironmentID}
	_, err = repo.Get(t.Context(), wrongRef, variable.ConversationID, variableID)
	require.ErrorIs(t, err, biz.ErrConversationVariableNotFound)
	_, err = repo.UpdateValue(t.Context(), wrongRef, variable.ConversationID, variableID, `"other"`, updatedAt)
	require.ErrorIs(t, err, biz.ErrConversationVariableNotFound)
}

func TestConversationVariableUsecaseEnforcesOwnershipAndUpdatesValue(t *testing.T) {
	d, _ := newTestData(t)
	conversations := NewConversationRepo(d.EnterpriseClient())
	variables := NewConversationVariableRepo(d.EnterpriseClient())
	uc := biz.NewConversationVariableUsecase(conversations, variables)
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	now := persistedTime(time.Now())
	conversation := newTestConversation(ref, "service-user", now)
	conversation.FromSubjectType = string(biz.RunPrincipalServiceAPIUser)
	conversation.FromChannel = "service_api"
	require.NoError(t, conversations.Create(t.Context(), conversation))
	variable := newTestConversationVariable(ref, conversation.ID, "score", now)
	variable.ValueType = "number"
	variable.Data = "1"
	require.NoError(t, variables.Upsert(t.Context(), []*biz.ConversationVariable{variable}))
	stored, err := variables.ListByConversation(t.Context(), ref, conversation.ID)
	require.NoError(t, err)
	require.Len(t, stored, 1)

	access := biz.ConversationVariableAccess{
		Ref: ref, FromEndUserID: "service-user", FromSubjectType: biz.RunPrincipalServiceAPIUser,
	}
	updated, err := uc.Update(t.Context(), access, conversation.ID, stored[0].ID, float64(42))
	require.NoError(t, err)
	require.Equal(t, "42", updated.Data)

	_, err = uc.Update(t.Context(), access, conversation.ID, stored[0].ID, "forty-two")
	var mismatch *biz.ConversationVariableTypeMismatchError
	require.ErrorAs(t, err, &mismatch)
	require.Equal(t, "score", mismatch.Name)
	require.Equal(t, "number", mismatch.Expected)
	require.Equal(t, "string", mismatch.Actual)

	access.FromEndUserID = "someone-else"
	_, err = uc.List(t.Context(), access, conversation.ID, biz.ConversationVariableQuery{})
	require.ErrorIs(t, err, biz.ErrConversationNotFound)
}
