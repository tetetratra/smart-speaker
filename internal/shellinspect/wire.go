// Package shellinspect はランナーの読み取り専用画面で本体とランナーが交換する値を定める。
package shellinspect

const (
	StatusPath  = "/inspect"
	UpdatesPath = "/inspect/updates"
	UpdateLine  = "data: changed"
	MaxBody     = 512 << 10
)

type Status struct {
	Enabled bool     `json:"enabled"`
	Configs []Config `json:"configs,omitempty"`
	Profile *Profile `json:"profile,omitempty"`
	Volumes []Volume `json:"volumes,omitempty"`
}

type Config struct {
	Name      string `json:"name"`
	State     string `json:"state"`
	Content   string `json:"content,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

type Profile struct {
	State     string   `json:"state"`
	Packages  []string `json:"packages,omitempty"`
	Truncated bool     `json:"truncated,omitempty"`
}

type Volume struct {
	Path      string `json:"path"`
	State     string `json:"state"`
	Tree      string `json:"tree,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}
