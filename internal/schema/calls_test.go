package schema

import (
	"strings"
	"testing"

	"github.com/goi-gui/goi/internal/syntax"
)

// TestCallDiagnostics pins the messages for a call the design cannot make: a
// missing store, handler, setup function or prop, a wrong arity, and a result
// that does not fit where it is used. Each case is a whole file so the context
// (store, setup, props) is the one a reader would write.
func TestCallDiagnostics(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{
			"unknown store",
			"store Test {\n\tvalue func() uint\n}\nWindow { Rectangle { width: store.Nope.value() } }",
			`no store "Nope"`,
		},
		{
			"unknown handler",
			"store Test {\n\tvalue func() uint\n}\nWindow { Rectangle { width: store.Test.nope() } }",
			`has no handler "nope"`,
		},
		{
			"value is not a handler",
			"store Test {\n\tcount uint\n}\nWindow { Rectangle { width: store.Test.count() } }",
			"is a value, not a handler",
		},
		{
			"store handler arity",
			"store Test {\n\tpair func(a uint) uint\n}\nWindow { Rectangle { width: store.Test.pair() } }",
			"takes 1 argument(s), got 0",
		},
		{
			"store result does not fit",
			"store Test {\n\tlabel func() string\n}\nWindow { Rectangle { width: store.Test.label() } }",
			"returns string, not number",
		},
		{
			"unknown setup function",
			"setup {\n\tfunc shown() {}\n}\nWindow { Rectangle { width: setup.nope() } }",
			`no setup function "nope"`,
		},
		{
			"prop is a value",
			"props {\n\tn uint\n}\nColumn { Rectangle { width: props.n() } }",
			"is a value, not a handler",
		},
		{
			"prop handler arity",
			"props {\n\tonOpen func(id string) uint\n}\nColumn { Rectangle { width: props.onOpen() } }",
			"onOpen takes 1 argument(s), got 0",
		},
		{
			"call on a node id",
			"Window { Rectangle { width: other.tapped() } }",
			`a call on "other" is an event, not a value`,
		},
		{
			"unknown builtin",
			"Window { Rectangle { width: nope(1) } }",
			"is not a builtin",
		},
		{
			"builtin needs at least one",
			"Window { Rectangle { width: max() } }",
			"max takes at least 1 argument(s), got 0",
		},
		{
			"builtin takes exactly one",
			"Window { Rectangle { width: len() } }",
			"len takes 1 argument(s), got 0",
		},
		{
			"call result cannot name an id",
			"store Test {\n\tlabel func() string\n}\nWindow { Button { id: store.Test.label() } }",
			"cannot come from a call",
		},
		{
			"string result in a bool slot",
			"setup {\n\tfunc label() string { return \"\" }\n}\nWindow { Rectangle { visible: label() } }",
			"not bool; compare it",
		},
		{
			"call returns nothing",
			"store Test {\n\topen func()\n}\nWindow { Rectangle { width: store.Test.open() } }",
			"returns nothing; a value needs a result",
		},
		{
			"router action is not a value",
			"Window { Text { text: router.push(\"/x\") } }",
			"router.push is an action, not a value",
		},
		{
			"router read arity",
			"Window { Text { text: router.param() } }",
			"router.param takes 1 argument(s), got 0",
		},
		{
			"unknown router method",
			"Window { Text { text: router.nope(\"id\") } }",
			`router has no method "nope"`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, diag := syntax.Parse([]byte(tc.src))
			if !diag.Empty() {
				t.Fatalf("parse: %v", diag.Format("<src>", []byte(tc.src)))
			}
			_, diag = Validate(f)
			if diag.Empty() {
				t.Fatal("expected a diagnostic")
			}
			if got := diag.Format("<src>", []byte(tc.src)); !strings.Contains(got, tc.want) {
				t.Fatalf("diagnostic = %s, want it to contain %q", got, tc.want)
			}
		})
	}
}

// TestCallDiagnosticsAccepted is the other half: the calls that must stay
// quiet, so a stricter check never rejects a working design.
func TestCallDiagnosticsAccepted(t *testing.T) {
	good := []string{
		"store Test {\n\topen func()\n\tvalue func() uint\n}\nWindow { Button { onClick: store.Test.open } Rectangle { width: store.Test.value() } }",
		"Window { Rectangle { width: len([1, 2, 3]) } }",
		"Window { Rectangle { width: max(120, min(window.width / 3, 480)) } }",
		"setup {\n\tfunc pair(a, b uint) uint { return a + b }\n}\nWindow { Column { gap: pair(1, 2) } }",
		"props {\n\tonOpen func(id string)\n}\nColumn { Button { onClick: func() { props.onOpen(\"x\") } } }",
		"Window { Router { path: \"/users/42?tab=posts\" Route { path: \"/users/:id\" Text { text: router.param(\"id\") } } } }",
		"Window { Text { text: router.query(\"tab\") } }",
		"Window { Text { text: formatf(\"%s:%s\", router.param(\"id\"), router.query(\"tab\")) } }",
	}
	for _, src := range good {
		f, diag := syntax.Parse([]byte(src))
		if !diag.Empty() {
			t.Fatalf("parse %q: %v", src, diag.Format("<src>", []byte(src)))
		}
		if _, diag := Validate(f); !diag.Empty() {
			t.Fatalf("valid design rejected:\n%s\n%s", src, diag.Format("<src>", []byte(src)))
		}
	}
}

// TestPropsCallInTheEntryFile: a Window file has no props, and the message says
// so instead of listing every prop as unknown.
func TestPropsCallInTheEntryFile(t *testing.T) {
	src := "Window { Rectangle { width: props.n() } }"
	f, diag := syntax.Parse([]byte(src))
	if !diag.Empty() {
		t.Fatalf("parse: %v", diag.Format("<src>", []byte(src)))
	}
	_, diag = ValidateEntry(f)
	if diag.Empty() || !strings.Contains(diag.Format("<src>", []byte(src)), "only an imported fragment receives props") {
		t.Fatalf("diagnostic = %v", diag)
	}
}
