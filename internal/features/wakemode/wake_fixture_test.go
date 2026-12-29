package wakemode

import (
	"github.com/tetetratra/smart-speaker/internal/states/globalsettings"
)

func newTestWakeStore(path string, duration Settings) (*Store, error) {
	settings, err := globalsettings.NewStore(globalsettings.Paths{WakeMode: path})
	if err != nil {
		return nil, err
	}
	return NewStore(settings, duration)
}
