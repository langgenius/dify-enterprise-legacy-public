// Package oauthtoken owns reads + idempotent state changes against the
// dify_db.oauth_access_tokens table. The table itself is migrated by
// dify/api Alembic (revision d4a5e1f3c9b7); ent code-generates query
// bindings against it via Skip:true. Real auth resolution (HTTP handler
// + cache orchestration) lives in pkg/enterprise/service.
package oauthtoken

import "github.com/google/wire"

var ProviderSet = wire.NewSet(NewRepo, NewCache)
