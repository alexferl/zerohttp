package loadshed

import (
	"net/http"
	"time"
)

// Config allows customization of adaptive load shedding behavior.
type Config struct {
	// MinLimit is the lowest concurrency limit the algorithm may choose.
	// Default: 1
	MinLimit int

	// MaxLimit is the highest concurrency limit the algorithm may choose.
	// Default: 1000
	MaxLimit int

	// InitialLimit is the concurrency limit at startup.
	// Default: 10
	InitialLimit int

	// TargetLatency is the baseline round-trip time used to estimate queue
	// depth. When zero, the minimum observed latency is used.
	// Default: 0
	TargetLatency time.Duration

	// Window is the short measurement window. It controls how quickly the
	// limit reacts to latency changes.
	// Default: 1s
	Window time.Duration

	// LongWindow is the long measurement window. It smooths the short
	// window so a brief latency spike does not collapse the limit.
	// Default: 10s
	LongWindow time.Duration

	// IncreaseThreshold is the estimated queue depth at or below which the
	// limit grows. It is the alpha value in the Vegas algorithm.
	// Default: 1
	IncreaseThreshold float64

	// DecreaseThreshold is the estimated queue depth at or above which the
	// limit shrinks. It must be greater than IncreaseThreshold.
	// Default: 2
	DecreaseThreshold float64

	// MinSamples is the minimum number of samples in the long window before
	// it is used to smooth the short window.
	// Default: 10
	MinSamples int

	// IncreaseStep is added to the limit when the estimated queue is at or
	// below IncreaseThreshold.
	// Default: 1
	IncreaseStep int

	// DecreaseFactor multiplies the limit when the estimated queue is at or
	// above DecreaseThreshold and the limiter was recently saturated. It must
	// be between 0 and 1 exclusive.
	// Default: 0.9
	DecreaseFactor float64

	// MaxProbes is the number of requests allowed beyond the limit to probe
	// whether the service has recovered. Set to 0 to disable probes.
	// Default: 0
	MaxProbes int

	// StatusCode is returned when a request is shed.
	// Default: 503 (Service Unavailable)
	StatusCode int

	// Message is the Problem Details detail returned when a request is shed.
	// Default: "Service overloaded"
	Message string

	// RetryAfter is sent in the Retry-After header when a request is shed.
	// Set to 0 to omit the header.
	// Default: 1s
	RetryAfter time.Duration

	// ExcludedPaths contains paths to skip load shedding.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where load shedding is explicitly applied.
	// If set, load shedding will only occur for paths matching these patterns.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// If empty, load shedding applies to all paths (subject to ExcludedPaths).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string
}

// DefaultConfig contains the default values for load shedding configuration.
var DefaultConfig = Config{
	MinLimit:          1,
	MaxLimit:          1000,
	InitialLimit:      10,
	Window:            time.Second,
	LongWindow:        10 * time.Second,
	IncreaseThreshold: 1,
	DecreaseThreshold: 2,
	MinSamples:        10,
	IncreaseStep:      1,
	DecreaseFactor:    0.9,
	MaxProbes:         0,
	StatusCode:        http.StatusServiceUnavailable,
	Message:           "Service overloaded",
	RetryAfter:        time.Second,
}

// normalizeConfig clamps values to safe ranges and fills in defaults.
func normalizeConfig(c Config) Config {
	if c.MinLimit <= 0 {
		c.MinLimit = DefaultConfig.MinLimit
	}
	if c.MaxLimit <= 0 {
		c.MaxLimit = DefaultConfig.MaxLimit
	}
	if c.MaxLimit < c.MinLimit {
		c.MaxLimit = c.MinLimit
	}
	if c.InitialLimit <= 0 {
		c.InitialLimit = DefaultConfig.InitialLimit
	}
	if c.InitialLimit < c.MinLimit {
		c.InitialLimit = c.MinLimit
	}
	if c.InitialLimit > c.MaxLimit {
		c.InitialLimit = c.MaxLimit
	}
	if c.TargetLatency < 0 {
		c.TargetLatency = 0
	}
	if c.Window <= 0 {
		c.Window = DefaultConfig.Window
	}
	if c.LongWindow <= 0 {
		c.LongWindow = DefaultConfig.LongWindow
	}
	if c.LongWindow < c.Window {
		c.LongWindow = c.Window
	}
	if c.IncreaseThreshold <= 0 {
		c.IncreaseThreshold = DefaultConfig.IncreaseThreshold
	}
	if c.DecreaseThreshold <= c.IncreaseThreshold {
		c.DecreaseThreshold = c.IncreaseThreshold + 1
	}
	if c.MinSamples < 1 {
		c.MinSamples = DefaultConfig.MinSamples
	}
	if c.IncreaseStep <= 0 {
		c.IncreaseStep = DefaultConfig.IncreaseStep
	}
	if c.DecreaseFactor <= 0 || c.DecreaseFactor >= 1 {
		c.DecreaseFactor = DefaultConfig.DecreaseFactor
	}
	if c.MaxProbes < 0 {
		c.MaxProbes = 0
	}
	if c.StatusCode < 400 || c.StatusCode > 599 {
		c.StatusCode = DefaultConfig.StatusCode
	}
	if c.Message == "" {
		c.Message = DefaultConfig.Message
	}
	if c.RetryAfter < 0 {
		c.RetryAfter = 0
	}
	return c
}
