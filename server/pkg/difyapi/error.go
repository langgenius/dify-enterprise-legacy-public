// Package difyapi renders the failure envelope Dify's API answers with. The
// gateway, the app runner and the enterprise service API all answer requests a
// Dify client sent, so all three answer failures in the one shape that client
// already parses.
package difyapi

import (
	"encoding/json"
	"net/http"
)

// Error is the body of a failed Dify API call (dify libs/external_api.py). The
// HTTP status is repeated here because Dify's clients read it from the body.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Status  int    `json:"status"`
}

// WriteError answers with the Dify failure envelope. Status is a parameter
// rather than a field of a caller-built body so it cannot be left unset.
func WriteError(w http.ResponseWriter, status int, code, message string) error {
	body, _ := json.Marshal(Error{Code: code, Message: message, Status: status})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, err := w.Write(body)
	return err
}

// WriteBearerError answers as WriteError does and adds to a 401 the challenge
// Dify attaches. Only an endpoint that actually accepts a Dify API token may
// use it: naming a scheme the server does not implement sends the caller off to
// refresh a credential that was never the problem.
func WriteBearerError(w http.ResponseWriter, status int, code, message string) error {
	if status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", `Bearer realm="api"`)
	}
	return WriteError(w, status, code, message)
}
