package ttsselection

import (
	"github.com/tetetratra/smart-speaker/internal/components/tts"
	"github.com/tetetratra/smart-speaker/internal/states/globalsettings"
)

func newTestSelector(cfg tts.Config) (*tts.Selector, error) {
	settings, err := globalsettings.NewStore(globalsettings.Paths{TTS: cfg.StorePath})
	if err != nil {
		return nil, err
	}
	return tts.NewSelector(cfg, settings)
}
