package validator

import (
	"errors"
	"reflect"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

type cyclicNode struct {
	Value string `validate:"required"`
	Next  *cyclicNode
}

type depthNode struct {
	Name  string `validate:"required"`
	Child *depthNode
}

type noRulesInner struct {
	Name string
}

type noRulesOuter struct {
	Inner noRulesInner
}

type rulesLeaf struct {
	Name string `validate:"required"`
}

type rulesWrapper struct {
	Leaf rulesLeaf
}

type noRulesCycle struct {
	Next *noRulesCycle
}

type rulesCycle struct {
	Value string `validate:"required"`
	Next  *rulesCycle
}

func TestValidation_CyclicValueTerminates(t *testing.T) {
	node := &cyclicNode{}
	node.Next = node

	err := New().Struct(node)
	zhtest.AssertError(t, err)

	var ve ValidationErrors
	zhtest.AssertTrue(t, errors.As(err, &ve))
	zhtest.AssertGreater(t, len(ve.FieldErrors("value")), 0)
}

func TestValidation_ValidCyclicValueTerminates(t *testing.T) {
	node := &cyclicNode{Value: "ok"}
	node.Next = node

	zhtest.AssertNoError(t, New().Struct(node))
}

func TestValidation_DepthLimit(t *testing.T) {
	root := &depthNode{Name: "ok"}
	current := root
	for range 10 {
		current.Child = &depthNode{Name: "ok"}
		current = current.Child
	}

	err := New(Config{MaxDepth: 5}).Struct(root)
	zhtest.AssertErrorContains(t, err, "maximum validation depth of 5 exceeded")
}

func TestNew_Config(t *testing.T) {
	zhtest.AssertPanicContains(t, func() {
		New(Config{}, Config{})
	}, "at most one Config")

	v := New(Config{MaxDepth: 7}).(*defaultValidator)
	zhtest.AssertEqual(t, 7, v.maxDepth)

	v = New().(*defaultValidator)
	zhtest.AssertEqual(t, DefaultMaxDepth, v.maxDepth)

	v = New(Config{MaxDepth: -1}).(*defaultValidator)
	zhtest.AssertEqual(t, DefaultMaxDepth, v.maxDepth)
}

func TestNeedsValidation(t *testing.T) {
	tests := []struct {
		name string
		typ  reflect.Type
		want bool
	}{
		{
			name: "rules free",
			typ:  reflect.TypeFor[noRulesOuter](),
			want: false,
		},
		{
			name: "transitive rule",
			typ:  reflect.TypeFor[rulesWrapper](),
			want: true,
		},
		{
			name: "rules free cycle",
			typ:  reflect.TypeFor[noRulesCycle](),
			want: false,
		},
		{
			name: "cycle with rule",
			typ:  reflect.TypeFor[rulesCycle](),
			want: true,
		},
		{
			name: "struct with rule",
			typ:  reflect.TypeFor[rulesLeaf](),
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.want, Registry.GetTypeInfo(tt.typ).needsValidation())
		})
	}
}

func TestFieldNameCanonical(t *testing.T) {
	type Request struct {
		UserName string `validate:"required"`
		Email    string `json:"email_address" validate:"required"`
		Display  string `json:"display_name,omitempty" validate:"required"`
	}

	err := New().Struct(&Request{})
	zhtest.AssertError(t, err)

	var ve ValidationErrors
	zhtest.AssertTrue(t, errors.As(err, &ve))

	// Fields without a JSON tag use the same snake_case fallback as binding.
	zhtest.AssertGreater(t, len(ve.FieldErrors("user_name")), 0)
	// JSON tags win when present, with options stripped.
	zhtest.AssertGreater(t, len(ve.FieldErrors("email_address")), 0)
	zhtest.AssertGreater(t, len(ve.FieldErrors("display_name")), 0)
	// The Go field names are not used.
	zhtest.AssertEqual(t, 0, len(ve.FieldErrors("UserName")))
	zhtest.AssertEqual(t, 0, len(ve.FieldErrors("Email")))
}
