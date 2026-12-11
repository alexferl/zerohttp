package validator

import (
	"fmt"
	"reflect"
	"sync"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestRegister_BuiltinCollisionPanics(t *testing.T) {
	v := New()

	zhtest.AssertPanicContains(t, func() {
		v.Register("required", func(reflect.Value, string) error { return nil })
	}, "already registered")
}

func TestRegister_OverrideBuiltin(t *testing.T) {
	type Request struct {
		Name string `validate:"required"`
	}

	v := New()
	v.Register("required", func(reflect.Value, string) error {
		return nil
	}, WithOverride())

	// The overridden rule never fails, so a missing name is now valid.
	zhtest.AssertNoError(t, v.Struct(&Request{}))
}

func TestRegister_DuplicateCustomPanics(t *testing.T) {
	v := New()
	rule := func(reflect.Value, string) error { return nil }

	v.Register("custom", rule)
	zhtest.AssertPanicContains(t, func() {
		v.Register("custom", rule)
	}, "already registered")

	// Overriding the custom name must not panic.
	v.Register("custom", rule, WithOverride())
}

func TestRegister_NilFuncPanics(t *testing.T) {
	v := New()

	zhtest.AssertPanicContains(t, func() {
		v.Register("custom", nil)
	}, "nil validation function")
}

func TestRegister_Concurrent(t *testing.T) {
	const count = 100

	v := New().(*defaultValidator)
	initial := len(v.validators.Load().(map[string]ValidationFunc))

	var wg sync.WaitGroup
	wg.Add(count)
	for i := range count {
		go func(i int) {
			defer wg.Done()
			v.Register(fmt.Sprintf("custom%d", i), func(reflect.Value, string) error { return nil })
		}(i)
	}
	wg.Wait()

	registered := v.validators.Load().(map[string]ValidationFunc)
	zhtest.AssertEqual(t, initial+count, len(registered))
	for i := range count {
		_, ok := registered[fmt.Sprintf("custom%d", i)]
		zhtest.AssertTrue(t, ok)
	}
}
