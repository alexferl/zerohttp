package bulkhead

import (
	"net/http"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

// testConfig applies defaults and validation the way New does.
func testConfig(c Config) Config {
	c = c.withDefaults()
	validateConfig(c)
	return c
}

func TestWithDefaults(t *testing.T) {
	c := testConfig(Config{})
	zhtest.AssertEqual(t, DefaultConfig().Limit, c.Limit)
	zhtest.AssertEqual(t, 0, c.QueueSize)
	zhtest.AssertEqual(t, *DefaultConfig().MaxKeys, *c.MaxKeys)
	zhtest.AssertEqual(t, http.StatusServiceUnavailable, c.StatusCode)
	zhtest.AssertEqual(t, DefaultConfig().Message, c.Message)
}

func TestConfigValidation(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{"negative limit", Config{Limit: -1}},
		{"negative queue size", Config{QueueSize: -1}},
		{"negative wait timeout", Config{WaitTimeout: -time.Second}},
		{"negative max keys", Config{MaxKeys: new(-1)}},
		{"status below 400", Config{StatusCode: http.StatusOK}},
		{"status above 599", Config{StatusCode: 600}},
		{"negative retry after", Config{RetryAfter: new(-time.Second)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertPanic(t, func() { _ = testConfig(tt.cfg) })
		})
	}
}

func TestConfigMaxKeysUnlimited(t *testing.T) {
	c := testConfig(Config{MaxKeys: new(0)})
	zhtest.AssertEqual(t, 0, *c.MaxKeys)
}
