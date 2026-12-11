package bulkhead

import (
	"net/http"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestNormalizeConfig(t *testing.T) {
	c := normalizeConfig(Config{})
	zhtest.AssertEqual(t, DefaultConfig().Limit, c.Limit)
	zhtest.AssertEqual(t, 0, c.QueueSize)
	zhtest.AssertEqual(t, DefaultConfig().MaxKeys, c.MaxKeys)
	zhtest.AssertEqual(t, http.StatusServiceUnavailable, c.StatusCode)
	zhtest.AssertEqual(t, DefaultConfig().Message, c.Message)

	c = normalizeConfig(Config{
		Limit:       -1,
		QueueSize:   -1,
		WaitTimeout: -1,
		MaxKeys:     -1,
		StatusCode:  -1,
		Message:     "",
	})
	zhtest.AssertEqual(t, DefaultConfig().Limit, c.Limit)
	zhtest.AssertEqual(t, 0, c.QueueSize)
	zhtest.AssertEqual(t, time.Duration(0), c.WaitTimeout)
	zhtest.AssertEqual(t, DefaultConfig().MaxKeys, c.MaxKeys)
	zhtest.AssertEqual(t, http.StatusServiceUnavailable, c.StatusCode)
	zhtest.AssertEqual(t, DefaultConfig().Message, c.Message)
}
