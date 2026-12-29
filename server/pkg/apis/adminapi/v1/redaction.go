package v1

// Redact keeps credential submissions and directory searches out of RPC logs, including debug logs.
func (*SubmitModelCredentialJobReq) Redact() string  { return "model credential job submission" }
func (*SubmitToolCredentialJobReq) Redact() string   { return "tool credential job submission" }
func (*ListEnterpriseCredentialsReq) Redact() string { return "enterprise credential directory search" }
