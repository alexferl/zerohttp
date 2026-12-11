package zerohttp

// BindOption configures a single binding call. Options are passed to the
// methods of [Binder] and to [BindAndValidate].
type BindOption func(*bindConfig)

// UnknownFields controls how binding treats input keys that do not match a
// destination field.
type UnknownFields int

const (
	// UnknownFieldsReject returns an error when the input contains a key
	// without a matching destination field. This is the default for JSON
	// binding and produces a 422 response through the error handler.
	UnknownFieldsReject UnknownFields = iota

	// UnknownFieldsIgnore silently ignores keys without a matching
	// destination field. This is the default for form, query, and
	// multipart binding.
	UnknownFieldsIgnore
)

// bindConfig is the per-call binding configuration.
type bindConfig struct {
	unknownFields UnknownFields
	maxMemory     int64
	maxFiles      int
}

// WithUnknownFields sets the unknown-key policy for this binding call.
//
// JSON rejects unknown fields by default; pass [UnknownFieldsIgnore] to allow
// extra members. Form, query, and multipart binding ignore unknown keys by
// default; pass [UnknownFieldsReject] to reject them with the same 422 error
// as strict JSON binding. Unknown form and query keys are checked against the
// values the binder actually sees, including query parameters for form
// requests.
func WithUnknownFields(policy UnknownFields) BindOption {
	return func(cfg *bindConfig) {
		cfg.unknownFields = policy
	}
}

// WithMaxMemory sets the maximum number of bytes of multipart file content
// stored in memory before the parser spills to temporary files. The default
// is [DefaultMultipartMaxMemory]. Zero or a negative value stores file content
// on disk.
func WithMaxMemory(bytes int64) BindOption {
	return func(cfg *bindConfig) {
		cfg.maxMemory = bytes
	}
}

// WithMaxFiles limits the number of file parts a multipart form may contain.
// The default is zero, which leaves the parser's built-in limit in place.
// A negative value also leaves the parser's limit in place.
func WithMaxFiles(count int) BindOption {
	return func(cfg *bindConfig) {
		cfg.maxFiles = count
	}
}

// applyBindOptions applies opts to defaults and returns the result.
func applyBindOptions(defaults bindConfig, opts []BindOption) bindConfig {
	for _, opt := range opts {
		if opt != nil {
			opt(&defaults)
		}
	}
	return defaults
}
