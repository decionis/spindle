package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"

	"spindle.local/spindle/internal/termshare/reason"
)

// N7: the CLI names a stop reason only with the keys of the reason package. A
// string literal here could drift from the texts viewers read.
func TestShareCLIUsesOnlyTheSharedReasonKeys(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "share.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || (sel.Sel.Name != "end" && sel.Sel.Name != "setCode") {
			return true
		}
		arg := call.Args[len(call.Args)-1] // the code is the last argument of both
		calls++
		if lit, ok := arg.(*ast.BasicLit); ok {
			t.Errorf("%s: the stop code %s is a string literal; use a reason.Key constant", fset.Position(lit.Pos()), lit.Value)
		}
		return true
	})
	if calls < 8 {
		t.Fatalf("found only %d stop calls in share.go; the scan is not looking at the right calls", calls)
	}
}

// Every key the CLI can send maps to fixed viewer text on the gateway.
func TestEveryCLIStopKeyHasFixedViewerText(t *testing.T) {
	for _, key := range []string{reason.KeyStopped, reason.KeyExited, reason.KeyTimeLimit, reason.KeyLost, reason.KeyBehind} {
		text, ok := reason.Text(key)
		if !ok || !reason.Fixed(text) {
			t.Errorf("key %q has no fixed text", key)
		}
	}
}
