package zerohttp

import (
	"testing"

	"go.zerohttp.dev/zerohttp/v2/sse"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestServer_SSEProvider(t *testing.T) {
	t.Run("SSEProvider returns nil by default", func(t *testing.T) {
		s := New()
		zhtest.AssertNil(t, s.SSEProvider())
	})

	t.Run("SSEProvider stores configured provider", func(t *testing.T) {
		provider := sse.NewDefaultProvider()
		s := New(Config{Extensions: ExtensionsConfig{SSEProvider: provider}})

		zhtest.AssertEqual(t, provider, s.SSEProvider())
	})

	t.Run("SSEProvider works with config option", func(t *testing.T) {
		provider := sse.NewDefaultProvider()
		s := New(Config{Extensions: ExtensionsConfig{SSEProvider: provider}})

		zhtest.AssertEqual(t, provider, s.SSEProvider())
	})
}
