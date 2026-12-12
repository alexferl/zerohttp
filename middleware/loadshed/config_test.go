package loadshed

import (
	"net/http"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestDefaultConfig(t *testing.T) {
	zhtest.AssertEqual(t, 1, DefaultConfig().MinLimit)
	zhtest.AssertEqual(t, 1000, DefaultConfig().MaxLimit)
	zhtest.AssertEqual(t, 10, DefaultConfig().InitialLimit)
	zhtest.AssertEqual(t, time.Duration(0), DefaultConfig().TargetLatency)
	zhtest.AssertEqual(t, time.Second, DefaultConfig().Window)
	zhtest.AssertEqual(t, 10*time.Second, DefaultConfig().LongWindow)
	zhtest.AssertEqual(t, 1.0, DefaultConfig().IncreaseThreshold)
	zhtest.AssertEqual(t, 2.0, DefaultConfig().DecreaseThreshold)
	zhtest.AssertEqual(t, 10, DefaultConfig().MinSamples)
	zhtest.AssertEqual(t, 1024, DefaultConfig().MaxSamples)
	zhtest.AssertEqual(t, 1, DefaultConfig().IncreaseStep)
	zhtest.AssertEqual(t, 0.9, DefaultConfig().DecreaseFactor)
	zhtest.AssertEqual(t, 0, DefaultConfig().MaxProbes)
	zhtest.AssertEqual(t, 0.1, DefaultConfig().ProbeProbability)
	zhtest.AssertEqual(t, 0.5, DefaultConfig().FailureThreshold)
	zhtest.AssertEqual(t, time.Duration(0), DefaultConfig().Warmup)
	zhtest.AssertEqual(t, 2.0, DefaultConfig().WarmupFactor)
	zhtest.AssertEqual(t, 0.0, DefaultConfig().Jitter)
	zhtest.AssertEqual(t, 1000, *DefaultConfig().MaxKeys)
	zhtest.AssertEqual(t, 0, DefaultConfig().ReservedSlots)
	zhtest.AssertEqual(t, http.StatusServiceUnavailable, DefaultConfig().StatusCode)
	zhtest.AssertEqual(t, "Service overloaded", DefaultConfig().Message)
	zhtest.AssertEqual(t, time.Second, *DefaultConfig().RetryAfter)
}

func TestWithDefaults(t *testing.T) {
	tests := []struct {
		name  string
		in    Config
		check func(t *testing.T, got Config)
	}{
		{"zero values use defaults", Config{}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, DefaultConfig().MinLimit, got.MinLimit)
			zhtest.AssertEqual(t, DefaultConfig().MaxLimit, got.MaxLimit)
			zhtest.AssertEqual(t, DefaultConfig().InitialLimit, got.InitialLimit)
			zhtest.AssertEqual(t, time.Duration(0), got.TargetLatency)
			zhtest.AssertEqual(t, DefaultConfig().Window, got.Window)
			zhtest.AssertEqual(t, DefaultConfig().LongWindow, got.LongWindow)
			zhtest.AssertEqual(t, DefaultConfig().IncreaseThreshold, got.IncreaseThreshold)
			zhtest.AssertEqual(t, DefaultConfig().DecreaseThreshold, got.DecreaseThreshold)
			zhtest.AssertEqual(t, DefaultConfig().MinSamples, got.MinSamples)
			zhtest.AssertEqual(t, DefaultConfig().MaxSamples, got.MaxSamples)
			zhtest.AssertEqual(t, DefaultConfig().IncreaseStep, got.IncreaseStep)
			zhtest.AssertEqual(t, DefaultConfig().DecreaseFactor, got.DecreaseFactor)
			zhtest.AssertEqual(t, DefaultConfig().MaxProbes, got.MaxProbes)
			zhtest.AssertEqual(t, DefaultConfig().ProbeProbability, got.ProbeProbability)
			zhtest.AssertEqual(t, DefaultConfig().FailureThreshold, got.FailureThreshold)
			zhtest.AssertEqual(t, time.Duration(0), got.Warmup)
			zhtest.AssertEqual(t, DefaultConfig().WarmupFactor, got.WarmupFactor)
			zhtest.AssertEqual(t, 0.0, got.Jitter)
			zhtest.AssertEqual(t, *DefaultConfig().MaxKeys, *got.MaxKeys)
			zhtest.AssertEqual(t, 0, got.ReservedSlots)
			zhtest.AssertEqual(t, DefaultConfig().StatusCode, got.StatusCode)
			zhtest.AssertEqual(t, DefaultConfig().Message, got.Message)
			zhtest.AssertEqual(t, time.Second, *got.RetryAfter)
		}},
		{"unset initial limit follows min", Config{MinLimit: 50}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, 50, got.InitialLimit)
		}},
		{"unset initial limit follows max", Config{MaxLimit: 2}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, 2, got.InitialLimit)
		}},
		{"unset long window follows window", Config{Window: 20 * time.Second}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, 20*time.Second, got.LongWindow)
		}},
		{"unset min samples follows max samples", Config{MaxSamples: 5}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, 5, got.MinSamples)
		}},
		{"unset max samples follows min samples", Config{MinSamples: 2000}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, 2000, got.MaxSamples)
		}},
		{"unset decrease threshold follows increase threshold", Config{IncreaseThreshold: 3}, func(t *testing.T, got Config) {
			zhtest.AssertEqual(t, 4.0, got.DecreaseThreshold)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.check(t, tt.in.withDefaults())
		})
	}
}

func TestConfigValidation(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{"negative min limit", Config{MinLimit: -1}},
		{"max limit below min limit", Config{MinLimit: 5, MaxLimit: 2}},
		{"initial limit below min", Config{MinLimit: 5, InitialLimit: 1}},
		{"initial limit above max", Config{MaxLimit: 5, InitialLimit: 10}},
		{"negative target latency", Config{TargetLatency: -time.Millisecond}},
		{"negative window", Config{Window: -time.Second}},
		{"long window below window", Config{Window: 5 * time.Second, LongWindow: time.Second}},
		{"negative increase threshold", Config{IncreaseThreshold: -1}},
		{"decrease threshold equals increase threshold", Config{IncreaseThreshold: 3, DecreaseThreshold: 3}},
		{"negative min samples", Config{MinSamples: -1}},
		{"max samples below min samples", Config{MinSamples: 20, MaxSamples: 5}},
		{"negative increase step", Config{IncreaseStep: -1}},
		{"decrease factor outside range", Config{DecreaseFactor: 1.5}},
		{"negative max probes", Config{MaxProbes: -1}},
		{"probe probability above one", Config{ProbeProbability: 2}},
		{"negative failure threshold", Config{FailureThreshold: -1}},
		{"negative warmup", Config{Warmup: -time.Second}},
		{"warmup factor below one", Config{WarmupFactor: 0.5}},
		{"jitter at one", Config{Jitter: 1}},
		{"negative max keys", Config{MaxKeys: new(-1)}},
		{"negative reserved slots", Config{ReservedSlots: -1}},
		{"reserved slots at max limit", Config{MaxLimit: 10, ReservedSlots: 10}},
		{"status below 400", Config{StatusCode: http.StatusOK}},
		{"status above 599", Config{StatusCode: 600}},
		{"negative retry after", Config{RetryAfter: new(-time.Second)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertPanic(t, func() { _ = resolvedConfig(tt.cfg) })
		})
	}
}

func TestConfigMaxKeysUnlimited(t *testing.T) {
	c := resolvedConfig(Config{MaxKeys: new(0)})
	zhtest.AssertEqual(t, 0, *c.MaxKeys)
}
