package ops

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestDecodeStages(t *testing.T) {
	stages, err := DecodeStages([]byte(`[{"id":"a","stage":"chunk","from":["x"],"options":{"big":9007199254740993,"ratio":0.1}}]`))
	if err != nil {
		t.Fatalf("DecodeStages: %v", err)
	}
	b, _ := json.Marshal(stages)
	if string(b) != `[{"id":"a","stage":"chunk","from":["x"],"options":{"big":9007199254740993,"ratio":0.1}}]` {
		t.Errorf("number and list shapes must be preserved: %s", b)
	}
	if s, err := DecodeStages([]byte(`[]`)); err != nil || s == nil || len(s) != 0 {
		t.Errorf("an empty list is kept: %v %v", s, err)
	}
	for _, bad := range []string{`null`, `{}`, `[{"id":"a","stage":"chunk","option":{}}]`} {
		if _, err := DecodeStages([]byte(bad)); err == nil {
			t.Errorf("%s: must reject", bad)
		} else if strings.Contains(bad, "option") && !strings.Contains(err.Error(), "stages[0]") {
			t.Errorf("must say which stage: %v", err)
		}
	}
}

func TestLoadSpecYAMLKeepsScalarsVerbatim(t *testing.T) {
	spec, err := LoadSpec(strings.NewReader("revision: 3\nflow: {id: f-1, name: n}\nstages:\n" +
		"  - {id: b, stage: chunk, from: [a], options: {since: 2026-11-16T01:00:00Z, size: 9007199254740993, ratio: 0.10, on: yes, empty: null}}\n" +
		"  - {id: a, stage: data_input}\n"))
	if err != nil {
		t.Fatalf("LoadSpec: %v", err)
	}
	if *spec.Revision != 3 || spec.FlowID != "f-1" || spec.FlowName != "n" || spec.Stages[0].ID != "b" || spec.Stages[1].ID != "a" {
		t.Fatalf("parse: %+v", spec)
	}
	b, _ := json.Marshal(spec.Stages[0])
	want := `{"id":"b","stage":"chunk","from":["a"],"options":{"empty":null,"on":"yes","ratio":0.10,"since":"2026-11-16T01:00:00Z","size":9007199254740993}}`
	if string(b) != want {
		t.Errorf("scalars must stay literal:\n%s\n%s", b, want)
	}

	if spec, err := LoadSpec(strings.NewReader("\xef\xbb\xbf{\"stages\":[{\"id\":\"a\",\"stage\":\"x\"}]}")); err != nil || spec.Revision != nil {
		t.Errorf("JSON with BOM, no revision: %+v %v", spec, err)
	}
	for _, bad := range []string{"", "stages: [\n", "stages: []\nstages: []\n", "manual: true\nreasons: []\n", "revision: 1\n"} {
		if _, err := LoadSpec(strings.NewReader(bad)); err == nil {
			t.Errorf("%q: must reject", bad)
		}
	}
	if _, err := LoadSpec(strings.NewReader("manual: true\n")); !errors.Is(err, ErrManualSpec) {
		t.Errorf("manual: %v", err)
	}
}
