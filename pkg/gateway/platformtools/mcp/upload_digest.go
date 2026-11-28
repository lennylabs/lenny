// SPDX-License-Identifier: MIT

package mcp

import (
	"context"
	"encoding/json"
	"strings"
)

// uploadDigestArg is the §7.1 field that carries the digest of an upload
// token a client generated. No MCP tool takes it as an argument.
const uploadDigestArg = "uploadTokenDigest"

// refuseUploadDigest wraps a tool handler so that a call whose arguments
// carry uploadTokenDigest is refused with VALIDATION_ERROR naming the field
// before the handler runs. It wraps every registered tool: the edge
// lenny/create_session generates the token and its digest itself, no other
// tool opens an upload phase, and the platform tools that create a child
// session take no digest from the calling runtime.
//
// spec: §7.1 (uploadToken format and security properties) Upload phase
func refuseUploadDigest(h ToolHandler) ToolHandler {
	return func(ctx context.Context, args json.RawMessage) (ToolResult, error) {
		if carriesUploadDigest(args) {
			return ToolResult{}, NewToolError("VALIDATION_ERROR",
				"uploadTokenDigest is not a tool argument",
				map[string]any{"fields": []map[string]string{{"field": uploadDigestArg}}})
		}
		return h(ctx, args)
	}
}

// carriesUploadDigest reports whether args is a JSON object with a
// top-level member named uploadTokenDigest, compared without case, because
// encoding/json matches a struct field's name without case when a handler
// decodes the arguments.
func carriesUploadDigest(args json.RawMessage) bool {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(args, &m); err != nil {
		return false
	}
	for k := range m {
		if strings.EqualFold(k, uploadDigestArg) {
			return true
		}
	}
	return false
}
