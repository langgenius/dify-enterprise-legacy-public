package workflow

import "github.com/google/wire"

var ProviderSet = wire.NewSet(
	NewWorkflowRepo,
	NewWorkflowUsecase,
	ProvidePublishedReader,
)

func ProvidePublishedReader(workflows WorkflowUsecase) PublishedReader {
	return workflows
}
