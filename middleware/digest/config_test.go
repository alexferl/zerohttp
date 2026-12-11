package digest

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestDigestConfig_ReturnsIndependentCopies(t *testing.T) {
	first := DefaultConfig()
	second := DefaultConfig()

	first.SkipStatusCodes[http.StatusOK] = struct{}{}
	first.SkipContentTypes["text/plain"] = struct{}{}
	first.Algorithms[0] = SHA512

	if _, ok := second.SkipStatusCodes[http.StatusOK]; ok {
		t.Fatal("DefaultConfig calls share the SkipStatusCodes map")
	}
	if _, ok := second.SkipContentTypes["text/plain"]; ok {
		t.Fatal("DefaultConfig calls share the SkipContentTypes map")
	}
	if second.Algorithms[0] != SHA256 {
		t.Fatalf("second default algorithm = %v, want SHA256", second.Algorithms[0])
	}
}

func TestDigestConfig_ClonesCallerMaps(t *testing.T) {
	skipStatus := map[int]struct{}{http.StatusOK: {}}
	skipContent := map[string]struct{}{"text/plain": {}}

	cfg := Config{
		SkipStatusCodes:  skipStatus,
		SkipContentTypes: skipContent,
	}.withDefaults()

	skipStatus[http.StatusTeapot] = struct{}{}
	skipContent["application/json"] = struct{}{}

	if _, ok := cfg.SkipStatusCodes[http.StatusTeapot]; ok {
		t.Fatal("withDefaults retained the caller SkipStatusCodes map")
	}
	if _, ok := cfg.SkipContentTypes["application/json"]; ok {
		t.Fatal("withDefaults retained the caller SkipContentTypes map")
	}
}

func TestDigestConfig_ClearsSkipLists(t *testing.T) {
	// nil keeps the default skip lists.
	cfg := Config{}.withDefaults()
	zhtest.AssertEqual(t, DefaultConfig().SkipStatusCodes, cfg.SkipStatusCodes)
	zhtest.AssertEqual(t, DefaultConfig().SkipContentTypes, cfg.SkipContentTypes)

	// Empty non-nil maps clear them.
	cfg = Config{
		SkipStatusCodes:  map[int]struct{}{},
		SkipContentTypes: map[string]struct{}{},
	}.withDefaults()
	zhtest.AssertNotNil(t, cfg.SkipStatusCodes)
	zhtest.AssertEmpty(t, cfg.SkipStatusCodes)
	zhtest.AssertNotNil(t, cfg.SkipContentTypes)
	zhtest.AssertEmpty(t, cfg.SkipContentTypes)
}
