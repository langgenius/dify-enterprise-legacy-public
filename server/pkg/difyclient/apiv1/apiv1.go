package apiv1

import "github.com/langgenius/dify-enterprise/pkg/difyclient/humaninput"

type Interface interface {
	HumanInput() humaninput.ControlPlane
	Workspace() Workspace
	Mail() Mail
	AppDSL() AppDSL
	Apps() Apps
	RuntimeCredentials() RuntimeCredentials
	FileGrants() FileGrants
}
