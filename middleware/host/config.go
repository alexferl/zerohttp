package host

import "slices"

// Config allows customization of Host header validation
type Config struct {
	// AllowedHosts is a list of allowed host values (e.g., "api.example.com", "example.com").
	// If empty, all hosts are allowed (no validation).
	// Default: []
	AllowedHosts []string

	// AllowSubdomains allows any subdomain of the hosts in AllowedHosts.
	// For example, if "example.com" is in AllowedHosts and AllowSubdomains is true,
	// then "api.example.com", "www.example.com", etc. are all valid.
	// Default: false
	AllowSubdomains bool

	// StrictPort requires the Host header to include a port if the server is
	// running on a non-standard port (i.e., not 80 or 443).
	// Requires Port to be set to the server's port.
	// Default: false
	StrictPort bool

	// Port is the port the server is listening on (e.g., 8080).
	// Used with StrictPort to validate the Host header includes the port.
	// Default: 0
	Port int

	// StatusCode is the HTTP status code returned for invalid hosts.
	// Default: 400 (Bad Request)
	StatusCode int

	// Message is the error message returned for invalid hosts.
	// Default: "Invalid Host header"
	Message string

	// ExcludedPaths contains paths to skip host validation.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where host validation is explicitly applied.
	// If set, host validation will only occur for paths matching these patterns.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// If empty, host validation applies to all paths (subject to ExcludedPaths).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string
}

// DefaultConfig returns default values for host validation
func DefaultConfig() Config {
	return Config{
		AllowedHosts:    []string{},
		AllowSubdomains: false,
		StrictPort:      false,
		StatusCode:      400,
		Message:         "Invalid Host header",
		ExcludedPaths:   []string{},
		IncludedPaths:   []string{},
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.AllowedHosts != nil {
		d.AllowedHosts = slices.Clone(c.AllowedHosts)
	}
	if c.AllowSubdomains {
		d.AllowSubdomains = true
	}
	if c.StrictPort {
		d.StrictPort = true
	}
	if c.Port != 0 {
		d.Port = c.Port
	}
	if c.StatusCode != 0 {
		d.StatusCode = c.StatusCode
	}
	if c.Message != "" {
		d.Message = c.Message
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	return d
}
