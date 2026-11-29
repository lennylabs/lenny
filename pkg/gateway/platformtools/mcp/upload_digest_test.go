// SPDX-License-Identifier: MIT

package mcp_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/lennylabs/lenny/pkg/gateway/platformtools/mcp"
)

// TestToolCallsRefuseUploadTokenDigest pins that no tool takes
// uploadTokenDigest: a call whose arguments carry it, in any case, is
// refused with VALIDATION_ERROR naming the field before the handler runs,
// over the HTTP tools/call path and DispatchTool alike, so a parent runtime
// cannot set a child's digest; a call without it reaches the handler.
//
// spec: §7.1 (Normal Flow)
func TestToolCallsRefuseUploadTokenDigest(t *testing.T) {
	ran := 0
	s := mcp.NewServer()
	s.RegisterTool(mcp.Tool{Name: "lenny/delegate_task", InputSchema: json.RawMessage(`{}`)},
		func(context.Context, json.RawMessage) (mcp.ToolResult, error) {
			ran++
			return mcp.ToolResult{Content: []mcp.ToolContent{{Type: "text", Text: "ok"}}}, nil
		})

	for _, key := range []string{"uploadTokenDigest", "UploadTokenDigest", "uploadtokendigest"} {
		args := `{"target":"r","` + key + `":"` + strings.Repeat("a", 64) + `"}`
		resp := rpc(t, s.Handler(),
			`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lenny/delegate_task","arguments":`+args+`}}`)
		result, _ := resp["result"].(map[string]any)
		raw, _ := json.Marshal(result)
		if result["isError"] != true || !strings.Contains(string(raw), "VALIDATION_ERROR") || !strings.Contains(string(raw), "uploadTokenDigest") {
			t.Errorf("%s over HTTP: result = %s, want VALIDATION_ERROR naming uploadTokenDigest", key, raw)
		}
		res, ok, err := s.DispatchTool(context.Background(), "lenny/delegate_task", json.RawMessage(args))
		blob, _ := json.Marshal(res)
		if !ok || err != nil || !res.IsError || !strings.Contains(string(blob), "VALIDATION_ERROR") {
			t.Errorf("%s over DispatchTool: res=%+v ok=%v err=%v", key, res, ok, err)
		}
	}
	if ran != 0 {
		t.Fatalf("the handler ran %d times for refused calls", ran)
	}
	res, ok, err := s.DispatchTool(context.Background(), "lenny/delegate_task", json.RawMessage(`{"target":"r"}`))
	if !ok || err != nil || res.IsError || ran != 1 {
		t.Fatalf("a call without the field: res=%+v ok=%v err=%v ran=%d", res, ok, err, ran)
	}
}
