package loadshed

import (
	"net/http"
	"testing"
	"time"

	"github.com/alexferl/zerohttp/zhtest"
)

func TestDefaultConfig(t *testing.T) {
	zhtest.AssertEqual(t, 1, DefaultConfig.MinLimit)
	zhtest.AssertEqual(t, 1000, DefaultConfig.MaxLimit)
	zhtest.AssertEqual(t, 10, DefaultConfig.InitialLimit)
	zhtest.AssertEqual(t, time.Duration(0), DefaultConfig.TargetLatency)
	zhtest.AssertEqual(t, time.Second, DefaultConfig.Window)
	zhtest.AssertEqual(t, 10*time.Second, DefaultConfig.LongWindow)
	zhtest.AssertEqual(t, 1.0, DefaultConfig.IncreaseThreshold)
	zhtest.AssertEqual(t, 2.0, DefaultConfig.DecreaseThreshold)
	zhtest.AssertEqual(t, 10, DefaultConfig.MinSamples)
	zhtest.AssertEqual(t, 1, DefaultConfig.IncreaseStep)
	zhtest.AssertEqual(t, 0.9, DefaultConfig.DecreaseFactor)
	zhtest.AssertEqual(t, 0, DefaultConfig.MaxProbes)
	zhtest.AssertEqual(t, http.StatusServiceUnavailable, DefaultConfig.StatusCode)
	zhtest.AssertEqual(t, "Service overloaded", DefaultConfig.Message)
	zhtest.AssertEqual(t, time.Second, DefaultConfig.RetryAfter)
}

func TestNormalizeConfig(t *testing.T) {
	tests := []struct {
		name  string
		in    Config
		check func(t *testing.T, got Config)
	}{
		{"zero values use defaults", Config{}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, DefaultConfig.MinLimit, got.MinLimit)
			zhtest.AssertEqual(t, DefaultConfig.MaxLimit, got.MaxLimit)
			zhtest.AssertEqual(t, DefaultConfig.InitialLimit, got.InitialLimit)
			zhtest.AssertEqual(t, time.Duration(0), got.TargetLatency)
			zhtest.AssertEqual(t, DefaultConfig.Window, got.Window)
			zhtest.AssertEqual(t, DefaultConfig.LongWindow, got.LongWindow)
			zhtest.AssertEqual(t, DefaultConfig.IncreaseThreshold, got.IncreaseThreshold)
			zhtest.AssertEqual(t, DefaultConfig.DecreaseThreshold, got.DecreaseThreshold)
			zhtest.AssertEqual(t, DefaultConfig.MinSamples, got.MinSamples)
			zhtest.AssertEqual(t, DefaultConfig.IncreaseStep, got.IncreaseStep)
			zhtest.AssertEqual(t, DefaultConfig.DecreaseFactor, got.DecreaseFactor)
			zhtest.AssertEqual(t, DefaultConfig.MaxProbes, got.MaxProbes)
			zhtest.AssertEqual(t, DefaultConfig.StatusCode, got.StatusCode)
			zhtest.AssertEqual(t, DefaultConfig.Message, got.Message)
			zhtest.AssertEqual(t, time.Duration(0), got.RetryAfter)
		}},
		{"max below min is raised", Config{MinLimit: 5, MaxLimit: 2}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, 5, got.MaxLimit)
			zhtest.AssertEqual(t, 5, got.InitialLimit)
		}},
		{"initial clamps to range", Config{MinLimit: 5, MaxLimit: 20, InitialLimit: 100}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, 20, got.InitialLimit)
		}},
		{"negative target latency is zero", Config{TargetLatency: -1}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, time.Duration(0), got.TargetLatency)
		}},
		{"invalid windows use defaults", Config{Window: -1, LongWindow: -1}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, DefaultConfig.Window, got.Window)
			zhtest.AssertEqual(t, DefaultConfig.LongWindow, got.LongWindow)
		}},
		{"long window is at least the short window", Config{Window: 5 * time.Second, LongWindow: time.Second}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, 5*time.Second, got.LongWindow)
		}},
		{"invalid thresholds use defaults", Config{IncreaseThreshold: -1}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, DefaultConfig.IncreaseThreshold, got.IncreaseThreshold)
		}},
		{"decrease threshold follows increase threshold", Config{IncreaseThreshold: 3, DecreaseThreshold: 3}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, 4.0, got.DecreaseThreshold)
		}},
		{"invalid min samples uses default", Config{MinSamples: 0}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, DefaultConfig.MinSamples, got.MinSamples)
		}},
		{"invalid increase step uses default", Config{IncreaseStep: -1}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, DefaultConfig.IncreaseStep, got.IncreaseStep)
		}},
		{"decrease factor outside range uses default", Config{DecreaseFactor: 1.5}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, DefaultConfig.DecreaseFactor, got.DecreaseFactor)
		}},
		{"negative max probes is zero", Config{MaxProbes: -1}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, 0, got.MaxProbes)
		}},
		{"invalid status uses default", Config{StatusCode: http.StatusOK}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, DefaultConfig.StatusCode, got.StatusCode)
		}},
		{"empty message uses default", Config{Message: ""}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, DefaultConfig.Message, got.Message)
		}},
		{"negative retry after is zero", Config{RetryAfter: -time.Second}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, time.Duration(0), got.RetryAfter)
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.check(t, normalizeConfig(tt.in))
		})
	}
}
