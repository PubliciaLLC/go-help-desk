// Package apierr writes the API's one HTTP error envelope:
//
//	{"error":{"code":"...","message":"..."}}
//
// served as application/json. Every layer that refuses a request over HTTP
// (the handlers, the authentication middleware, the router's 404 and 405)
// writes it here, so a client has a single shape to parse. It imports nothing
// from the application, so any layer can use it.
package apierr

import (
	"encoding/json"
	"net/http"
)

type envelope struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// Write answers with status and the envelope for code and message.
func Write(w http.ResponseWriter, status int, code, message string) {
	var body envelope
	body.Error.Code = code
	body.Error.Message = message
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
