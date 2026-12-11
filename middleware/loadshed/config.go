package loadshed

import (
	"net/http"
	"slices"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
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

	// MaxSamples is the maximum number of latency samples retained per
	// limiter. It bounds memory use.
	// Default: 1024
	MaxSamples int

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

	// ProbeProbability is the probability that a request that would otherwise
	// be shed is admitted as a probe when MaxProbes is greater than zero.
	// Default: 0.1
	ProbeProbability float64

	// FailureThreshold is the fraction of failed requests (5xx) in a window
	// that triggers a decrease when the limiter was recently saturated.
	// Default: 0.5
	FailureThreshold float64

	// Warmup is how long after startup the limit grows aggressively and is
	// never reduced. Set to 0 to disable warm-up.
	// Default: 0
	Warmup time.Duration

	// WarmupFactor multiplies the limit during warm-up.
	// Default: 2
	WarmupFactor float64

	// Jitter randomizes increases by this fraction to avoid synchronized
	// adjustments across instances. It must be between 0 and 1.
	// Default: 0
	Jitter float64

	// KeyExtractor returns the limiter key for a request. Each key gets an
	// independent limit. When nil, a single global limiter is used.
	// Default: nil
	KeyExtractor func(*http.Request) string

	// MaxKeys bounds the number of per-key limiters retained in memory.
	// The least recently used limiter without in-flight requests is evicted
	// when the limit is exceeded. Busy limiters are never evicted, so the
	// registry may temporarily grow beyond this bound.
	// Default: 1000
	MaxKeys int

	// PriorityFunc reports whether a request is high priority. High-priority
	// requests may use the full limit while low-priority requests are capped
	// at limit - ReservedSlots.
	// Default: nil (all requests are high priority)
	PriorityFunc func(*http.Request) bool

	// ReservedSlots is the number of concurrency slots reserved for
	// high-priority requests.
	// Default: 0
	ReservedSlots int

	// StatusCode is returned when a request is shed.
	// Default: 503 (Service Unavailable)
	StatusCode int

	// Message is the Problem Details detail returned when a request is shed.
	// Default: "Service overloaded"
	Message string

	// RetryAfter is sent in the Retry-After header when a request is shed.
	// Set to 0 to omit the header.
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
		MaxKeys:           1000,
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
	if c.MaxKeys != 0 {
		d.MaxKeys = c.MaxKeys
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
	return d
}

// normalizeConfig clamps values to safe ranges and fills in defaults.
func normalizeConfig(c Config) Config {
	if c.MinLimit <= 0 {
		c.MinLimit = DefaultConfig().MinLimit
	}
	if c.MaxLimit <= 0 {
		c.MaxLimit = DefaultConfig().MaxLimit
	}
	if c.MaxLimit < c.MinLimit {
		c.MaxLimit = c.MinLimit
	}
	if c.InitialLimit <= 0 {
		c.InitialLimit = DefaultConfig().InitialLimit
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
		c.Window = DefaultConfig().Window
	}
	if c.LongWindow <= 0 {
		c.LongWindow = DefaultConfig().LongWindow
	}
	if c.LongWindow < c.Window {
		c.LongWindow = c.Window
	}
	if c.IncreaseThreshold <= 0 {
		c.IncreaseThreshold = DefaultConfig().IncreaseThreshold
	}
	if c.DecreaseThreshold <= c.IncreaseThreshold {
		c.DecreaseThreshold = c.IncreaseThreshold + 1
	}
	if c.MinSamples < 1 {
		c.MinSamples = DefaultConfig().MinSamples
	}
	if c.MaxSamples <= 0 {
		c.MaxSamples = DefaultConfig().MaxSamples
	}
	if c.MaxSamples < c.MinSamples {
		c.MaxSamples = c.MinSamples
	}
	if c.IncreaseStep <= 0 {
		c.IncreaseStep = DefaultConfig().IncreaseStep
	}
	if c.DecreaseFactor <= 0 || c.DecreaseFactor >= 1 {
		c.DecreaseFactor = DefaultConfig().DecreaseFactor
	}
	if c.MaxProbes < 0 {
		c.MaxProbes = 0
	}
	if c.ProbeProbability <= 0 || c.ProbeProbability > 1 {
		c.ProbeProbability = DefaultConfig().ProbeProbability
	}
	if c.FailureThreshold <= 0 || c.FailureThreshold > 1 {
		c.FailureThreshold = DefaultConfig().FailureThreshold
	}
	if c.Warmup < 0 {
		c.Warmup = 0
	}
	if c.WarmupFactor <= 1 {
		c.WarmupFactor = DefaultConfig().WarmupFactor
	}
	if c.Jitter < 0 || c.Jitter >= 1 {
		c.Jitter = 0
	}
	if c.MaxKeys <= 0 {
		c.MaxKeys = DefaultConfig().MaxKeys
	}
	if c.ReservedSlots < 0 {
		c.ReservedSlots = 0
	}
	if c.ReservedSlots >= c.MaxLimit {
		c.ReservedSlots = c.MaxLimit - 1
	}
	if c.StatusCode < 400 || c.StatusCode > 599 {
		c.StatusCode = DefaultConfig().StatusCode
	}
	if c.Message == "" {
		c.Message = DefaultConfig().Message
	}
	if c.RetryAfter == nil {
		c.RetryAfter = new(*DefaultConfig().RetryAfter)
	}
	if *c.RetryAfter < 0 {
		c.RetryAfter = new(time.Duration(0))
	}
	return c
}
