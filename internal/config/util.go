package config

import "strconv"

// OrDefault returns the value pointed to by p, or defaultVal when p is nil.
// It is used for optional config fields where nil means "not set" and a zero
// value is meaningful.
func OrDefault[T any](p *T, defaultVal T) T {
	if p == nil {
		return defaultVal
	}
	return *p
}

// ClonePtr returns a copy of the value pointed to by p. A nil pointer stays
// nil, so an explicit zero value and an unset field remain distinguishable.
func ClonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// SingleConfig returns the single config from cfg and reports whether one was
// supplied. Constructors accept zero or one config; passing more is a
// programming error and panics instead of silently dropping the extras.
func SingleConfig[T any](name string, cfg []T) (T, bool) {
	if len(cfg) > 1 {
		panic(name + ": accepts at most one config, got " + strconv.Itoa(len(cfg)))
	}
	if len(cfg) == 0 {
		var zero T
		return zero, false
	}
	return cfg[0], true
}
