// SPDX-License-Identifier: MIT

package lint

import (
	"encoding"
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/lennylabs/lenny/pkg/credential"
	"github.com/lennylabs/lenny/pkg/gateway/api/pipeline"
	"github.com/lennylabs/lenny/pkg/gateway/core/session/sessionserver"
	"github.com/lennylabs/lenny/pkg/gateway/platformtools/mcp"
	"github.com/lennylabs/lenny/pkg/workspaceplan"
	"github.com/lennylabs/lenny/pkg/workspaceplan/gitref"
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
		"workspacePlan":          "the session's stored workspace plan, which the parser keeps free of credentials (no URL userinfo; auth holds a mode and a lease scope) and which GET /v1/sessions/{id} returns to the same caller",
		"runtimeOptions":         "echoes the runtime options of the request",
		"annotations":            "the annotations of a message part of the task record, which the session's own messages carry and the session's read operations return",
		"policyEnforcementState": "the gateway's policy counters of the session (retry and enforcement state), which hold no credential",
	}},
	"POST /v1/environments/{name}/sessions": {reflect.TypeOf(sessionserver.CreateSessionResponse{}), map[string]string{
		"workspacePlan":          "the session's stored workspace plan, which the parser keeps free of credentials (no URL userinfo; auth holds a mode and a lease scope) and which GET /v1/sessions/{id} returns to the same caller",
		"runtimeOptions":         "echoes the runtime options of the request",
		"annotations":            "the annotations of a message part of the task record, which the session's own messages carry and the session's read operations return",
		"policyEnforcementState": "the gateway's policy counters of the session (retry and enforcement state), which hold no credential",
	}},
	"POST /v1/sessions/start": {reflect.TypeOf(sessionserver.CreateSessionResponse{}), map[string]string{
		"workspacePlan":          "the session's stored workspace plan, which the parser keeps free of credentials (no URL userinfo; auth holds a mode and a lease scope) and which GET /v1/sessions/{id} returns to the same caller",
		"runtimeOptions":         "echoes the runtime options of the request",
		"annotations":            "the annotations of a message part of the task record, which the session's own messages carry and the session's read operations return",
		"policyEnforcementState": "the gateway's policy counters of the session (retry and enforcement state), which hold no credential",
	}},
	"POST /v1/sessions/{id}/finalize": {reflect.TypeOf(sessionserver.SessionResponse{}), map[string]string{
		"workspacePlan":          "the session's stored workspace plan, which the parser keeps free of credentials (no URL userinfo; auth holds a mode and a lease scope) and which GET /v1/sessions/{id} returns to the same caller",
		"runtimeOptions":         "echoes the runtime options of the request",
		"annotations":            "the annotations of a message part of the task record, which the session's own messages carry and the session's read operations return",
		"policyEnforcementState": "the gateway's policy counters of the session (retry and enforcement state), which hold no credential",
	}},
	"POST /v1/sessions/{id}/start": {reflect.TypeOf(sessionserver.SessionResponse{}), map[string]string{
		"workspacePlan":          "the session's stored workspace plan, which the parser keeps free of credentials (no URL userinfo; auth holds a mode and a lease scope) and which GET /v1/sessions/{id} returns to the same caller",
		"runtimeOptions":         "echoes the runtime options of the request",
		"annotations":            "the annotations of a message part of the task record, which the session's own messages carry and the session's read operations return",
		"policyEnforcementState": "the gateway's policy counters of the session (retry and enforcement state), which hold no credential",
	}},
	"POST /v1/sessions/{id}/resume": {reflect.TypeOf(sessionserver.SessionResponse{}), map[string]string{
		"workspacePlan":          "the session's stored workspace plan, which the parser keeps free of credentials (no URL userinfo; auth holds a mode and a lease scope) and which GET /v1/sessions/{id} returns to the same caller",
		"runtimeOptions":         "echoes the runtime options of the request",
		"annotations":            "the annotations of a message part of the task record, which the session's own messages carry and the session's read operations return",
		"policyEnforcementState": "the gateway's policy counters of the session (retry and enforcement state), which hold no credential",
	}},
	"POST /v1/sessions/{id}/derive": {reflect.TypeOf(sessionserver.DeriveResponse{}), map[string]string{
		"workspacePlan":          "the session's stored workspace plan, which the parser keeps free of credentials (no URL userinfo; auth holds a mode and a lease scope) and which GET /v1/sessions/{id} returns to the same caller",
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
	"lenny/create_and_start_session": {reflect.TypeOf(sessionserver.CreateSessionResponse{}), map[string]string{
		"workspacePlan":          "the session's stored workspace plan, which the parser keeps free of credentials (no URL userinfo; auth holds a mode and a lease scope) and which GET /v1/sessions/{id} returns to the same caller",
		"runtimeOptions":         "echoes the runtime options of the request",
		"annotations":            "the annotations of a message part of the task record, which the session's own messages carry and the session's read operations return",
		"policyEnforcementState": "the gateway's policy counters of the session (retry and enforcement state), which hold no credential",
	}},
	"lenny/delegate_task": {nil, map[string]string{
		"": "text of the child session's handle and state",
	}},
}

// credentialTypes are the Go types that hold a credential, which no stored
// response type may contain.
var credentialTypes = []reflect.Type{
	reflect.TypeOf(vcscred.Credential{}),
	reflect.TypeOf(credential.MaterializedConfig{}),
	reflect.TypeOf(workspaceplan.VCSCredential{}),
	reflect.TypeOf(gitref.Credential{}),
}

var rawMessageType = reflect.TypeOf(json.RawMessage(nil))

// TestNoStoredResponseTypeCarriesACredential checks that every stored REST
// route and every tool of the /mcp storage allow-list has an entry in
// storedResponses, and walks each response type recursively: a JSON field
// whose name marks a credential, a field whose type holds a credential, and
// an opaque field the entry does not list fail the test. The bodies of the
// stored refusals and the stored headers are not response types of a route;
// the contract test TestNoStoredBodyHoldsACredentialKeyAndOnlyTheAllowListIsStored
// checks the stored bodies by key.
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

// walkCredentialFields walks the JSON-encoded fields of t and returns each
// field whose JSON name marks a credential, whose type is a credential type,
// or whose type the walk cannot read: json.RawMessage, an interface, and a
// type with a JSON or text marshaler of its own, reached through pointers,
// slices, arrays, and map values. An embedded struct is walked whether or
// not its type is exported, as encoding/json encodes its exported fields.
func walkCredentialFields(t reflect.Type, path string, seen map[reflect.Type]bool) []fieldProblem {
	for {
		if credentialType(t) {
			return []fieldProblem{{name: path, problem: "field " + path + " has the credential type " + t.String()}}
		}
		if opaqueType(t) {
			return []fieldProblem{{name: path, opaque: true, problem: "field " + path + " (" + t.String() + ") is opaque to the walk; list it with the reason it holds no credential"}}
		}
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
			t = t.Elem()
			continue
		}
		break
	}
	if t.Kind() != reflect.Struct || seen[t] {
		return nil
	}
	seen[t] = true
	defer delete(seen, t)
	var out []fieldProblem
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name, skip := jsonName(f)
		if skip {
			continue
		}
		if f.Anonymous && name == "" {
			ft := f.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct && (f.IsExported() || f.Type.Kind() != reflect.Pointer) {
				out = append(out, walkCredentialFields(f.Type, path, seen)...)
				continue
			}
		}
		if !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		if storedcredential.IsCredentialName(name) {
			out = append(out, fieldProblem{name: name, problem: "field " + name + " is named as a credential"})
		}
		out = append(out, walkCredentialFields(f.Type, name, seen)...)
	}
	return out
}

var (
	jsonMarshalerType = reflect.TypeOf((*json.Marshaler)(nil)).Elem()
	textMarshalerType = reflect.TypeOf((*encoding.TextMarshaler)(nil)).Elem()
	timeType          = reflect.TypeOf(time.Time{})
)

// credentialType reports whether t is one of credentialTypes.
func credentialType(t reflect.Type) bool {
	for _, c := range credentialTypes {
		if t == c {
			return true
		}
	}
	return false
}

// opaqueType reports whether the walk cannot read what t encodes:
// json.RawMessage, an interface, and a type other than time.Time that
// marshals itself.
func opaqueType(t reflect.Type) bool {
	switch {
	case t == rawMessageType:
		return true
	case t.Kind() == reflect.Interface:
		return true
	case t == timeType || reflect.PointerTo(t) == reflect.PointerTo(timeType):
		return false
	case t.Implements(jsonMarshalerType) || t.Implements(textMarshalerType):
		return true
	case t.Kind() != reflect.Pointer && (reflect.PointerTo(t).Implements(jsonMarshalerType) || reflect.PointerTo(t).Implements(textMarshalerType)):
		return true
	}
	return false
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
// type, a credential reached through a map value, an unexported embedded
// struct's token, and the opaque kinds (json.RawMessage behind a pointer, in
// a slice, or in a map, an interface, a slice of any, and a type that
// marshals itself) are found, and a plain type passes; and it checks the
// name rule's positives and negatives.
//
// The test checks test tooling and verifies no requirement.
func TestTheStoredCredentialWalkFindsACredentialField(t *testing.T) {
	type nested struct {
		Cred vcscred.Credential `json:"cred"`
	}
	type tokenHolder struct {
		BearerToken string `json:"bearerToken"`
	}
	type hidden struct {
		UploadToken string `json:"uploadToken"`
	}
	type bad struct {
		hidden
		UploadToken string                        `json:"uploadToken"`
		Inner       *nested                       `json:"inner"`
		ByHost      map[string]vcscred.Credential `json:"byHost"`
		Holders     map[string]tokenHolder        `json:"holders"`
		Config      credential.MaterializedConfig `json:"config"`
		Blob        json.RawMessage               `json:"blob"`
		RawPtr      *json.RawMessage              `json:"rawPtr"`
		RawList     []json.RawMessage             `json:"rawList"`
		RawMap      map[string]json.RawMessage    `json:"rawMap"`
		List        []any                         `json:"list"`
		Iface       interface{ String() string }  `json:"iface"`
		Self        selfMarshaling                `json:"self"`
		Skipped     string                        `json:"-"`
	}
	type good struct {
		ID     string            `json:"id"`
		Items  []string          `json:"items"`
		Labels map[string]string `json:"labels"`
		At     time.Time         `json:"at"`
	}
	if got := walkCredentialFields(reflect.TypeOf(bad{}), "", map[reflect.Type]bool{}); len(got) != 13 {
		t.Errorf("walk of a type with thirteen findings found %d: %+v", len(got), got)
	}
	if got := walkCredentialFields(reflect.TypeOf(good{}), "", map[reflect.Type]bool{}); len(got) != 0 {
		t.Errorf("walk of a plain type = %+v, want none", got)
	}
	for _, name := range []string{"bearerToken", "access_token", "client_secret", "presignedUrl", "secretKey", "accessKey", "sdkKey", "api_key", "secret_access_key", "privateKey", "signingKey", "credentials", "secrets", "passwords"} {
		if !storedcredential.IsCredentialName(name) {
			t.Errorf("%q is not classed as a credential name", name)
		}
	}
	for _, name := range []string{"tokenCount", "inputTokens", "idempotencyKey", "id", "sessionId"} {
		if storedcredential.IsCredentialName(name) {
			t.Errorf("%q is classed as a credential name", name)
		}
	}
}

// selfMarshaling is a type that encodes itself, which the walk cannot read.
type selfMarshaling struct{}

func (selfMarshaling) MarshalJSON() ([]byte, error) { return []byte(`{}`), nil }
