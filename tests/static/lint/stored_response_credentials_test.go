// SPDX-License-Identifier: MIT

package lint

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/lennylabs/lenny/pkg/gateway/api/pipeline"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/gateway/platformtools/mcp"
	"github.com/lennylabs/lenny/pkg/workspaceplan/vcscred"
	"github.com/lennylabs/lenny/tests/testinfra/storedcredential"
)

// storedResponse names the Go type a stored route's or tool's handler
// encodes as its response, and the opaque parts of it the walk cannot read,
// each with the reason it holds no credential.
type storedResponse struct {
	// typ is the encoded type, or nil for a response the handler builds as
	// a map or as text.
	typ reflect.Type
	// opaque maps the JSON name of each field of type json.RawMessage,
	// map[string]any, or any, or "" for a response built as a map or as
	// text, to the reason it holds no credential.
	opaque map[string]string
}

// storedResponses maps each stored REST route and each tool of the /mcp
// storage allow-list to its response.
var storedResponses = map[string]storedResponse{
	"POST /v1/sessions": {reflect.TypeOf(sessionserver.CreateSessionResponse{}), map[string]string{
		"workspacePlan":          "echoes the workspace plan of the request",
		"runtimeOptions":         "echoes the runtime options of the request",
		"annotations":            "the annotations of a message part of the task record, which the session's own messages carry and the session's read operations return",
		"policyEnforcementState": "the gateway's policy counters of the session (retry and enforcement state), which hold no credential",
	}},
	"POST /v1/environments/{name}/sessions": {reflect.TypeOf(sessionserver.CreateSessionResponse{}), map[string]string{
		"workspacePlan":          "echoes the workspace plan of the request",
		"runtimeOptions":         "echoes the runtime options of the request",
		"annotations":            "the annotations of a message part of the task record, which the session's own messages carry and the session's read operations return",
		"policyEnforcementState": "the gateway's policy counters of the session (retry and enforcement state), which hold no credential",
	}},
	"POST /v1/sessions/start": {reflect.TypeOf(sessionserver.CreateSessionResponse{}), map[string]string{
		"workspacePlan":          "echoes the workspace plan of the request",
		"runtimeOptions":         "echoes the runtime options of the request",
		"annotations":            "the annotations of a message part of the task record, which the session's own messages carry and the session's read operations return",
		"policyEnforcementState": "the gateway's policy counters of the session (retry and enforcement state), which hold no credential",
	}},
	"POST /v1/sessions/{id}/finalize": {reflect.TypeOf(sessionserver.SessionResponse{}), map[string]string{
		"workspacePlan":          "echoes the workspace plan of the request",
		"runtimeOptions":         "echoes the runtime options of the request",
		"annotations":            "the annotations of a message part of the task record, which the session's own messages carry and the session's read operations return",
		"policyEnforcementState": "the gateway's policy counters of the session (retry and enforcement state), which hold no credential",
	}},
	"POST /v1/sessions/{id}/start": {reflect.TypeOf(sessionserver.SessionResponse{}), map[string]string{
		"workspacePlan":          "echoes the workspace plan of the request",
		"runtimeOptions":         "echoes the runtime options of the request",
		"annotations":            "the annotations of a message part of the task record, which the session's own messages carry and the session's read operations return",
		"policyEnforcementState": "the gateway's policy counters of the session (retry and enforcement state), which hold no credential",
	}},
	"POST /v1/sessions/{id}/resume": {reflect.TypeOf(sessionserver.SessionResponse{}), map[string]string{
		"workspacePlan":          "echoes the workspace plan of the request",
		"runtimeOptions":         "echoes the runtime options of the request",
		"annotations":            "the annotations of a message part of the task record, which the session's own messages carry and the session's read operations return",
		"policyEnforcementState": "the gateway's policy counters of the session (retry and enforcement state), which hold no credential",
	}},
	"POST /v1/sessions/{id}/derive": {reflect.TypeOf(sessionserver.DeriveResponse{}), map[string]string{
		"workspacePlan":          "echoes the workspace plan of the request",
		"runtimeOptions":         "echoes the runtime options of the request",
		"annotations":            "the annotations of a message part of the task record, which the session's own messages carry and the session's read operations return",
		"policyEnforcementState": "the gateway's policy counters of the session (retry and enforcement state), which hold no credential",
	}},
	"POST /v1/sessions/{id}/tool-use/{toolCallId}/approve": {nil, map[string]string{
		"": "a map of the interaction's id, phase, and resolution time (resolveInteraction in pkg/gateway/platformtools)",
	}},
	"POST /v1/sessions/{id}/tool-use/{toolCallId}/deny": {nil, map[string]string{
		"": "a map of the interaction's id, phase, and resolution time (resolveInteraction in pkg/gateway/platformtools)",
	}},
	"lenny/create_session": {nil, map[string]string{
		"": "text of the session id and state; the tool keeps the upload secret on the replica",
	}},
	"lenny/create_and_start_session": {nil, map[string]string{
		"": "text of the session envelope the shared create-and-start service returns, which carries no upload secret",
	}},
	"lenny/delegate_task": {nil, map[string]string{
		"": "text of the child session's handle and state",
	}},
}

// credentialTypes are the Go types that hold a credential, which no stored
// response type may contain.
var credentialTypes = []reflect.Type{reflect.TypeOf(vcscred.Credential{})}

var (
	rawMessageType = reflect.TypeOf(json.RawMessage(nil))
	anyType        = reflect.TypeOf((*any)(nil)).Elem()
)

// TestNoStoredResponseTypeCarriesACredential checks that every stored REST
// route and every tool of the /mcp storage allow-list has an entry in
// storedResponses, and walks each response type recursively: a JSON field
// whose name marks a credential, a field whose type holds a credential, and
// an opaque field the entry does not list fail the test.
//
// spec: §11.5 (Idempotency)
func TestNoStoredResponseTypeCarriesACredential(t *testing.T) {
	stored := append([]string(nil), pipeline.StoredRoutes...)
	for tool := range mcp.StoredTools {
		stored = append(stored, tool)
	}
	sort.Strings(stored)
	for _, route := range stored {
		resp, ok := storedResponses[route]
		if !ok {
			t.Errorf("stored route %q has no entry in storedResponses; add its response type", route)
			continue
		}
		if resp.typ == nil {
			if resp.opaque[""] == "" {
				t.Errorf("stored route %q has no response type and no reason its body holds no credential", route)
			}
			continue
		}
		for _, f := range walkCredentialFields(resp.typ, "", map[reflect.Type]bool{}) {
			if _, listed := resp.opaque[f.name]; f.opaque && listed {
				continue
			}
			t.Errorf("stored route %q: %s", route, f.problem)
		}
	}
	for route := range storedResponses {
		if !containsString(stored, route) {
			t.Errorf("storedResponses lists %q, which is not a stored route", route)
		}
	}
}

// fieldProblem is one finding of the walk: the JSON name of the field, and
// whether it is opaque rather than a credential.
type fieldProblem struct {
	name    string
	opaque  bool
	problem string
}

// walkCredentialFields walks the exported, JSON-encoded fields of t and
// returns each field whose JSON name marks a credential, whose type is a
// credential type, or whose type the walk cannot read.
func walkCredentialFields(t reflect.Type, path string, seen map[reflect.Type]bool) []fieldProblem {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
		if t == rawMessageType {
			break
		}
		t = t.Elem()
	}
	for _, c := range credentialTypes {
		if t == c {
			return []fieldProblem{{name: path, problem: "field " + path + " has the credential type " + t.String()}}
		}
	}
	if t.Kind() != reflect.Struct || seen[t] {
		return nil
	}
	seen[t] = true
	defer delete(seen, t)
	var out []fieldProblem
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name, skip := jsonName(f)
		if skip {
			continue
		}
		if f.Anonymous && name == "" {
			out = append(out, walkCredentialFields(f.Type, path, seen)...)
			continue
		}
		if name == "" {
			name = f.Name
		}
		if storedcredential.IsCredentialName(name) {
			out = append(out, fieldProblem{name: name, problem: "field " + name + " is named as a credential"})
		}
		ft := f.Type
		if ft == rawMessageType || ft == anyType || (ft.Kind() == reflect.Map && ft.Elem() == anyType) {
			out = append(out, fieldProblem{name: name, opaque: true, problem: "field " + name + " (" + ft.String() + ") is opaque to the walk; list it with the reason it holds no credential"})
			continue
		}
		out = append(out, walkCredentialFields(ft, name, seen)...)
	}
	return out
}

// jsonName returns a field's JSON name, empty for an untagged field, and
// whether encoding/json skips it.
func jsonName(f reflect.StructField) (string, bool) {
	tag := f.Tag.Get("json")
	if tag == "-" {
		return "", true
	}
	name, _, _ := strings.Cut(tag, ",")
	return name, false
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// TestTheStoredCredentialWalkFindsACredentialField checks the walk on
// types built for the test: a field named as a token, a nested credential
// type, and an unlisted opaque field are found, and a plain type passes.
//
// The test checks test tooling and verifies no requirement.
func TestTheStoredCredentialWalkFindsACredentialField(t *testing.T) {
	type nested struct {
		Cred vcscred.Credential `json:"cred"`
	}
	type bad struct {
		UploadToken string          `json:"uploadToken"`
		Inner       *nested         `json:"inner"`
		Blob        json.RawMessage `json:"blob"`
		Skipped     string          `json:"-"`
	}
	type good struct {
		ID    string   `json:"id"`
		Items []string `json:"items"`
	}
	if got := walkCredentialFields(reflect.TypeOf(bad{}), "", map[reflect.Type]bool{}); len(got) != 3 {
		t.Errorf("walk of a type with three findings = %+v", got)
	}
	if got := walkCredentialFields(reflect.TypeOf(good{}), "", map[reflect.Type]bool{}); len(got) != 0 {
		t.Errorf("walk of a plain type = %+v, want none", got)
	}
	if !storedcredential.IsCredentialName("bearerToken") || !storedcredential.IsCredentialName("presignedUrl") || storedcredential.IsCredentialName("tokenCount") {
		t.Error("the credential name rule misclassified a name")
	}
}
