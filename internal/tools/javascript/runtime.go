// Package javascript はスケジュールと自作アクションの同期JavaScriptを実行する。
package javascript

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"
)

const MaxDuration = 30 * time.Second
const MaxDepth = 64

type depthKey struct{}
type Call func(context.Context, string, map[string]any) (map[string]any, error)

var identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func ValidName(name string) bool {
	if len(name) > 64 || !identifier.MatchString(name) || name == "args" || name == "event" || name == "arguments" {
		return false
	}
	if v := goja.New().Get(name); v != nil {
		return false
	}
	_, err := Compile("\"use strict\"; function " + name + "() {}")
	return err == nil
}

func Compile(source string) (*goja.Program, error) {
	tree, err := parser.ParseFile(nil, "script.js", source, 0, parser.WithDisableSourceMaps)
	if err != nil {
		return nil, err
	}
	return goja.CompileAST(tree, false)
}

func Body(source string) string { return "(function(args) {\n\"use strict\";\n" + source + "\n})" }

// Run は呼び出し元の期限を引き継ぐ。深い循環呼び出しで期限前にメモリを使い切ることも防ぐ。
func Run(parent context.Context, source string, body bool, args map[string]any, event json.RawMessage, names []string, call Call) (map[string]any, error) {
	depth, _ := parent.Value(depthKey{}).(int)
	if depth >= MaxDepth {
		return nil, fmt.Errorf("アクションの呼び出しが%d段を超えました", MaxDepth)
	}
	ctx, cancel := context.WithTimeout(context.WithValue(parent, depthKey{}, depth+1), MaxDuration)
	defer cancel()
	if body {
		source = Body(source)
	}
	program, err := Compile(source)
	if err != nil {
		return nil, fmt.Errorf("JavaScriptの構文: %w", err)
	}
	vm := goja.New()
	vm.SetParserOptions(parser.WithDisableSourceMaps)
	_ = vm.Set("Promise", goja.Undefined())
	if len(event) > 0 {
		var value any
		if err := json.Unmarshal(event, &value); err != nil {
			return nil, err
		}
		_ = vm.Set("event", value)
	}
	for _, name := range names {
		if !ValidName(name) {
			return nil, fmt.Errorf("JavaScriptで呼べないアクション名: %s", name)
		}
		_ = vm.Set(name, func(fc goja.FunctionCall) goja.Value {
			if err := ctx.Err(); err != nil {
				panic(vm.NewGoError(err))
			}
			var input map[string]any
			raw, err := json.Marshal(fc.Argument(0).Export())
			if err != nil || json.Unmarshal(raw, &input) != nil || input == nil {
				panic(vm.NewTypeError("引数をJSONオブジェクトで指定してください"))
			}
			output, err := call(ctx, name, input)
			if err != nil {
				panic(vm.NewGoError(err))
			}
			if err := ctx.Err(); err != nil {
				panic(vm.NewGoError(err))
			}
			return vm.ToValue(output)
		})
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			vm.Interrupt(ctx.Err())
		case <-done:
		}
	}()
	value, err := vm.RunProgram(program)
	if err == nil && body {
		fn, ok := goja.AssertFunction(value)
		if !ok {
			return nil, fmt.Errorf("アクションを関数として実行できません")
		}
		value, err = fn(goja.Undefined(), vm.ToValue(args))
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("JavaScriptの実行期限: %w", ctx.Err())
	}
	if err != nil {
		return nil, fmt.Errorf("JavaScriptの実行: %w", err)
	}
	if !body {
		return nil, nil
	}
	var output map[string]any
	raw, err := json.Marshal(value.Export())
	if err != nil || json.Unmarshal(raw, &output) != nil || output == nil {
		return nil, fmt.Errorf("戻り値をJSONオブジェクトで返してください")
	}
	return output, nil
}
