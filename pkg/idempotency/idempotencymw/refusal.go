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

// uploadTokenCodes are the refusals of the upload credential, which are not
// stored at any status: a caller that predicts the owner's key and sends no
// secret leaves no record behind.
var uploadTokenCodes = map[string]bool{
	"UPLOAD_TOKEN_INVALID":  true,
	"UPLOAD_TOKEN_EXPIRED":  true,
	"UPLOAD_TOKEN_CONSUMED": true,
}

// refusalCanClear reports whether a response is a refusal the middleware
// does not store: any 401 response, whatever its body; an upload-token
// refusal at any status; a 403 whose code clearable403Codes holds; an
// operationNotPermittedCode refusal at any status; and a 429 whose code is
// QUOTA_EXCEEDED. It reads the code of the §15.1 error envelope; a body
// that is not an envelope is not such a refusal, except at 401.
//
// spec: §11.5 (Idempotency)
func refusalCanClear(status int, body []byte) bool {
	if status < http.StatusBadRequest {
		return false
	}
	if status == http.StatusUnauthorized {
		return true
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
	case code == operationNotPermittedCode, uploadTokenCodes[code]:
		return true
	case status == http.StatusForbidden:
		return clearable403Codes[code]
	case status == http.StatusTooManyRequests:
		return code == "QUOTA_EXCEEDED"
	default:
		return false
	}
}

// jsonRPCToolError reports whether a response is a JSON-RPC response to a
// tool call that ended in an error: an MCP result with isError set, or a
// JSON-RPC error. The MCP server answers both with HTTP 200, so a JSON-RPC
// POST that carries the REST Idempotency-Key header would otherwise store
// the error. A body that is not JSON-RPC 2.0 is not one.
//
// spec: §11.5 (Idempotency)
func jsonRPCToolError(body []byte) bool {
	var resp struct {
		JSONRPC string          `json:"jsonrpc"`
		Error   json.RawMessage `json:"error"`
		Result  struct {
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	if json.Unmarshal(body, &resp) != nil || resp.JSONRPC != "2.0" {
		return false
	}
	return resp.Result.IsError || (len(resp.Error) > 0 && string(resp.Error) != "null")
}
