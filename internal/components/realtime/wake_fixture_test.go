package realtime

import (
	"github.com/tetetratra/smart-speaker/internal/features/wakemode"
	"github.com/tetetratra/smart-speaker/internal/states/globalsettings"
)

func newTestWakeStore(path string, duration wakemode.Settings) (*wakemode.Store, error) {
	settings, err := globalsettings.NewStore(globalsettings.Paths{WakeMode: path})
	if err != nil {
		return nil, err
	}
	return wakemode.NewStore(settings, duration)
}
