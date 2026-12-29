package telemetry

type CreatedByRole string

const (
	CreatedByRoleAccount CreatedByRole = "account"
	CreatedByRoleEndUser CreatedByRole = "end_user"
)

func (r CreatedByRole) Valid() bool {
	return r == CreatedByRoleAccount || r == CreatedByRoleEndUser
}
