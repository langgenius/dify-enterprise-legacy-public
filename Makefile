# Single Makefile at repo root. Backend lives in server/; frontend submodule in web/.
# Make rules: make-rules/*.sh (shared env: make-rules/env.sh).
PROJECT_ROOT := $(abspath $(dir $(lastword $(MAKEFILE_LIST))))
SERVER_DIR := $(PROJECT_ROOT)/server
WEB_DIR := $(PROJECT_ROOT)/web
MAKE_RULES := $(PROJECT_ROOT)/make-rules

# Image registry prefix (override when calling make, e.g. from your environment: REPO="$REGISTRY_PREFIX").
REPO ?= langgenius
TAG ?= latest
PLATFORMS ?= linux/amd64,linux/arm64

.PHONY: all
all:
	cd $(SERVER_DIR) && $(MAKE_RULES)/build.sh $(WHAT)

.PHONY: binary
binary:
	cd $(SERVER_DIR) && $(MAKE) binary WHAT=$(WHAT)

proto-gen:
	cd $(SERVER_DIR) && $(MAKE_RULES)/proto-gen.sh $(WHAT)

.PHONY: generate
generate:
	cd $(SERVER_DIR) && go generate ./...
	cd $(SERVER_DIR) && go mod tidy

docker-image:
ifeq ($(WHAT),web)
	REPO=$(REPO) TAG=$(TAG) PLATFORMS=$(PLATFORMS) WEB_DOCKER_OUTPUT="$(WEB_DOCKER_OUTPUT)" BUILDX_BUILDER="$(BUILDX_BUILDER)" WEB_DIR=$(WEB_DIR) $(MAKE_RULES)/web-docker-image.sh
else
	cd $(SERVER_DIR) && $(MAKE_RULES)/docker-image.sh $(WHAT) $(REPO)
endif

setup-envtest:
	cd $(SERVER_DIR) && $(MAKE_RULES)/setup-envtest.sh

.PHONY: test
test:
	cd $(SERVER_DIR) && go test -tags=action ./...

# Packages whose testdb suites run against SQLite, PostgreSQL, and MySQL.
# Set TEST_DB_DRIVER=postgres|mysql and TEST_DB_DSN=... to run against a real DB.
DB_TEST_PKGS ?= \
	./test/testdb \
	./pkg/account \
	./pkg/appdeploy/worker \
	./pkg/audit/data \
	./pkg/data \
	./pkg/data/enterprise/bootstrap \
	./pkg/enterprise/biz \
	./pkg/enterprise/data \
	./pkg/oss \
	./pkg/otel/exporters/apprunnerlog \
	./pkg/plugin \
	./pkg/plugin-credential/handler \
	./pkg/plugin-manager/biz \
	./pkg/plugin-manager/data \
	./pkg/plugin-manager/service \
	./pkg/plugin/dr \
	./pkg/workspace

.PHONY: test-db
test-db:
	cd $(SERVER_DIR) && go test -tags=action -count=1 -timeout=10m $(DB_TEST_PKGS)

.PHONY: test-integration
test-integration:
	bash $(MAKE_RULES)/test-integration.sh

.PHONY: test-upgrade
test-upgrade:
	bash $(MAKE_RULES)/test-upgrade.sh

.PHONY: migration migration-check
migration:
	bash $(MAKE_RULES)/migration.sh generate -db '$(or $(DB),enterprise)' -name '$(NAME)' $(ARGS)

migration-check:
	bash $(MAKE_RULES)/migration.sh check -replay $(if $(BASE),-base '$(BASE)')

# make migrate-up|migrate-check|migrate-status [DB=enterprise|audit]
migrate-%:
	cd $(SERVER_DIR) && go run ./cmd/$(or $(DB),enterprise) migrate $* -conf hack/configs/$(or $(DB),enterprise)/config.yaml

.PHONY: run
run:
	cd $(SERVER_DIR) && $(MAKE_RULES)/run.sh $(WHAT)

.PHONY: codegen
codegen:
	cd $(SERVER_DIR) && go mod download k8s.io/code-generator
	cd $(SERVER_DIR) && ./hack/code-gen/update_codegen.sh

.PHONY: plugin-build-base
plugin-build-base:
	cd $(SERVER_DIR) && $(MAKE_RULES)/plugin-build-base.sh $(REPO) $(NAME)

release:
	cd $(SERVER_DIR) && $(MAKE_RULES)/release.sh $(WHAT)

lint:
	cd $(SERVER_DIR) && golangci-lint run -c hack/configs/golangci-lint.yaml

# curl --proto '=https' --tlsv1.2 -fL -o ocb https://github.com/open-telemetry/opentelemetry-collector-releases/releases/download/cmd%2Fbuilder%2Fv0.140.0/ocb_0.140.0_darwin_arm64 && chmod +x ocb
.PHONY: generate-collector
generate-collector:
	cd $(SERVER_DIR) && ./ocb --config=hack/configs/collector/build-config.yaml --skip-compilation
	cd $(SERVER_DIR) && rm cmd/collector/go.mod cmd/collector/go.sum cmd/collector/main_others.go
