package appdeploy_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

// The cases mirror dify's is_file_valid_with_config, split over the two halves
// of the check: what the request declares and what the stored file turns out
// to be. See api/factories/file_factory/validation.py.
func TestFileUploadRulesAllowsType(t *testing.T) {
	tests := map[string]struct {
		rules       appdeploy.FileUploadRules
		fileType    string
		wantAllowed bool
	}{
		"no type list allows every type": {
			rules:       appdeploy.FileUploadRules{},
			fileType:    appdeploy.FileTypeVideo,
			wantAllowed: true,
		},
		"a listed type is allowed": {
			rules:       appdeploy.FileUploadRules{Types: []string{"image", "document"}},
			fileType:    appdeploy.FileTypeDocument,
			wantAllowed: true,
		},
		"an unlisted type is refused": {
			rules:       appdeploy.FileUploadRules{Types: []string{"image"}},
			fileType:    appdeploy.FileTypeAudio,
			wantAllowed: false,
		},
		"an unlisted type falls into the custom bucket when custom is allowed": {
			rules:       appdeploy.FileUploadRules{Types: []string{"image", "custom"}},
			fileType:    appdeploy.FileTypeAudio,
			wantAllowed: true,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.wantAllowed, test.rules.AllowsType(test.fileType))
		})
	}
}

func TestFileUploadRulesAllowsMethod(t *testing.T) {
	tests := map[string]struct {
		rules       appdeploy.FileUploadRules
		fileType    string
		transfer    string
		wantAllowed bool
	}{
		"no method list allows every transfer method": {
			rules:       appdeploy.FileUploadRules{},
			fileType:    appdeploy.FileTypeDocument,
			transfer:    "remote_url",
			wantAllowed: true,
		},
		"a listed method is allowed": {
			rules:       appdeploy.FileUploadRules{Methods: []string{"local_file"}},
			fileType:    appdeploy.FileTypeDocument,
			transfer:    "local_file",
			wantAllowed: true,
		},
		"an unlisted method is refused": {
			rules:       appdeploy.FileUploadRules{Methods: []string{"local_file"}},
			fileType:    appdeploy.FileTypeDocument,
			transfer:    "remote_url",
			wantAllowed: false,
		},
		"an image answers to the image methods": {
			rules:       appdeploy.FileUploadRules{Methods: []string{"local_file"}, ImageMethods: []string{"local_file"}},
			fileType:    appdeploy.FileTypeImage,
			transfer:    "remote_url",
			wantAllowed: false,
		},
		"a file variable never restricts an image's method": {
			rules:       appdeploy.FileUploadRules{Methods: []string{"local_file"}},
			fileType:    appdeploy.FileTypeImage,
			transfer:    "remote_url",
			wantAllowed: true,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.wantAllowed, test.rules.AllowsMethod(test.fileType, test.transfer))
		})
	}
}

func TestFileUploadRulesAllowsStored(t *testing.T) {
	tests := map[string]struct {
		rules       appdeploy.FileUploadRules
		fileType    string
		extension   string
		wantAllowed bool
	}{
		"a file outside the custom bucket is not asked for its extension": {
			rules:       appdeploy.FileUploadRules{Types: []string{"image"}, Extensions: []string{".png"}},
			fileType:    appdeploy.FileTypeImage,
			extension:   ".exe",
			wantAllowed: true,
		},
		"a custom file matches the whitelist without regard to case or dot": {
			rules:       appdeploy.FileUploadRules{Types: []string{"custom"}, Extensions: []string{"ZIP"}},
			fileType:    appdeploy.FileTypeCustom,
			extension:   ".zip",
			wantAllowed: true,
		},
		"a custom file outside the whitelist is refused": {
			rules:       appdeploy.FileUploadRules{Types: []string{"custom"}, Extensions: []string{".zip"}},
			fileType:    appdeploy.FileTypeCustom,
			extension:   ".tar",
			wantAllowed: false,
		},
		"an empty whitelist refuses the custom bucket outright": {
			rules:       appdeploy.FileUploadRules{Types: []string{"custom"}},
			fileType:    appdeploy.FileTypeCustom,
			extension:   ".zip",
			wantAllowed: false,
		},
		"a custom file with no extension at all is refused": {
			rules:       appdeploy.FileUploadRules{Types: []string{"custom"}, Extensions: []string{".zip"}},
			fileType:    appdeploy.FileTypeCustom,
			extension:   "",
			wantAllowed: false,
		},
		"a type demoted into the custom bucket is held to the whitelist": {
			rules:       appdeploy.FileUploadRules{Types: []string{"image", "custom"}, Extensions: []string{".zip"}},
			fileType:    appdeploy.FileTypeAudio,
			extension:   ".mp3",
			wantAllowed: false,
		},
		"a custom file is held to the whitelist even when every type is allowed": {
			rules:       appdeploy.FileUploadRules{Extensions: []string{".zip"}},
			fileType:    appdeploy.FileTypeCustom,
			extension:   ".tar",
			wantAllowed: false,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.wantAllowed, test.rules.AllowsStored(test.fileType, test.extension))
		})
	}
}

func TestFilePolicyLooksUpDeclaredVariables(t *testing.T) {
	policy := &appdeploy.FilePolicy{
		FileVariables:  []appdeploy.FileVariablePolicy{{Name: "attachments", List: true, MaxLength: 3}},
		PlainVariables: []string{"topic"},
	}

	variable, ok := policy.FileVariable("attachments")
	require.True(t, ok)
	require.Equal(t, 3, variable.MaxLength)
	require.True(t, policy.DeclaresPlainVariable("topic"))

	_, ok = policy.FileVariable("topic")
	require.False(t, ok)
	require.False(t, policy.DeclaresPlainVariable("attachments"))
	require.False(t, policy.DeclaresPlainVariable("undeclared"))

	var missing *appdeploy.FilePolicy
	_, ok = missing.FileVariable("attachments")
	require.False(t, ok)
	require.False(t, missing.DeclaresPlainVariable("topic"))
}

func TestStandardizeFileType(t *testing.T) {
	tests := map[string]struct {
		extension string
		mimeType  string
		want      string
	}{
		"a known extension wins over the mime type": {
			extension: ".PNG",
			mimeType:  "application/octet-stream",
			want:      appdeploy.FileTypeImage,
		},
		"an extension without a dot still resolves": {
			extension: "mp3",
			want:      appdeploy.FileTypeAudio,
		},
		"a document extension resolves": {
			extension: ".docx",
			want:      appdeploy.FileTypeDocument,
		},
		"an unknown extension falls back to the mime type": {
			extension: ".bin",
			mimeType:  "video/mp4",
			want:      appdeploy.FileTypeVideo,
		},
		"a mime type carrying parameters is still matched": {
			mimeType: "text/plain; charset=utf-8",
			want:     appdeploy.FileTypeDocument,
		},
		"an office mime prefix reads as a document": {
			mimeType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
			want:     appdeploy.FileTypeDocument,
		},
		"an unknown extension and mime type read as custom": {
			extension: ".exe",
			mimeType:  "application/x-msdownload",
			want:      appdeploy.FileTypeCustom,
		},
		"nothing at all reads as custom": {
			want: appdeploy.FileTypeCustom,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.want, appdeploy.StandardizeFileType(test.extension, test.mimeType))
		})
	}
}
