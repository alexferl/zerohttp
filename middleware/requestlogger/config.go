package requestlogger

import (
	"log/slog"
	"net/http"
	"slices"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

// LogField represents a field to log.
type LogField string

const (
	FieldMethod        LogField = "method"
	FieldURI           LogField = "uri"
	FieldPath          LogField = "path"
	FieldHost          LogField = "host"
	FieldProtocol      LogField = "protocol"
	FieldReferer       LogField = "referer"
	FieldUserAgent     LogField = "user_agent"
	FieldStatus        LogField = "status"
	FieldDurationNS    LogField = "duration_ns"
	FieldDurationHuman LogField = "duration_human"
	FieldRemoteAddr    LogField = "remote_addr"
	FieldClientIP      LogField = "client_ip"
	FieldRequestID     LogField = "request_id"
	FieldRequestBody   LogField = "request_body"
	FieldResponseBody  LogField = "response_body"
)

// Config allows customization of request logging.
type Config struct {
	// Logger is the logger used to write request logs.
	// Default: nil (slog.Default() is used)
	Logger *slog.Logger

	// Enabled determines if request logging is enabled at all.
	// When false, no request logging occurs.
	// Use a pointer to distinguish between "not set" and "explicitly set to false".
	// Default: true
	Enabled *bool

	// LogErrors determines if errors should be logged.
	// Use a pointer to distinguish between "not set" and explicitly false so a
	// partial config does not disable the default.
	// Default: true
	LogErrors *bool

	// Fields to include in logs.
	// Default: all fields
	Fields []LogField

	// ExcludedPaths contains paths to skip logging (e.g., health checks).
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where body logging is explicitly allowed.
	// If set, body logging (LogRequestBody/LogResponseBody) will only occur
	// for paths matching these patterns. Supports exact matches and prefixes (ending with /).
	// If empty, body logging applies to all paths (subject to ExcludedPaths).
	// Default: []
	IncludedPaths []string

	// LogRequestBody enables logging of request bodies.
	// This is opt-in due to performance and security considerations.
	// Default: false
	LogRequestBody bool

	// LogResponseBody enables logging of response bodies.
	// This is opt-in due to performance and security considerations.
	// Default: false
	LogResponseBody bool

	// MaxBodySize is the maximum number of bytes to log for request/response
	// bodies. Body logging is enabled only when this is positive. Zero and
	// negative values disable it, so a body log buffer is never unbounded.
	// Use a pointer to distinguish between "not set" and an explicit 0.
	// Default: 1024 (1KB)
	MaxBodySize *int

	// SensitiveFields contains field names (case-insensitive) whose values
	// should be masked. Masking applies to request and response body logs and
	// to query parameters in the uri and referer fields (for example
	// "password", "token", "secret").
	// Default: common sensitive field names
	SensitiveFields []string

	// CustomFields allows adding arbitrary fields to request logs.
	// Called once per request after the handler completes.
	// Return nil or empty slice if no custom fields needed.
	CustomFields func(r *http.Request) []any
}

// DefaultSensitiveFields returns common sensitive field names that should be masked.
// These are case-insensitive matches.
func DefaultSensitiveFields() []string {
	return []string{
		"password",
		"passwd",
		"pwd",
		"secret",
		"token",
		"api_key",
		"apikey",
		"access_token",
		"refresh_token",
		"id_token",
		"authorization",
		"auth",
		"credential",
		"credentials",
		"private_key",
		"privatekey",
		"ssh_key",
		"sshkey",
		"credit_card",
		"creditcard",
		"cc_number",
		"cvv",
		"ssn",
		"dob",
	}
}

// DefaultConfig returns the default values for request logging configuration.
func DefaultConfig() Config {
	return Config{
		Enabled:   new(true),
		LogErrors: new(true),
		Fields: []LogField{
			FieldMethod,
			FieldURI,
			FieldPath,
			FieldHost,
			FieldProtocol,
			FieldReferer,
			FieldUserAgent,
			FieldStatus,
			FieldDurationNS,
			FieldDurationHuman,
			FieldRemoteAddr,
			FieldClientIP,
			FieldRequestID,
		},
		ExcludedPaths:   []string{},
		IncludedPaths:   []string{},
		MaxBodySize:     new(1024), // 1KB default
		SensitiveFields: DefaultSensitiveFields(),
	}
}

// WithDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) WithDefaults() Config {
	d := DefaultConfig()
	if c.Logger != nil {
		d.Logger = c.Logger
	}
	if c.Enabled != nil {
		d.Enabled = zconfig.ClonePtr(c.Enabled)
	}
	if c.LogErrors != nil {
		d.LogErrors = zconfig.ClonePtr(c.LogErrors)
	}
	if c.Fields != nil {
		d.Fields = slices.Clone(c.Fields)
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	if c.LogRequestBody {
		d.LogRequestBody = true
	}
	if c.LogResponseBody {
		d.LogResponseBody = true
	}
	if c.MaxBodySize != nil {
		d.MaxBodySize = zconfig.ClonePtr(c.MaxBodySize)
	}
	if c.SensitiveFields != nil {
		d.SensitiveFields = slices.Clone(c.SensitiveFields)
	}
	if c.CustomFields != nil {
		d.CustomFields = c.CustomFields
	}
	return d
}
