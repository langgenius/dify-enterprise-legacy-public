package plugin

import (
	"strings"
	"testing"

	"github.com/go-kratos/kratos/v3/errors"
)

func TestEnsureMarketplaceAvailable_ReturnsErrWhenDisabled(t *testing.T) {
	u := &pluginInstallUsecase{
		marketplaceUrl:     "https://example.test",
		marketplaceEnabled: false,
	}

	err := u.ensureMarketplaceAvailable("langgenius/openai:1.0.0@abc")

	if err == nil {
		t.Fatalf("expected error, got nil")
	}
	if errors.Reason(err) != ReasonMarketplaceDisabled {
		t.Fatalf("expected reason %q, got %q", ReasonMarketplaceDisabled, errors.Reason(err))
	}
	if !strings.Contains(err.Error(), "langgenius/openai:1.0.0@abc") {
		t.Fatalf("expected error to mention plugin id, got %q", err.Error())
	}
}

func TestEnsureMarketplaceAvailable_NilWhenEnabled(t *testing.T) {
	u := &pluginInstallUsecase{
		marketplaceUrl:     "https://example.test",
		marketplaceEnabled: true,
	}

	if err := u.ensureMarketplaceAvailable("plugin@1"); err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}
