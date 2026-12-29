package appdeploy

import "strings"

// The file types a run may declare, as dify names them.
const (
	FileTypeImage    = "image"
	FileTypeDocument = "document"
	FileTypeAudio    = "audio"
	FileTypeVideo    = "video"
	FileTypeCustom   = "custom"
)

// FilePolicy is what an app's DSL allows a run to attach, frozen at deploy
// time so a run never has to read the DSL back. A nil policy is a revision
// deployed before the policy existed and is checked by nobody.
type FilePolicy struct {
	// Enabled mirrors features.file_upload.enabled, which governs the run's
	// system files only: a file input variable is configured on its own.
	Enabled           bool                 `json:"enabled"`
	NumberLimits      int                  `json:"number_limits,omitempty"`
	ImageNumberLimits int                  `json:"image_number_limits,omitempty"`
	AllowedTypes      []string             `json:"allowed_file_types,omitempty"`
	AllowedExtensions []string             `json:"allowed_file_extensions,omitempty"`
	AllowedMethods    []string             `json:"allowed_file_upload_methods,omitempty"`
	FileVariables     []FileVariablePolicy `json:"file_variables,omitempty"`
	// PlainVariables are the declared input variables that may not hold a file
	// at all. Dify refuses a run that puts a file mapping under one of them,
	// while an undeclared name is dropped rather than refused, so a variable
	// missing from both lists is left alone.
	PlainVariables []string `json:"plain_variables,omitempty"`
}

// FileVariablePolicy is one start-node file or file-list input variable.
type FileVariablePolicy struct {
	Name              string   `json:"name"`
	List              bool     `json:"list,omitempty"`
	MaxLength         int      `json:"max_length,omitempty"`
	AllowedTypes      []string `json:"allowed_file_types,omitempty"`
	AllowedExtensions []string `json:"allowed_file_extensions,omitempty"`
	AllowedMethods    []string `json:"allowed_file_upload_methods,omitempty"`
}

// FileUploadRules is the allow lists a file is measured against. The app-level
// policy states one set for the run's system files and every file variable
// states its own.
type FileUploadRules struct {
	Types      []string
	Extensions []string
	Methods    []string
	// ImageMethods are the methods an image may arrive by. Dify keeps them in
	// a separate image config that only the app-level feature builds, so a
	// file variable leaves them empty and never restricts an image's method.
	ImageMethods []string
}

func (p *FilePolicy) Rules() FileUploadRules {
	if p == nil {
		return FileUploadRules{}
	}
	return FileUploadRules{
		Types:        p.AllowedTypes,
		Extensions:   p.AllowedExtensions,
		Methods:      p.AllowedMethods,
		ImageMethods: p.AllowedMethods,
	}
}

func (v FileVariablePolicy) Rules() FileUploadRules {
	return FileUploadRules{Types: v.AllowedTypes, Extensions: v.AllowedExtensions, Methods: v.AllowedMethods}
}

// FileVariable returns the file variable declared under the name.
func (p *FilePolicy) FileVariable(name string) (FileVariablePolicy, bool) {
	if p == nil {
		return FileVariablePolicy{}, false
	}
	for _, variable := range p.FileVariables {
		if variable.Name == name {
			return variable, true
		}
	}
	return FileVariablePolicy{}, false
}

// DeclaresPlainVariable reports whether the name is declared as an input that
// cannot hold a file.
func (p *FilePolicy) DeclaresPlainVariable(name string) bool {
	if p == nil {
		return false
	}
	for _, variable := range p.PlainVariables {
		if variable == name {
			return true
		}
	}
	return false
}

// AllowsType reports whether a file the request declares as this type is one
// the rules accept. An empty list allows every type, and a type outside the
// list still passes when custom is allowed, because such a file lands in the
// custom bucket instead of being refused outright.
func (r FileUploadRules) AllowsType(fileType string) bool {
	if len(r.Types) == 0 {
		return true
	}
	for _, allowed := range r.Types {
		if allowed == fileType || allowed == FileTypeCustom {
			return true
		}
	}
	return false
}

// AllowsMethod reports whether a file of this type may arrive by this transfer
// method. An empty list places no restriction.
func (r FileUploadRules) AllowsMethod(fileType, transferMethod string) bool {
	allowed := r.Methods
	if fileType == FileTypeImage {
		allowed = r.ImageMethods
	}
	if len(allowed) == 0 {
		return true
	}
	for _, method := range allowed {
		if method == transferMethod {
			return true
		}
	}
	return false
}

// AllowsStored reports whether the stored file's own extension keeps it
// allowed. Only a file in the custom bucket is asked: the extension list is
// what defines that bucket, and an empty list denies it outright.
func (r FileUploadRules) AllowsStored(fileType, extension string) bool {
	if !r.inCustomBucket(fileType) {
		return true
	}
	normalized := normalizeFileExtension(extension)
	if normalized == "" {
		return false
	}
	for _, allowed := range r.Extensions {
		if normalizeFileExtension(allowed) == normalized {
			return true
		}
	}
	return false
}

func (r FileUploadRules) inCustomBucket(fileType string) bool {
	if fileType == FileTypeCustom || len(r.Types) == 0 {
		return fileType == FileTypeCustom
	}
	for _, allowed := range r.Types {
		if allowed == fileType {
			return false
		}
	}
	return true
}

// fileTypeByExtension mirrors graphon's extension tables. See
// graphon/file/constants.py.
var fileTypeByExtension = map[string]string{
	".jpg": FileTypeImage, ".jpeg": FileTypeImage, ".png": FileTypeImage,
	".webp": FileTypeImage, ".gif": FileTypeImage, ".svg": FileTypeImage,

	".mp4": FileTypeVideo, ".mov": FileTypeVideo, ".mpeg": FileTypeVideo, ".webm": FileTypeVideo,

	".mp3": FileTypeAudio, ".m4a": FileTypeAudio, ".wav": FileTypeAudio,
	".amr": FileTypeAudio, ".mpga": FileTypeAudio,

	".txt": FileTypeDocument, ".markdown": FileTypeDocument, ".md": FileTypeDocument,
	".mdx": FileTypeDocument, ".pdf": FileTypeDocument, ".html": FileTypeDocument,
	".htm": FileTypeDocument, ".xlsx": FileTypeDocument, ".xls": FileTypeDocument,
	".vtt": FileTypeDocument, ".properties": FileTypeDocument, ".doc": FileTypeDocument,
	".docx": FileTypeDocument, ".csv": FileTypeDocument, ".eml": FileTypeDocument,
	".msg": FileTypeDocument, ".ppt": FileTypeDocument, ".pptx": FileTypeDocument,
	".xml": FileTypeDocument, ".epub": FileTypeDocument, ".odt": FileTypeDocument,
}

var documentMIMETypes = map[string]struct{}{
	"application/epub+zip":                    {},
	"application/msword":                      {},
	"application/pdf":                         {},
	"application/dps":                         {},
	"application/et":                          {},
	"application/kswps":                       {},
	"application/vnd.ms-excel":                {},
	"application/vnd.ms-outlook":              {},
	"application/vnd.ms-powerpoint":           {},
	"application/vnd.oasis.opendocument.text": {},
	"message/rfc822":                          {},
}

var documentMIMEPrefixes = []string{
	"application/vnd.openxmlformats-officedocument",
	"application/wps-office",
	"text/",
}

// StandardizeFileType is what a stored file actually is, read from its own
// extension first and its mime type second. See graphon file_factory.py.
func StandardizeFileType(extension, mimeType string) string {
	if fileType, ok := fileTypeByExtension[normalizeFileExtension(extension)]; ok {
		return fileType
	}
	if mimeType == "" {
		return FileTypeCustom
	}
	normalized, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(mimeType)), ";")
	normalized = strings.TrimSpace(normalized)
	for _, fileType := range []string{FileTypeImage, FileTypeVideo, FileTypeAudio} {
		if strings.HasPrefix(normalized, fileType+"/") {
			return fileType
		}
	}
	if _, ok := documentMIMETypes[normalized]; ok {
		return FileTypeDocument
	}
	for _, prefix := range documentMIMEPrefixes {
		if strings.HasPrefix(normalized, prefix) {
			return FileTypeDocument
		}
	}
	return FileTypeCustom
}

func normalizeFileExtension(extension string) string {
	trimmed := strings.ToLower(strings.TrimSpace(extension))
	if trimmed == "" || trimmed == "." {
		return ""
	}
	return "." + strings.TrimPrefix(trimmed, ".")
}
