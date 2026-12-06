package config

// OrDefault returns the value pointed to by p, or defaultVal when p is nil.
// It is used for optional config fields where nil means "not set" and a zero
// value is meaningful.
func OrDefault[T any](p *T, defaultVal T) T {
	if p == nil {
		return defaultVal
	}
	return *p
}
