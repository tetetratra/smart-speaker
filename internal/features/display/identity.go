package display

import (
	"github.com/google/uuid"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// 拡張由来の接続を一般のWebページと区別する。ブラウザ操作・カメラ共有が同じ基準を使う。
var extensionOrigin = regexp.MustCompile(`^chrome-extension://[a-p]{32}$`)

func IsChromeExtensionOrigin(origin string) bool { return extensionOrigin.MatchString(origin) }

// 端末キーはブラウザプロファイルが生成する識別子。物理機器の認証情報ではない。
func Key(raw string) string {
	if id, err := uuid.Parse(raw); err == nil {
		return id.String()
	}
	return ""
}
func RequestIdentity(r *http.Request) (key, name string) {
	key = Key(r.URL.Query().Get("device_key"))
	if key == "" {
		if cookie, err := r.Cookie("device_key"); err == nil {
			key = Key(cookie.Value)
		}
	}
	if cookie, err := r.Cookie("display_name"); err == nil {
		name, _ = url.PathUnescape(cookie.Value)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = NameFromUserAgent(r.UserAgent())
	}
	return key, name
}
