package schedules

import (
	"context"
	"encoding/json"
	"github.com/tetetratra/smart-speaker/internal/features/actions"
)

const eventSchema = `{"type":"object","properties":{"event":{"type":"object"}},"required":["event"],"additionalProperties":false}`

func newTestService(path string, deliver func(context.Context, Delivery) error) (*Service, error) {
	s, err := New(path, deliver)
	if err != nil {
		return nil, err
	}
	s.SetActions(func() []actions.Action {
		list := []actions.Action{}
		for _, id := range []string{"first", "second", "failed"} {
			list = append(list, actions.Action{ID: id, Kind: "custom", Spec: actions.Spec{Name: id, ShortDescription: id, Parameters: json.RawMessage(eventSchema)}})
		}
		return list
	})
	return s, nil
}
