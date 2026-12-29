package jws

// Distinct aud values isolate signed-blob uses that share the HS256 key-set.
const (
	AudStateEnvelope            = "api.sso.state_envelope"
	AudExternalSubjectAssertion = "api.device_flow.external_subject_assertion"
	AudApprovalGrant            = "api.device_flow.approval_grant"
	AudAppRunnerControlToken    = "appdeploy.app_runner.control_token"
	AudAppRunnerRuntimeIdentity = "appdeploy.app_runner.runtime_identity"
	AudWebAppPassportPrefix     = "appdeploy-webapp:"
)
