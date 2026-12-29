package difyclient

import (
	"net/http"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/difyclient/apiv1"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/humaninput"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/utils"
)

// DefaultTimeout is the default HTTP client timeout for Dify API calls when not configured.
const DefaultTimeout = 5 * time.Second

type DifyClientset struct {
	humanInput           *humaninput.Client
	workspaceV1          *apiv1.WorkspaceV1Client
	mailV1               *apiv1.MailV1Client
	appDSLV1             *apiv1.AppDSLV1Client
	appsV1               *apiv1.AppsV1Client
	runtimeCredentialsV1 *apiv1.RuntimeCredentialsV1Client
	fileGrantsV1         *apiv1.FileGrantsV1Client
}

type DifyConfig struct {
	Endpoint string
	ApiKey   string
	Timeout  time.Duration
}

func NewForConfig(c *DifyConfig) (DifyInterface, error) {
	headers := map[string]string{
		"X-Inner-Api-Key": c.ApiKey,
	}
	client, err := utils.NewClient(c.Endpoint, c.Timeout, headers)
	if err != nil {
		return nil, err
	}
	// Contact search terms must not enter URL-recording HTTP traces.
	humanInputHTTPClient := &http.Client{
		Timeout: c.Timeout,
		// Internal credentials and commands must never follow an upstream redirect.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	humanInput, err := humaninput.NewClient(humanInputHTTPClient, c.Endpoint, c.ApiKey)
	if err != nil {
		return nil, err
	}
	return &DifyClientset{
		humanInput: humanInput,
		workspaceV1: &apiv1.WorkspaceV1Client{
			Client: client,
		},
		mailV1: &apiv1.MailV1Client{
			Client: client,
		},
		appDSLV1: &apiv1.AppDSLV1Client{
			Client: client,
		},
		appsV1: &apiv1.AppsV1Client{Client: client},
		runtimeCredentialsV1: &apiv1.RuntimeCredentialsV1Client{
			Client: client,
		},
		fileGrantsV1: &apiv1.FileGrantsV1Client{Client: client},
	}, nil
}

type DifyInterface interface {
	APIV1() apiv1.Interface
}

func (d *DifyClientset) APIV1() apiv1.Interface {
	return d
}

func (d *DifyClientset) Workspace() apiv1.Workspace {
	return d.workspaceV1
}

func (d *DifyClientset) Mail() apiv1.Mail {
	return d.mailV1
}

func (d *DifyClientset) AppDSL() apiv1.AppDSL {
	return d.appDSLV1
}

func (d *DifyClientset) Apps() apiv1.Apps {
	return d.appsV1
}

func (d *DifyClientset) RuntimeCredentials() apiv1.RuntimeCredentials {
	return d.runtimeCredentialsV1
}

func (d *DifyClientset) FileGrants() apiv1.FileGrants {
	return d.fileGrantsV1
}

func (d *DifyClientset) HumanInput() humaninput.ControlPlane { return d.humanInput }
