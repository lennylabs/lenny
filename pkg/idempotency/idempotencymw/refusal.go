// SPDX-License-Identifier: MIT

package idempotencymw

import (
	"encoding/json"
	"net/http"
)

// clearable403Codes are the 403 codes of the checks whose refusal can clear
// before the key's record expires: the creating-caller check (FORBIDDEN),
// the user-invalidation gate (USER_INVALIDATED), and the Article 18
// restriction (ERASURE_IN_PROGRESS).
var clearable403Codes = map[string]bool{
	"FORBIDDEN":           true,
	"USER_INVALIDATED":    true,
	"ERASURE_IN_PROGRESS": true,
}

// operationNotPermittedCode is the refusal of the operation check of a
// narrowed request, whatever its status.
const operationNotPermittedCode = "OPERATION_NOT_PERMITTED_FOR_RESOURCE"

// refusalCanClear reports whether a response is a refusal whose condition
// can clear, which the middleware does not store: a 403 whose code
// clearable403Codes holds, an operationNotPermittedCode refusal at any
// status, and a 429 whose code is QUOTA_EXCEEDED. It reads the code of the
// §15.1 error envelope; a body that is not an envelope is not such a
// refusal.
//
// spec: §11.5 (Idempotency)
func refusalCanClear(status int, body []byte) bool {
	if status < http.StatusBadRequest {
		return false
	}
	var env struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &env) != nil {
		return false
	}
	code := env.Error.Code
	switch {
	case code == operationNotPermittedCode:
		return true
	case status == http.StatusForbidden:
		return clearable403Codes[code]
	case status == http.StatusTooManyRequests:
		return code == "QUOTA_EXCEEDED"
	default:
		return false
	}
}
