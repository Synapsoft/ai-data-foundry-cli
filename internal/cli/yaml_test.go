package cli

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"gopkg.in/yaml.v3"
)

// Re-reading the YAML must give the same values as the server JSON. Strings that look like numbers or booleans stay strings.
func TestSpecYAMLParsesBackToSameValues(t *testing.T) {
	for _, raw := range []string{
		specFixture(t, "flow_spec.json"),
		`{"stages":[{"id":"a","stage":"x","options":{"port":"5432","flag":"true","none":"null","empty":"","n":5432,"f":1.5,"b":false,"z":null,"colon":"a: b","list":[]}}]}`,
	} {
		var buf bytes.Buffer
		if err := writeSpecYAML(&buf, []byte(raw)); err != nil {
			t.Fatal(err)
		}
		var fromYAML, fromJSON any
		if err := yaml.Unmarshal(buf.Bytes(), &fromYAML); err != nil {
			t.Fatalf("YAML parse: %v\n%s", err, buf.String())
		}
		_ = json.Unmarshal([]byte(raw), &fromJSON)
		yb, _ := json.Marshal(fromYAML)
		var normalized any
		_ = json.Unmarshal(yb, &normalized)
		if !reflect.DeepEqual(normalized, fromJSON) {
			t.Errorf("values changed:\nYAML:\n%s\nJSON: %s", buf.String(), raw)
		}
	}
}
