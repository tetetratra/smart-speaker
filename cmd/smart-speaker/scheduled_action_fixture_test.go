package main

import (
	"context"
	"encoding/json"
	"github.com/tetetratra/smart-speaker/internal/features/actions"
	"github.com/tetetratra/smart-speaker/internal/types"
	"path/filepath"
	"testing"
)

const fixtureEventSchema = `{"type":"object","properties":{"event":{"type":"object"}},"required":["event"],"additionalProperties":false}`

func fixtureActionRuntime(t *testing.T, deliver func(context.Context, types.ConversationInput) error) *actions.Runtime {
	t.Helper()
	store, err := actions.New(filepath.Join(t.TempDir(), "actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	return &actions.Runtime{Store: store, Deliver: deliver}
}
func scheduledFixture(t *testing.T, r *actions.Runtime, name, desc, body string) actions.Action {
	t.Helper()
	a, err := r.Store.Save("", actions.Spec{Name: name, Description: desc, ShortDescription: desc, Parameters: json.RawMessage(fixtureEventSchema), Script: body + "\nreturn {};"})
	if err != nil {
		t.Fatal(err)
	}
	return a
}
