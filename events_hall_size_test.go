package main

import (
	"encoding/json"
	"testing"
)

// I1335: the hall an event was planned in keeps its size, whatever a later change of its pieces says.
func TestDecorKeepsSize(t *testing.T) {
	wide := json.RawMessage(`{"pieces":[],"swatches":null,"size":"wide"}`)
	usual := json.RawMessage(`{"pieces":[],"swatches":null}`)
	size := func(raw json.RawMessage) string {
		var d struct {
			Pieces []any  `json:"pieces"`
			Size   string `json:"size"`
		}
		if err := json.Unmarshal(raw, &d); err != nil || d.Pieces == nil {
			t.Fatalf("bad decor %s: %v", raw, err)
		}
		return d.Size
	}
	for _, c := range []struct {
		next, held json.RawMessage
		want       string
	}{{usual, wide, "wide"}, {wide, wide, "wide"}, {wide, usual, ""}, {usual, usual, ""}, {wide, nil, ""}} {
		if got := size(decorKeepsSize(c.next, c.held)); got != c.want {
			t.Errorf("%s in %s: size %q, want %q", c.next, c.held, got, c.want)
		}
	}
}
