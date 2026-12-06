package config

import (
	"testing"
	"time"

	"github.com/alexferl/zerohttp/zhtest"
)

func TestOrDefault(t *testing.T) {
	zhtest.AssertEqual(t, 5, OrDefault(nil, 5))
	zhtest.AssertEqual(t, 0, OrDefault(new(0), 5))
	zhtest.AssertEqual(t, 3, OrDefault(new(3), 5))

	zhtest.AssertEqual(t, "default", OrDefault(nil, "default"))
	zhtest.AssertEmpty(t, OrDefault(new(""), "default"))

	zhtest.AssertTrue(t, OrDefault(nil, true))
	zhtest.AssertFalse(t, OrDefault(new(false), true))

	zhtest.AssertEqual(t, time.Second, OrDefault(nil, time.Second))
	zhtest.AssertEqual(t, time.Duration(0), OrDefault(new(time.Duration(0)), time.Second))
}
