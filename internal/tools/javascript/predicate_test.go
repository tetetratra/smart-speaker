package javascript

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestPredicateUsesOnlyReadOnlyJSONValues(t *testing.T) {
	args := map[string]any{"data": []any{map[string]any{"n": 2.0}}}
	source := `return Object.isFrozen(args) && Object.isFrozen(args.data) &&
		Object.isFrozen(args.data[0]) && JSON.stringify(args) === '{"data":[{"n":2}]}';`
	if got, err := RunPredicate(t.Context(), source, args); !got || err != nil {
		t.Fatal(got, err)
	}
	if got, err := RunPredicate(t.Context(), `args.data[0].n = 99; return true;`, args); got || err == nil {
		t.Fatal(got, err)
	}
	if !reflect.DeepEqual(args, map[string]any{"data": []any{map[string]any{"n": 2.0}}}) {
		t.Fatal(args)
	}
}

func TestPredicateInheritsShorterContext(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Millisecond)
	defer cancel()
	if got, err := RunPredicate(ctx, "for (;;) {}", nil); got || err == nil {
		t.Fatal(got, err)
	}
}
