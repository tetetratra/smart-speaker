package tts

import (
	"github.com/tetetratra/smart-speaker/internal/states/globalsettings"
)

func newTestSelector(cfg Config) (*Selector, error) {
	settings, err := globalsettings.NewStore(globalsettings.Paths{TTS: cfg.StorePath})
	if err != nil {
		return nil, err
	}
	return NewSelector(cfg, settings)
}
