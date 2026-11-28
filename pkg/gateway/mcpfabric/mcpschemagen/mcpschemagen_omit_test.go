// SPDX-License-Identifier: MIT

package mcpschemagen_test

import (
	"strings"
	"testing"

	"github.com/lennylabs/lenny/pkg/gateway/mcpfabric/mcpschemagen"
)

// omitDoc is an OpenAPI document whose create operation requires a body
// field that an MCP tool supplies itself.
const omitDoc = `{
  "paths": {
    "/v1/sessions": {
      "post": {
        "operationId": "create",
        "requestBody": {
          "content": { "application/json": { "schema": {
            "type": "object",
            "required": ["runtimeRef", "uploadTokenDigest"],
            "properties": { "runtimeRef": { "type": "string" }, "uploadTokenDigest": { "type": "string" } }
          } } }
        }
      }
    }
  }
}`

// TestBuildOmitsPropertiesTheToolSupplies asserts the OmitProperties
// option: the named body field leaves the properties and the required list,
// and a name that is not a body field fails the generation, so the edge
// lenny/create_session tool never advertises uploadTokenDigest.
//
// spec: §7.1 (Normal Flow), §15.2.1 (REST/MCP Consistency Contract)
func TestBuildOmitsPropertiesTheToolSupplies(t *testing.T) {
	got, err := mcpschemagen.BuildToolInputSchema([]byte(omitDoc), "create",
		mcpschemagen.Options{OmitProperties: []string{"uploadTokenDigest"}})
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"properties":{"runtimeRef":{"type":"string"}},"required":["runtimeRef"],"type":"object"}`
	if string(got) != want {
		t.Fatalf("schema = %s, want %s", got, want)
	}
	_, err = mcpschemagen.BuildToolInputSchema([]byte(omitDoc), "create",
		mcpschemagen.Options{OmitProperties: []string{"noSuchField"}})
	if err == nil || !strings.Contains(err.Error(), "noSuchField") {
		t.Fatalf("err = %v, want a refusal naming noSuchField", err)
	}
}
