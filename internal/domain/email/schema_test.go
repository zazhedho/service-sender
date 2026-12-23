package email

import (
	"encoding/json"
	"os"
	"testing"
)

func TestPayloadMatchesJSONSchema(t *testing.T) {
	encoded, err := json.Marshal(PayloadV1{})
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatal(err)
	}
	schemaBytes, err := os.ReadFile("../../../docs/contracts/message.email.v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(schemaBytes, &schema); err != nil {
		t.Fatal(err)
	}
	if len(schema.Required) != len(payload) || len(schema.Properties) != len(payload) {
		t.Fatalf("schema required/properties = %d/%d; payload keys = %d", len(schema.Required), len(schema.Properties), len(payload))
	}
	required := make(map[string]bool, len(schema.Required))
	for _, key := range schema.Required {
		required[key] = true
	}
	for key := range payload {
		if !required[key] {
			t.Errorf("schema required is missing payload key %q", key)
		}
		if _, ok := schema.Properties[key]; !ok {
			t.Errorf("schema properties are missing payload key %q", key)
		}
	}
}
