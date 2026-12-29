package apprunner

import (
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
)

// Two walks over the same request: collect* covers the whole input tree
// because the Python side resolves every nested descriptor, while claim*
// covers only the file variables the policy declares, mirroring what dify
// validates.

const (
	localFileTransfer  = "local_file"
	remoteFileTransfer = "remote_url"
	toolFileTransfer   = "tool_file"
)

var supportedFileTypes = map[string]struct{}{
	"audio":    {},
	"custom":   {},
	"document": {},
	"image":    {},
	"video":    {},
}

// runFileClaim is one file a request named, kept by the pass that reads the
// request so the pass that reads the grant can hold the stored file to it.
type runFileClaim struct {
	id       string
	fileType string
	// tool marks a file the app produced for itself. Dify exempts it from the
	// upload rules, which only govern what a caller may hand in.
	tool  bool
	rules appdeploy.FileUploadRules
}

// runFileDescriptor is one file mapping the request named, read once for both
// the grant it needs and the rules it is held to.
type runFileDescriptor struct {
	ref      enterpriseclient.RunFileRef // zero for a remote_url the graph fetches itself
	fileType string
	transfer string
}

func (d runFileDescriptor) needsGrant() bool {
	return d.ref.ID != ""
}

// claimRunFiles is the half of dify's file check that needs nothing but the
// request: which variable may hold a file, how many, and whether the declared
// type and transfer method are allowed. A revision that froze no policy is
// left unchecked. See api/factories/file_factory and
// api/core/app/apps/base_app_generator.py.
func claimRunFiles(policy *appdeploy.FilePolicy, inputs map[string]any, sysFiles []any) ([]runFileClaim, error) {
	if policy == nil {
		return nil, nil
	}
	claims, err := claimSystemFiles(policy, sysFiles)
	if err != nil {
		return nil, err
	}
	return claimInputFiles(policy, inputs, claims)
}

func claimSystemFiles(policy *appdeploy.FilePolicy, files []any) ([]runFileClaim, error) {
	if len(files) == 0 {
		return nil, nil
	}
	rules := policy.Rules()
	var claims []runFileClaim
	images := 0
	for _, file := range files {
		mapping, ok := file.(map[string]any)
		if !ok {
			continue
		}
		descriptor, isFile, err := parseRunFile(mapping)
		if err != nil {
			return nil, err
		}
		if !isFile {
			continue
		}
		claim, err := claimFile(descriptor, rules)
		if err != nil {
			return nil, err
		}
		if claim.fileType == appdeploy.FileTypeImage {
			images++
		}
		claims = append(claims, claim)
	}
	if policy.NumberLimits > 0 && len(claims) > policy.NumberLimits {
		return nil, newRunError(RunFailureInvalidRequest, "too many files", nil)
	}
	if images > policy.ImageNumberLimits {
		return nil, newRunError(RunFailureInvalidRequest, "too many image files", nil)
	}
	return claims, nil
}

func claimInputFiles(
	policy *appdeploy.FilePolicy,
	inputs map[string]any,
	claims []runFileClaim,
) ([]runFileClaim, error) {
	for name, value := range inputs {
		variable, ok := policy.FileVariable(name)
		if !ok {
			if err := refuseFileUnderPlainVariable(policy, name, value); err != nil {
				return nil, err
			}
			continue
		}
		mappings, err := fileVariableMappings(variable, value)
		if err != nil {
			return nil, err
		}
		rules := variable.Rules()
		for _, mapping := range mappings {
			descriptor, isFile, err := parseRunFile(mapping)
			if err != nil {
				return nil, err
			}
			if !isFile {
				continue
			}
			claim, err := claimFile(descriptor, rules)
			if err != nil {
				return nil, err
			}
			claims = append(claims, claim)
		}
	}
	return claims, nil
}

// refuseFileUnderPlainVariable mirrors dify's invalid-input-type check. A name
// the input form never declared is left alone: dify drops such a name before
// it ever looks for a file in it.
func refuseFileUnderPlainVariable(policy *appdeploy.FilePolicy, name string, value any) error {
	if !policy.DeclaresPlainVariable(name) {
		return nil
	}
	switch value := value.(type) {
	case map[string]any:
		return newRunError(RunFailureInvalidRequest, "input variable cannot hold a file", nil)
	case []any:
		for _, item := range value {
			if _, ok := item.(map[string]any); ok {
				return newRunError(RunFailureInvalidRequest, "input variable cannot hold a file", nil)
			}
		}
	}
	return nil
}

// fileVariableMappings reads the value a file variable was given the way dify
// reads it: a file variable takes one file and a file-list variable takes a
// list no longer than the length it declares. A value that is neither is left
// to the graph, which is where dify's own coercion would report it.
func fileVariableMappings(variable appdeploy.FileVariablePolicy, value any) ([]map[string]any, error) {
	if !variable.List {
		switch value := value.(type) {
		case map[string]any:
			return []map[string]any{value}, nil
		case []any:
			return nil, newRunError(RunFailureInvalidRequest, "file input takes a single file", nil)
		default:
			return nil, nil
		}
	}
	items, ok := value.([]any)
	if !ok {
		if _, isMapping := value.(map[string]any); isMapping {
			return nil, newRunError(RunFailureInvalidRequest, "file list input takes a list of files", nil)
		}
		return nil, nil
	}
	if variable.MaxLength > 0 && len(items) > variable.MaxLength {
		return nil, newRunError(RunFailureInvalidRequest, "too many files for a file list input", nil)
	}
	mappings := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if mapping, ok := item.(map[string]any); ok {
			mappings = append(mappings, mapping)
		}
	}
	return mappings, nil
}

// claimFile checks one descriptor against the rules.
func claimFile(file runFileDescriptor, rules appdeploy.FileUploadRules) (runFileClaim, error) {
	if file.transfer == toolFileTransfer {
		return runFileClaim{id: file.ref.ID, fileType: file.fileType, tool: true}, nil
	}
	if !rules.AllowsType(file.fileType) {
		return runFileClaim{}, newRunError(RunFailureInvalidRequest, "file type is not allowed", nil)
	}
	if !rules.AllowsMethod(file.fileType, file.transfer) {
		return runFileClaim{}, newRunError(RunFailureInvalidRequest, "file transfer method is not allowed", nil)
	}
	return runFileClaim{id: file.ref.ID, fileType: file.fileType, rules: rules}, nil
}

func checkStoredRunFiles(
	claims []runFileClaim,
	files enterpriseclient.RunFileContext,
	strictTypes bool,
) error {
	if len(claims) == 0 {
		return nil
	}
	stored := make(map[string]enterpriseclient.RunFile, len(files.Files))
	for _, file := range files.Files {
		stored[file.ID] = file
	}
	for _, claim := range claims {
		file, ok := stored[claim.id]
		if !ok || claim.tool {
			continue
		}
		if strictTypes && claim.fileType != appdeploy.FileTypeCustom &&
			appdeploy.StandardizeFileType(file.Extension, file.MIMEType) != claim.fileType {
			return newRunError(RunFailureInvalidRequest, "declared file type does not match the file", nil)
		}
		if !claim.rules.AllowsStored(claim.fileType, file.Extension) {
			return newRunError(RunFailureInvalidRequest, "file extension is not allowed", nil)
		}
	}
	return nil
}

// strictFileTypes reports whether the run is one dify holds to the file type
// it detects rather than the one the caller declared, which it does for a
// workflow reached over the service api and nowhere else.
func strictFileTypes(prepared PreparedRevision, req WorkflowRunRequest) bool {
	return prepared.Kind == appdeploy.KindWorkflow &&
		req.Attribution.invokeFrom == runtimeidentity.InvokeFromServiceAPI
}

func collectRunFiles(value any, refs *[]enterpriseclient.RunFileRef, seen map[string]struct{}) error {
	switch value := value.(type) {
	case map[string]any:
		file, isFile, err := parseRunFile(value)
		if err != nil {
			return err
		}
		if isFile {
			if !file.needsGrant() {
				return nil
			}
			if _, exists := seen[file.ref.ID]; !exists {
				*refs = append(*refs, file.ref)
				seen[file.ref.ID] = struct{}{}
			}
			return nil
		}
		for _, item := range value {
			if err := collectRunFiles(item, refs, seen); err != nil {
				return err
			}
		}
	case []any:
		for _, item := range value {
			if err := collectRunFiles(item, refs, seen); err != nil {
				return err
			}
		}
	}
	return nil
}

// parseRunFile answers whether the mapping is a file descriptor: a mapping
// that names no transfer method is not a file at all, and dify drops it
// instead of refusing the run. A remote_url descriptor carrying its own URL
// is Dify's direct-fetch shape and needs no grant.
func parseRunFile(value map[string]any) (runFileDescriptor, bool, error) {
	rawTransfer, ok := value["transfer_method"]
	if !ok {
		return runFileDescriptor{}, false, nil
	}
	transfer, ok := rawTransfer.(string)
	if !ok {
		return runFileDescriptor{}, false, newRunError(RunFailureInvalidRequest, "unsupported file transfer_method", nil)
	}
	fileType, ok := value["type"].(string)
	if !ok {
		return runFileDescriptor{}, false, newRunError(RunFailureInvalidRequest, "file type is required", nil)
	}
	if _, ok := supportedFileTypes[fileType]; !ok {
		return runFileDescriptor{}, false, newRunError(RunFailureInvalidRequest, "unsupported file type", nil)
	}
	file := runFileDescriptor{fileType: fileType, transfer: transfer}
	switch transfer {
	case localFileTransfer:
		ref, err := uploadFileRef(value)
		if err != nil {
			return runFileDescriptor{}, false, err
		}
		file.ref = ref
	case remoteFileTransfer:
		if url, ok := value["url"].(string); ok && url != "" {
			return file, true, nil
		}
		if url, ok := value["remote_url"].(string); ok && url != "" {
			return file, true, nil
		}
		ref, err := uploadFileRef(value)
		if err != nil {
			return runFileDescriptor{}, false, err
		}
		file.ref = ref
	case toolFileTransfer:
		fileID, ok := value["tool_file_id"].(string)
		if !ok || uuid.Validate(fileID) != nil {
			return runFileDescriptor{}, false, newRunError(RunFailureInvalidRequest, "invalid tool_file_id", nil)
		}
		file.ref = enterpriseclient.RunFileRef{ID: fileID, Kind: enterpriseclient.RunFileKindTool}
	default:
		return runFileDescriptor{}, false, newRunError(RunFailureInvalidRequest, "unsupported file transfer_method", nil)
	}
	return file, true, nil
}

func uploadFileRef(value map[string]any) (enterpriseclient.RunFileRef, error) {
	fileID, ok := value["upload_file_id"].(string)
	if !ok || uuid.Validate(fileID) != nil {
		return enterpriseclient.RunFileRef{}, newRunError(RunFailureInvalidRequest, "invalid upload_file_id", nil)
	}
	return enterpriseclient.RunFileRef{ID: fileID, Kind: enterpriseclient.RunFileKindUpload}, nil
}
