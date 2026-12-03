package ops

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"gopkg.in/yaml.v3"
)

// maxSpecBytes caps the spec file size, protecting memory if a large file is passed by mistake.
const maxSpecBytes = 8 << 20

// ErrManualSpec means an attempt to apply the spec of a manual flow (one that cannot be expressed as a spec).
var ErrManualSpec = errors.New("cannot apply the spec of a flow that cannot be expressed as a spec (manual: true). This flow can only be edited in the AIDF console editor")

// SpecFile is one spec file. It takes the flow spec read result (spec_version, flow, revision, manual, stages)
// as is. A nil Revision means the file has no revision; callers must not fill it in arbitrarily,
// because the read revision is what prevents overwriting changes saved elsewhere afterwards.
type SpecFile struct {
	Revision    *int
	FlowID      string
	FlowName    string
	Name        string
	Description string
	Stages      []api.SpecStage
}

// LoadSpec reads a YAML or JSON spec. It preserves stage order, number literals, the string or list shape of from,
// and masked-value markers ({"$masked": true}). Unquoted YAML values such as dates stay literal strings.
func LoadSpec(r io.Reader) (*SpecFile, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxSpecBytes+1))
	if err != nil {
		return nil, fmt.Errorf("could not read the spec: %w", err)
	}
	if len(data) > maxSpecBytes {
		return nil, fmt.Errorf("spec file is too large (limit %d bytes)", maxSpecBytes)
	}
	raw, err := specJSON(data)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Revision *int `json:"revision"`
		Flow     struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"flow"`
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Manual      bool            `json:"manual"`
		Stages      json.RawMessage `json:"stages"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("invalid spec shape: %w", err)
	}
	if doc.Manual {
		return nil, ErrManualSpec
	}
	if len(doc.Stages) == 0 {
		return nil, errors.New("the spec has no stages. The full stage list of the flow is required")
	}
	stages, err := DecodeStages(doc.Stages)
	if err != nil {
		return nil, err
	}
	return &SpecFile{
		Revision:    doc.Revision,
		FlowID:      doc.Flow.ID,
		FlowName:    doc.Flow.Name,
		Name:        doc.Name,
		Description: doc.Description,
		Stages:      stages,
	}, nil
}

// specJSON returns JSON as is, otherwise reads YAML and converts it to JSON.
func specJSON(data []byte) ([]byte, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if json.Valid(data) {
		return data, nil
	}
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("could not read the spec as YAML or JSON: %w", err)
	}
	if len(root.Content) == 0 {
		return nil, errors.New("the spec is empty")
	}
	v, err := yamlValue(&root)
	if err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

// yamlValue converts a YAML node into a value to carry into JSON. Numbers that are valid JSON number literals stay as is (json.Number);
// other scalars such as dates stay literal strings.
func yamlValue(n *yaml.Node) (any, error) {
	switch n.Kind {
	case yaml.DocumentNode:
		return yamlValue(n.Content[0])
	case yaml.AliasNode:
		return yamlValue(n.Alias)
	case yaml.SequenceNode:
		out := make([]any, len(n.Content))
		for i, c := range n.Content {
			v, err := yamlValue(c)
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return out, nil
	case yaml.MappingNode:
		out := make(map[string]any, len(n.Content)/2)
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.Kind != yaml.ScalarNode {
				return nil, fmt.Errorf("line %d: map keys must be strings", k.Line)
			}
			if _, dup := out[k.Value]; dup {
				return nil, fmt.Errorf("line %d: key %q appears twice", k.Line, k.Value)
			}
			v, err := yamlValue(n.Content[i+1])
			if err != nil {
				return nil, err
			}
			out[k.Value] = v
		}
		return out, nil
	}
	switch n.ShortTag() {
	case "!!null":
		return nil, nil
	case "!!bool":
		var b bool
		err := n.Decode(&b)
		return b, err
	case "!!int", "!!float":
		if isJSONNumber(n.Value) {
			return json.Number(n.Value), nil
		}
		var f float64
		if err := n.Decode(&f); err != nil {
			return nil, err
		}
		if math.IsInf(f, 0) || math.IsNaN(f) {
			return nil, fmt.Errorf("line %d: number cannot be represented in JSON: %s", n.Line, n.Value)
		}
		return f, nil
	default:
		return n.Value, nil
	}
}

func isJSONNumber(s string) bool {
	return s != "" && (s[0] == '-' || (s[0] >= '0' && s[0] <= '9')) && json.Valid([]byte(s))
}

// DecodeStages converts a JSON stage list into spec stages. Numbers keep their literal text (json.Number),
// and keys not allowed in a stage are rejected, because silently dropping unknown keys would apply the spec without what the user wrote.
// A null or missing list is an error. An empty list means "remove all stages" and is kept.
func DecodeStages(raw []byte) ([]api.SpecStage, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("stages must be a list of stages: %w", err)
	}
	if items == nil {
		return nil, errors.New("stages is missing. The full stage list of the flow is required")
	}
	stages := make([]api.SpecStage, len(items))
	for i, item := range items {
		dec := json.NewDecoder(bytes.NewReader(item))
		dec.UseNumber()
		dec.DisallowUnknownFields()
		if err := dec.Decode(&stages[i]); err != nil {
			return nil, fmt.Errorf("stages[%d]: %w (a stage may only have id, stage, from, inputs, options)", i, err)
		}
	}
	return stages, nil
}
