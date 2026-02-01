package js

import (
	"testing"

	"github.com/dop251/goja"
)

// Transpile is intended to be implemented in js.go
// For now, these tests will fail until Transpile is added.

func TestTranspileModernFeatures(t *testing.T) {
	tests := []struct {
		name     string
		es6      string
		expected string // resulting value of 'v'
	}{
		{
			name:     "const_let",
			es6:      "const x = 1; let y = 2; var v = x + y;",
			expected: "3",
		},
		{
			name:     "arrow_function",
			es6:      "const add = (a, b) => a + b; var v = add(5, 5);",
			expected: "10",
		},
		{
			name:     "template_literal",
			es6:      "const name = 'world'; var v = `hello ${name}`;",
			expected: "hello world",
		},
		{
			name:     "destructuring",
			es6:      "const obj = {a: 1, b: 2}; const {a, b} = obj; var v = a + b;",
			expected: "3",
		},
		{
			name:     "spread_operator",
			es6:      "const a = [1, 2]; const b = [...a, 3]; var v = b.length;",
			expected: "3",
		},
		{
			name: "class_syntax",
			es6: `
				class Person {
					constructor(name) { this.name = name; }
					greet() { return 'hi ' + this.name; }
				}
				const p = new Person('bob');
				var v = p.greet();
			`,
			expected: "hi bob",
		},
		{
			name: "async_await",
			es6: `
				async function foo() {
					return 42;
				}
				var v;
				foo().then(res => { v = res; });
			`,
			expected: "42",
		},
		{
			name: "array_includes",
			es6: `
				const a = [1, 2, 3];
				var v = a.includes(2) ? "yes" : "no";
			`,
			expected: "yes",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			es5, err := transpile(tt.es6)
			if err != nil {
				t.Fatalf("transpile error: %v", err)
			}
			t.Logf("Transpiled code for %s:\n%s", tt.name, es5)

			vm := goja.New()
			_, err = vm.RunString(es5)
			if err != nil {
				t.Fatalf("execution error on es5: %v\nES5 Code:\n%s", err, es5)
			}

			res := vm.Get("v").String()
			if res != tt.expected {
				t.Errorf("got %v, want %v", res, tt.expected)
			}
		})
	}
}

// We can add a more "property-like" test by randomly combining these features
// but for JS, specific feature testing is more meaningful than random strings.
