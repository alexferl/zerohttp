package digest

import (
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestDigestConfig_ClearsSkipLists(t *testing.T) {
	// nil keeps the default skip lists.
	cfg := Config{}.withDefaults()
	zhtest.AssertEqual(t, DefaultConfig.SkipStatusCodes, cfg.SkipStatusCodes)
	zhtest.AssertEqual(t, DefaultConfig.SkipContentTypes, cfg.SkipContentTypes)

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
