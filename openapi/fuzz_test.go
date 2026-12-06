package openapi

import (
	"encoding/json"
	"slices"
	"testing"
)

func FuzzDocumentJSON(f *testing.F) {
	f.Add([]byte(`{"openapi":"3.1.0","info":{"title":"x","version":"1"},"paths":{}}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"paths":null}`))
	f.Add([]byte(`{"components":{"schemas":{"x":{"type":["string","null"]}}}}`))
	f.Add([]byte(`{`))
	f.Add([]byte(`null`))

	f.Fuzz(func(t *testing.T, data []byte) {
		var doc Document
		if err := json.Unmarshal(data, &doc); err != nil {
			return
		}
		if _, err := doc.JSON(); err != nil {
			t.Fatalf("marshal document: %v", err)
		}
	})
}

func FuzzTypeJSON(f *testing.F) {
	f.Add([]byte(`"string"`))
	f.Add([]byte(`["string","null"]`))
	f.Add([]byte(`null`))
	f.Add([]byte(`[]`))
	f.Add([]byte(`123`))
	f.Add([]byte(`{`))

	f.Fuzz(func(t *testing.T, data []byte) {
		var typ Type
		if err := json.Unmarshal(data, &typ); err != nil {
			return
		}

		encoded, err := json.Marshal(typ)
		if err != nil {
			t.Fatalf("marshal type: %v", err)
		}

		var round Type
		if err := json.Unmarshal(encoded, &round); err != nil {
			t.Fatalf("unmarshal %s: %v", encoded, err)
		}
		if !slices.Equal(typ, round) {
			t.Fatalf("round trip mismatch: %v != %v", typ, round)
		}
	})
}
