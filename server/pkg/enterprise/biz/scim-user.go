package biz

import (
	"log/slog"

	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/elimity-com/scim"
	serrors "github.com/elimity-com/scim/errors"
	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	errors2 "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/scim2/filter-parser/v2"
)

type SCIMUserUsecase struct {
	adminMemberRepo  AdminMemberRepo
	logger           *slog.Logger
	defaultWorkspace *DefaultWorkspaceUsecase
	licenseUc        *LicenseUsecase
}

func NewSCIMUserUsecase(
	adminMemberRepo AdminMemberRepo,
	logger *slog.Logger,
	defaultWorkspace *DefaultWorkspaceUsecase,
	licenseUc *LicenseUsecase,
) *SCIMUserUsecase {
	return &SCIMUserUsecase{
		adminMemberRepo:  adminMemberRepo,
		logger:           logger,
		defaultWorkspace: defaultWorkspace,
		licenseUc:        licenseUc,
	}
}

// Create creates a new user
// https://datatracker.ietf.org/doc/html/rfc7644#section-3.3
func (u *SCIMUserUsecase) Create(ctx context.Context, attributes scim.ResourceAttributes) (scim.Resource, error) {
	// Check for userName uniqueness
	userName, err := getRequiredResource[string](attributes, userNameAttr)
	if err != nil {
		u.logger.Error("failed to get userName", "error", err)
		return scim.Resource{}, serrors.ScimErrorBadParams([]string{userName})
	}
	userName, err = normalizeEmail(userName)
	if err != nil {
		u.logger.Error("failed to normalize userName", "error", err)
		return scim.Resource{}, err
	}

	if len(userName) == 0 {
		u.logger.Error("userName is empty")
		return scim.Resource{}, serrors.ScimErrorBadParams([]string{userNameAttr})
	}

	existingMember, err := u.adminMemberRepo.FindBySameEmail(ctx, userName)
	switch {
	case err == nil:
		u.logger.Info("userName already exists", "user_name", userName)
		return createUserResource(existingMember), serrors.ScimErrorUniqueness
	case !errors.Is(err, errors2.ErrorMemberNotFound):
		return scim.Resource{}, err
	}

	seatQuota, qerr := u.licenseUc.GetLicensedSeatQuota(ctx)
	if qerr != nil {
		return scim.Resource{}, qerr
	}
	if !seatQuota.IsAllowed() {
		return scim.Resource{}, serrors.ScimError{Status: http.StatusForbidden, Detail: "licensed seats limit exceeded"}
	}

	member, err := createUserFromAttributes(attributes)
	if err != nil {
		u.logger.Error("failed to create user from attributes", "user_name", userName, "error", err)
		return scim.Resource{}, err
	}
	newMember, err := u.adminMemberRepo.Create(ctx, member)
	if errors.Is(err, errors2.ErrorMemberAlreadyExists) {
		existingUser, err := u.adminMemberRepo.FindBySameEmail(ctx, userName)
		if err != nil {
			return scim.Resource{}, err
		}
		return createUserResource(existingUser), nil
	}
	if err != nil {
		return scim.Resource{}, err
	}
	u.logger.Info("successfully created user", "user_name", userName)

	// Best-effort: also join the default workspace (do not switch current).
	u.defaultWorkspace.TryAddToDefaultWorkspace(ctx, newMember.ID, false)

	return createUserResource(newMember), nil
}

func createUserResource(user *AdminMember) scim.Resource {
	userResource := scim.Resource{}
	userResource.ID = user.ID
	active := user.Status == account.MemberStatusActive.String()
	email, err := normalizeEmail(user.Email)
	if err != nil {
		userResource.Attributes = scim.ResourceAttributes{
			"userName":    user.Email,
			"displayName": user.Name,
			"active":      active,
		}
	}
	userResource.Attributes = scim.ResourceAttributes{
		"userName":    email,
		"displayName": user.Name,
		"active":      active,
	}

	return userResource
}

func createUserFromAttributes(attributes scim.ResourceAttributes) (*AdminMember, error) {
	member := &AdminMember{}
	var err error
	var isActive *bool
	email, err := getRequiredResource[string](attributes, userNameAttr)
	if err != nil {
		return nil, err
	}
	email, err = normalizeEmail(email)
	if err != nil {
		return nil, err
	}
	member.Email = email
	name, err := getOptionalResource[string](attributes, displayNameAttr)
	if err != nil {
		return nil, err
	}
	if name != nil {
		member.Name = *name
	} else {
		member.Name = email
	}
	isActive, err = getOptionalResource[bool](attributes, activeAttr)
	if err != nil {
		return nil, err
	}
	if isActive != nil {
		if *isActive {
			member.Status = account.MemberStatusActive.String()
		} else {
			member.Status = account.MemberStatusBanned.String()
		}
	}

	return member, err
}

// Get retrieves a user
// https://datatracker.ietf.org/doc/html/rfc7644#section-3.4.1
func (u *SCIMUserUsecase) Get(ctx context.Context, id string) (scim.Resource, error) {
	member, err := u.adminMemberRepo.FindByID(ctx, id)
	switch {
	case errors.Is(err, errors2.ErrorMemberNotFound):
		u.logger.Info("member not found", "member_id", id)
		return scim.Resource{}, serrors.ScimErrorResourceNotFound(id)
	case err != nil:
		return scim.Resource{}, err
	}

	return createUserResource(member), nil
}

// GetAll
// https://datatracker.ietf.org/doc/html/rfc7644#section-3.4.2
// Pagination is 1-indexed on the startIndex. The startIndex is the index of the resource (not the index of the page), per RFC7644.
//
// Okta and EntraID check that the user object exists on the SCIM server through a GET method request
// with a filter parameter. For example: filter=userName eq "{userName}". The filter must check an attribute that is unique
// for all users in the service provider profiles. Support for filtering by userName is required for compatibility with these providers.
//
// Example requests:
// - Okta: GET /Users?filter=userName eq "john.doe@example.com"
// - EntraID: GET /Users?filter=userName eq "Test_User@example.com"
//
// When no users match the filter criteria, return an empty response with an empty "Resources" array.
func (u *SCIMUserUsecase) GetAll(ctx context.Context, params scim.ListRequestParams) (scim.Page, error) {
	result := scim.Page{
		TotalResults: 0,
		Resources:    []scim.Resource{},
	}
	startIndex := max(params.StartIndex, 1)
	count := params.Count
	if count > maxResults {
		return scim.Page{}, serrors.ScimErrorTooMany
	}
	if count < 1 {
		count = maxResults
	}

	var selector []predicate.DifyAccount
	if params.FilterValidator != nil {
		validator := params.FilterValidator

		if err := validator.Validate(); err != nil {
			return result, nil
		}
		expr := validator.GetFilter()
		var err error
		selector, err = u.filter(expr)
		if err != nil {
			u.logger.Warn("failed to process filter for GetAll users, returning empty list", "error", err)
			return result, nil
		}
	}

	members, total, err := u.adminMemberRepo.ListFilter(ctx, selector, startIndex, count)
	if err != nil {
		u.logger.Error("failed to list users with filter", "error", err)
		return result, nil
	}
	result.TotalResults = total
	for _, member := range members {
		result.Resources = append(result.Resources, createUserResource(member))
	}
	return result, nil
}

func (u *SCIMUserUsecase) filter(expr filter.Expression) ([]predicate.DifyAccount, error) {
	switch e := expr.(type) {
	case *filter.AttributeExpression:
		return u.handleAttributeExpression(e)
	default:
		u.logger.Error("unsupported expression type for user filter", "expression_type", fmt.Sprintf("%T", e))
	}

	return []predicate.DifyAccount{}, nil
}

func (u *SCIMUserUsecase) handleAttributeExpression(e *filter.AttributeExpression) ([]predicate.DifyAccount, error) {
	res := make([]predicate.DifyAccount, 0)
	path := e.AttributePath.String()

	if path != userNameAttr {
		return res, serrors.ScimErrorInvalidFilter
	}

	value := e.CompareValue
	email, err := normalizeEmail(value.(string))
	if err != nil {
		return res, err
	}
	switch operator := strings.ToLower(string(e.Operator)); operator {
	case "eq":
		res = append(res, account.SameEmail(email))
		return res, nil
	default:
		u.logger.Error("unsupported attribute operator for user filter", "operator", operator)
	}

	return res, serrors.ScimErrorInvalidFilter
}

// Replace updates a user
// https://datatracker.ietf.org/doc/html/rfc7644#section-3.5.1
func (u *SCIMUserUsecase) Replace(ctx context.Context, id string, attributes scim.ResourceAttributes) (scim.Resource, error) {
	var result scim.Resource
	member, err := u.adminMemberRepo.FindByID(ctx, id)
	switch {
	case err != nil && !errors.Is(err, errors2.ErrorMemberNotFound):
		u.logger.Error("error finding member", "member_id", id, "error", err)
		return result, err
	case errors.Is(err, errors2.ErrorMemberNotFound):
		return result, serrors.ScimErrorResourceNotFound(id)
	case err == nil:
		email, err := getRequiredResource[string](attributes, userNameAttr)
		if err != nil {
			return result, err
		}
		email, err = normalizeEmail(email)
		if err != nil {
			return result, err
		}
		taken, err := u.adminMemberRepo.EmailTakenByOther(ctx, email, id)
		if err != nil {
			return result, serrors.ScimErrorInternal
		}
		if taken {
			u.logger.Error("userName already exists", "user_name", email)
			return result, serrors.ScimErrorUniqueness
		}
	}

	member, err = updateMemberFromAttributes(member, attributes)
	if err != nil {
		u.logger.Error("failed to update attributes for member", "member_id", id, "error", err)
		return result, err
	}

	updatedMember, err := u.adminMemberRepo.Update(ctx, member)
	if err != nil {
		return result, err
	}
	result = createUserResource(updatedMember)

	return result, nil
}

// Delete deletes a user
// Okta doesn't perform DELETE operations on user objects in SCIM app.
func (u *SCIMUserUsecase) Delete(ctx context.Context, id string) error {
	member, err := u.adminMemberRepo.FindByID(ctx, id)
	if err != nil {
		if errors.Is(err, errors2.ErrorMemberNotFound) {
			u.logger.Info("member not found", "member_id", id)
			return serrors.ScimErrorResourceNotFound(id)
		}
		u.logger.Error("failed to get member", "member_id", id, "error", err)
		return err
	}
	member.Status = account.MemberStatusBanned.String()

	_, err = u.adminMemberRepo.Update(ctx, member)
	switch {
	case errors.Is(err, errors2.ErrorMemberNotFound):
		u.logger.Info("member not found", "member_id", id)
		return serrors.ScimErrorResourceNotFound(id)

	case err != nil:
		u.logger.Error("failed to delete user", "member_id", id, "error", err)
		return err
	}
	u.logger.Info("successfully deleted user", "member_id", id)
	return err
}

// Patch
// https://datatracker.ietf.org/doc/html/rfc7644#section-3.5.2
// Okta only requires patching the "active" attribute
// https://developer.okta.com/docs/api/openapi/okta-scim/guides/scim-20/#update-a-specific-user-patch
//
// EntraID may send multiple operations in patch requests including Replace and Add
// for attributes like displayName, preferredLanguage, name.givenName, etc.
// We only process "active" and "displayName" attributes and silently ignore other attributes.
func (u *SCIMUserUsecase) Patch(ctx context.Context, id string, operations []scim.PatchOperation) (scim.Resource, error) {
	var result scim.Resource
	member, err := u.adminMemberRepo.FindByID(ctx, id)
	switch {
	case errors.Is(err, errors2.ErrorMemberNotFound):
		u.logger.Info("failed to find member to patch", "member_id", id)
		return result, serrors.ScimErrorResourceNotFound(id)
	case err != nil:
		u.logger.Error("failed to get member to patch", "member_id", id, "error", err)
		return result, err
	}

	// Track if any supported operations were processed
	changesMade := false

	for _, op := range operations {
		// Only process "replace" operations for now
		if !strings.EqualFold(op.Op, "replace") {
			u.logger.Debug("skipping unsupported operation", "operation", op.Op)
			continue
		}

		switch {
		case op.Path == nil:
			newValues, ok := op.Value.(map[string]any)
			if !ok {
				u.logger.Debug("skipping unsupported value format", "value", fmt.Sprintf("%v", op.Value))
				continue
			}

			// Check if patching active or displayName
			if active, exists := newValues[activeAttr]; exists {
				activeBool, ok := active.(bool)
				if !ok {
					u.logger.Info("invalid active value", "value", fmt.Sprintf("%v", active))
					return scim.Resource{}, serrors.ScimErrorBadParams([]string{fmt.Sprintf("active: %v", active)})
				}

				member.Status = memberStatusFromActive(activeBool)
				changesMade = true
			}

			if displayName, exists := newValues[displayNameAttr]; exists {
				displayNameStr, ok := displayName.(string)
				if !ok {
					u.logger.Info("invalid displayName value", "value", fmt.Sprintf("%v", displayName))
					return scim.Resource{}, serrors.ScimErrorBadParams([]string{fmt.Sprintf("displayName: %v", displayName)})
				}

				member.Name = displayNameStr
				changesMade = true
			}

			if userName, exists := newValues[userNameAttr]; exists {
				userNameStr, ok := userName.(string)
				if !ok {
					u.logger.Info("invalid userName value", "value", fmt.Sprintf("%v", userName))
					return scim.Resource{}, serrors.ScimErrorBadParams([]string{fmt.Sprintf("userName: %v", userName)})
				}
				userNameStr, err = normalizeEmail(userNameStr)
				if err != nil {
					u.logger.Info("failed to normalize userName", "error", err)
					return scim.Resource{}, serrors.ScimErrorBadParams([]string{fmt.Sprintf("userName: %v", userName)})
				}

				taken, err := u.adminMemberRepo.EmailTakenByOther(ctx, userNameStr, id)
				if err != nil {
					return scim.Resource{}, serrors.ScimErrorInternal
				}
				if taken {
					u.logger.Info("userName already exists", "user_name", userNameStr)
					return scim.Resource{}, serrors.ScimErrorUniqueness
				}
				member.Email = userNameStr
				changesMade = true
			}

		case op.Path.String() == activeAttr:
			active, ok := op.Value.(bool)
			if !ok {
				u.logger.Info("unsupported 'active' patch value", "value", fmt.Sprintf("%v", op.Value))
				return scim.Resource{}, serrors.ScimErrorBadParams([]string{fmt.Sprintf("%v", op)})
			}
			member.Status = memberStatusFromActive(active)
			changesMade = true

		case op.Path.String() == displayNameAttr:
			displayName, ok := op.Value.(string)
			if !ok {
				u.logger.Info("unsupported 'displayName' patch value", "value", fmt.Sprintf("%v", op.Value))
				return scim.Resource{}, serrors.ScimErrorBadParams([]string{fmt.Sprintf("%v", op)})
			}
			member.Name = displayName
			changesMade = true

		case op.Path.String() == userNameAttr:
			userName, ok := op.Value.(string)
			if !ok {
				u.logger.Info("unsupported 'userName' patch value", "value", fmt.Sprintf("%v", op.Value))
				return scim.Resource{}, serrors.ScimErrorBadParams([]string{fmt.Sprintf("%v", op)})
			}
			userName, err = normalizeEmail(userName)
			if err != nil {
				u.logger.Info("failed to normalize userName", "error", err)
				return scim.Resource{}, serrors.ScimErrorBadParams([]string{fmt.Sprintf("%v", op)})
			}
			taken, err := u.adminMemberRepo.EmailTakenByOther(ctx, userName, id)
			if err != nil {
				return scim.Resource{}, serrors.ScimErrorInternal
			}
			if taken {
				u.logger.Info("userName already exists", "user_name", userName)
				return scim.Resource{}, serrors.ScimErrorUniqueness
			}
			member.Email = userName
			changesMade = true

		default:
			// Silently ignore unsupported paths
			u.logger.Debug("skipping unsupported path", "path", fmt.Sprintf("%v", op.Path))
		}
	}

	// Only update if we processed supported operations
	if changesMade {
		updatedMember, err := u.adminMemberRepo.Update(ctx, member)
		if err != nil {
			return result, err
		}
		result = createUserResource(updatedMember)
	} else {
		// No changes made, just return the original resource
		result = createUserResource(member)
	}

	return result, nil
}

// updateMemberFromAttributes updates member from attributes
func updateMemberFromAttributes(member *AdminMember, attributes scim.ResourceAttributes) (*AdminMember, error) {
	var err error
	var isActive *bool
	email, err := getRequiredResource[string](attributes, userNameAttr)
	if err != nil {
		return nil, err
	}
	if len(email) > 0 {
		email, err = normalizeEmail(email)
		if err != nil {
			return nil, err
		}
	}
	member.Email = email

	member.Name, err = getRequiredResource[string](attributes, displayNameAttr)
	if err != nil {
		return nil, err
	}
	isActive, err = getOptionalResource[bool](attributes, activeAttr)
	if err != nil {
		return nil, err
	}
	if isActive != nil {
		member.Status = memberStatusFromActive(*isActive)
	}

	return member, err
}

func memberStatusFromActive(active bool) string {
	if active {
		return account.MemberStatusActive.String()
	}
	return account.MemberStatusBanned.String()
}
