package zhtest

import (
	"encoding/json"
	"testing"
)

func FuzzFixtureJSON(f *testing.F) {
	f.Add([]byte(`{"exchanges":[{"request":{"method":"GET","url":"https://example.com"},"response":{"status":200,"body":"aGVsbG8="}}]}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"exchanges":null}`))
	f.Add([]byte(`{"exchanges":[{"response":{"error":"boom"}}]}`))
	f.Add([]byte(`{`))
	f.Add([]byte(`null`))

	f.Fuzz(func(t *testing.T, data []byte) {
		var fixture Fixture
		if err := json.Unmarshal(data, &fixture); err != nil {
			return
		}

		encoded, err := json.Marshal(fixture)
		if err != nil {
			t.Fatalf("marshal fixture: %v", err)
		}

		var round Fixture
		if err := json.Unmarshal(encoded, &round); err != nil {
			t.Fatalf("unmarshal %s: %v", encoded, err)
		}
	})
}
