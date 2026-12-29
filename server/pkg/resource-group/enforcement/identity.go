package enforcement

import v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"

type ExtractedIdentity struct {
	Type  v1.IdentityType
	Value string
}
