package plugin

import (
	"fmt"

	"github.com/go-kratos/kratos/v3/errors"
)

const ReasonMarketplaceDisabled = "MARKETPLACE_DISABLED"

func NewMarketplaceDisabledError(pluginUniqueIdentifier string) error {
	return errors.New(412, ReasonMarketplaceDisabled,
		fmt.Sprintf("marketplace disabled in offline mode; plugin %s not pre-loaded; pre-upload via Console", pluginUniqueIdentifier))
}
