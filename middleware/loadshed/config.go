package loadshed

import (
	"net/http"
	"slices"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

// KeyExtractor extracts the load shedding key from a request.
type KeyExtractor func(*http.Request) string

// PriorityFunc reports whether a request is high priority.
type PriorityFunc func(*http.Request) bool

// Config allows customization of adaptive load shedding behavior.
type Config struct {
	// MinLimit is the lowest concurrency limit the algorithm may choose.
	// Must be positive and no greater than MaxLimit.
	// Default: 1
	MinLimit int

	// MaxLimit is the highest concurrency limit the algorithm may choose.
	// Must be at least MinLimit.
	// Default: 1000
	MaxLimit int

	// InitialLimit is the concurrency limit at startup. It must be within
	// MinLimit and MaxLimit.
	// Default: 10, clamped into the configured range when unset
	InitialLimit int

	// TargetLatency is the baseline round-trip time used to estimate queue
	// depth. When zero, the minimum observed latency is used.
	// Must not be negative.
	// Default: 0
	TargetLatency time.Duration

	// Window is the short measurement window. It controls how quickly the
	// limit reacts to latency changes.
	// Must be positive.
	// Default: 1s
	Window time.Duration

	// LongWindow is the long measurement window. It smooths the short
	// window so a brief latency spike does not collapse the limit.
	// Must be at least Window.
	// Default: 10s
	LongWindow time.Duration

	// IncreaseThreshold is the estimated queue depth at or below which the
	// limit grows. It is the alpha value in the Vegas algorithm.
	// Must be positive.
	// Default: 1
	IncreaseThreshold float64

	// DecreaseThreshold is the estimated queue depth at or above which the
	// limit shrinks. It must be greater than IncreaseThreshold.
	// Default: 2
	DecreaseThreshold float64

	// MinSamples is the minimum number of samples in the long window before
	// it is used to smooth the short window. It must be at least 1 and no
	// greater than MaxSamples.
	// Default: 10
	MinSamples int

	// MaxSamples is the maximum number of latency samples retained per
	// limiter. It bounds memory use and must be at least MinSamples.
	// Default: 1024
	MaxSamples int

	// IncreaseStep is added to the limit when the estimated queue is at or
	// below IncreaseThreshold.
	// Must be positive.
	// Default: 1
	IncreaseStep int

	// DecreaseFactor multiplies the limit when the estimated queue is at or
	// above DecreaseThreshold and the limiter was recently saturated. It must
	// be between 0 and 1 exclusive.
	// Default: 0.9
	DecreaseFactor float64

	// MaxProbes is the number of high-priority requests allowed beyond the
	// limit to probe whether the service has recovered. Low-priority requests
	// are never admitted as probes. Set to 0 to disable probes.
	// Must not be negative.
	// Default: 0
	MaxProbes int

	// ProbeProbability is the probability that a high-priority request that
	// would otherwise be shed is admitted as a probe when MaxProbes is greater
	// than zero. It must be greater than 0 and at most 1.
	// Default: 0.1
	ProbeProbability float64

	// FailureThreshold is the fraction of failed requests (5xx, panics, or
	// other handler errors) in a window that triggers a decrease when the
	// limiter was recently saturated. It must be greater than 0 and at most 1.
	// Default: 0.5
	FailureThreshold float64

	// Warmup is how long after startup the limit grows aggressively. During
	// warm-up normal evaluation does not reduce the limit below the warm-up
	// floor, but a failed probe can still reduce it immediately. Set to 0 to
	// disable warm-up. Must not be negative.
	// Default: 0
	Warmup time.Duration

	// WarmupFactor multiplies the limit during warm-up. It must be at least 1.
	// Default: 2
	WarmupFactor float64

	// Jitter randomizes increases by this fraction to avoid synchronized
	// adjustments across instances. It must be between 0 and 1.
	// Default: 0
	Jitter float64

	// KeyExtractor returns the limiter key for a request. Each key gets an
	// independent limit. When nil, a single global limiter is used.
	// Default: nil
	KeyExtractor KeyExtractor

	// MaxKeys bounds the number of per-key limiters retained in memory.
	// The least recently used limiter without in-flight requests is evicted
	// when the limit is exceeded. Busy limiters are never evicted, so the
	// registry may temporarily grow beyond this bound. Set to 0 for unlimited
	// (not recommended with client-controlled keys). Use a pointer to
	// distinguish between "not set" and an explicit 0.
	// Default: 1000
	MaxKeys *int

	// PriorityFunc reports whether a request is high priority. High-priority
	// requests may use the full limit while low-priority requests are capped
	// at limit - ReservedSlots. Only high-priority requests are eligible to be
	// probes.
	// Default: nil (all requests are high priority)
	PriorityFunc PriorityFunc

	// ReservedSlots is the number of concurrency slots reserved for
	// high-priority requests. It must not be negative and must be below
	// MaxLimit.
	// Default: 0
	ReservedSlots int

	// StatusCode is returned when a request is shed. It must be in the
	// 400-599 range.
	// Default: 503 (Service Unavailable)
	StatusCode int

	// Message is the Problem Details detail returned when a request is shed.
	// Default: "Service overloaded"
	Message string

	// RetryAfter is sent in the Retry-After header when a request is shed.
	// Set to 0 to omit the header. Must not be negative.
	// Use a pointer to distinguish between "not set" and an explicit 0.
	// Default: 1s
	RetryAfter *time.Duration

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

// DefaultMaxKeys is the default maximum number of per-key limiters.
const DefaultMaxKeys = 1000

// DefaultConfig returns the default values for load shedding configuration.
func DefaultConfig() Config {
	return Config{
		MinLimit:          1,
		MaxLimit:          1000,
		InitialLimit:      10,
		Window:            time.Second,
		LongWindow:        10 * time.Second,
		IncreaseThreshold: 1,
		DecreaseThreshold: 2,
		MinSamples:        10,
		MaxSamples:        1024,
		IncreaseStep:      1,
		DecreaseFactor:    0.9,
		ProbeProbability:  0.1,
		FailureThreshold:  0.5,
		WarmupFactor:      2,
		MaxKeys:           new(DefaultMaxKeys),
		StatusCode:        http.StatusServiceUnavailable,
		Message:           "Service overloaded",
		RetryAfter:        new(time.Second),
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.MinLimit != 0 {
		d.MinLimit = c.MinLimit
	}
	if c.MaxLimit != 0 {
		d.MaxLimit = c.MaxLimit
	}
	if c.InitialLimit != 0 {
		d.InitialLimit = c.InitialLimit
	}
	if c.TargetLatency != 0 {
		d.TargetLatency = c.TargetLatency
	}
	if c.Window != 0 {
		d.Window = c.Window
	}
	if c.LongWindow != 0 {
		d.LongWindow = c.LongWindow
	}
	if c.IncreaseThreshold != 0 {
		d.IncreaseThreshold = c.IncreaseThreshold
	}
	if c.DecreaseThreshold != 0 {
		d.DecreaseThreshold = c.DecreaseThreshold
	}
	if c.MinSamples != 0 {
		d.MinSamples = c.MinSamples
	}
	if c.MaxSamples != 0 {
		d.MaxSamples = c.MaxSamples
	}
	if c.IncreaseStep != 0 {
		d.IncreaseStep = c.IncreaseStep
	}
	if c.DecreaseFactor != 0 {
		d.DecreaseFactor = c.DecreaseFactor
	}
	if c.MaxProbes != 0 {
		d.MaxProbes = c.MaxProbes
	}
	if c.ProbeProbability != 0 {
		d.ProbeProbability = c.ProbeProbability
	}
	if c.FailureThreshold != 0 {
		d.FailureThreshold = c.FailureThreshold
	}
	if c.Warmup != 0 {
		d.Warmup = c.Warmup
	}
	if c.WarmupFactor != 0 {
		d.WarmupFactor = c.WarmupFactor
	}
	if c.Jitter != 0 {
		d.Jitter = c.Jitter
	}
	if c.KeyExtractor != nil {
		d.KeyExtractor = c.KeyExtractor
	}
	if c.MaxKeys != nil {
		d.MaxKeys = zconfig.ClonePtr(c.MaxKeys)
	}
	if c.PriorityFunc != nil {
		d.PriorityFunc = c.PriorityFunc
	}
	if c.ReservedSlots != 0 {
		d.ReservedSlots = c.ReservedSlots
	}
	if c.StatusCode != 0 {
		d.StatusCode = c.StatusCode
	}
	if c.Message != "" {
		d.Message = c.Message
	}
	if c.RetryAfter != nil {
		d.RetryAfter = zconfig.ClonePtr(c.RetryAfter)
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}

	// Fill interdependent defaults when the field was not set. Explicitly set
	// values are validated later, so contradictory configuration fails early.
	if c.InitialLimit == 0 {
		d.InitialLimit = min(max(d.InitialLimit, d.MinLimit), d.MaxLimit)
	}
	if c.LongWindow == 0 {
		d.LongWindow = max(d.LongWindow, d.Window)
	}
	if c.MinSamples == 0 {
		d.MinSamples = min(d.MinSamples, d.MaxSamples)
	}
	if c.MaxSamples == 0 {
		d.MaxSamples = max(d.MaxSamples, d.MinSamples)
	}
	if c.DecreaseThreshold == 0 {
		d.DecreaseThreshold = max(d.DecreaseThreshold, d.IncreaseThreshold+1)
	}
	return d
}

// validateConfig rejects values that would make limits meaningless or
// contradictory.
func validateConfig(c Config) {
	if c.MinLimit <= 0 {
		panic("loadshed: min limit must be positive")
	}
	if c.MaxLimit < c.MinLimit {
		panic("loadshed: max limit must be at least the min limit")
	}
	if c.InitialLimit < c.MinLimit || c.InitialLimit > c.MaxLimit {
		panic("loadshed: initial limit must be within min and max limits")
	}
	if c.TargetLatency < 0 {
		panic("loadshed: target latency must not be negative")
	}
	if c.Window <= 0 {
		panic("loadshed: window must be positive")
	}
	if c.LongWindow < c.Window {
		panic("loadshed: long window must be at least the window")
	}
	if c.IncreaseThreshold <= 0 {
		panic("loadshed: increase threshold must be positive")
	}
	if c.DecreaseThreshold <= c.IncreaseThreshold {
		panic("loadshed: decrease threshold must be greater than increase threshold")
	}
	if c.MinSamples <= 0 {
		panic("loadshed: min samples must be positive")
	}
	if c.MaxSamples < c.MinSamples {
		panic("loadshed: max samples must be at least min samples")
	}
	if c.IncreaseStep <= 0 {
		panic("loadshed: increase step must be positive")
	}
	if c.DecreaseFactor <= 0 || c.DecreaseFactor >= 1 {
		panic("loadshed: decrease factor must be between 0 and 1 exclusive")
	}
	if c.MaxProbes < 0 {
		panic("loadshed: max probes must not be negative")
	}
	if c.ProbeProbability <= 0 || c.ProbeProbability > 1 {
		panic("loadshed: probe probability must be greater than 0 and at most 1")
	}
	if c.FailureThreshold <= 0 || c.FailureThreshold > 1 {
		panic("loadshed: failure threshold must be greater than 0 and at most 1")
	}
	if c.Warmup < 0 {
		panic("loadshed: warmup must not be negative")
	}
	if c.WarmupFactor < 1 {
		panic("loadshed: warmup factor must be at least 1")
	}
	if c.Jitter < 0 || c.Jitter >= 1 {
		panic("loadshed: jitter must be between 0 and 1 exclusive of 1")
	}
	if c.MaxKeys != nil && *c.MaxKeys < 0 {
		panic("loadshed: max keys must not be negative")
	}
	if c.ReservedSlots < 0 {
		panic("loadshed: reserved slots must not be negative")
	}
	if c.ReservedSlots >= c.MaxLimit {
		panic("loadshed: reserved slots must be below the max limit")
	}
	if c.StatusCode < http.StatusBadRequest || c.StatusCode > 599 {
		panic("loadshed: status code must be in the 400-599 range")
	}
	if c.RetryAfter != nil && *c.RetryAfter < 0 {
		panic("loadshed: retry after must not be negative")
	}
}
