package scripts

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// de0d1531で直したデプロイ障害を再現する。本番の隔離シェルCompose定義が置き去りになり、
// --remove-orphansが既存のシェルコンテナを削除した。実際のスクリプトを
// 偽docker/ssh/npmで実行し、設定と全デプロイ操作を契約として検証する。
func TestDeployKeepsShellComposeAndRestoresContext(t *testing.T) {
	script, err := filepath.Abs("deploy.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"success", "up-failed", "missing-config", "missing-env"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			bin := filepath.Join(dir, "bin")
			if err = os.Mkdir(bin, 0700); err != nil {
				t.Fatal(err)
			}
			fixture := func(path, body string, mode os.FileMode) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, path), []byte(body), mode); err != nil {
					t.Fatal(err)
				}
			}
			if mode != "missing-config" {
				fixture("config.yaml", "fixture: true\n", 0600)
			}
			if mode != "missing-env" {
				fixture(".env", "OPENAI_API_KEY=fixture\n", 0600)
			}
			fixture("context", "developer", 0600)
			fixture("bin/docker", `#!/bin/bash
set -eu
printf 'docker %s | context=%s | ips=%s\n' "$*" "$( < "$FIXTURE/context" )" "${RTC_ICE_ADVERTISE_IPS:-}" >> "$FIXTURE/calls"
case "$*" in
 "context inspect production --format {{ (index .Endpoints \"docker\").Host }}") echo 'ssh://fixture.invalid';;
 "context show") echo "$( < "$FIXTURE/context" )";;
 "context use production") echo production > "$FIXTURE/context";;
 "context use developer") echo developer > "$FIXTURE/context";;
 "compose -f docker-compose.yml -f docker-compose.shell.yml config --environment") echo 'SMART_SPEAKER_EXTENSION_ORIGIN=https://fixture.invalid';;
 "compose -f docker-compose.yml -f docker-compose.shell.yml up -d --build --remove-orphans") [[ "$MODE" != up-failed ]];;
 "image prune -f"|"builder prune -f --filter until=168h"|"compose -f docker-compose.yml -f docker-compose.shell.yml logs --tail=30 server") ;;
 *) echo "unexpected docker: $*" >&2; exit 91;;
esac
`, 0700)
			fixture("bin/ssh", `#!/bin/bash
set -eu
[[ "$1" = ssh://fixture.invalid ]]
echo ssh >> "$FIXTURE/calls"
echo '192.168.0.7,100.64.0.7'
`, 0700)
			fixture("bin/npm", `#!/bin/bash
set -eu
printf 'npm %s\n' "$*" >> "$FIXTURE/calls"
[[ "$*" = 'run package:extension -- https://fixture.invalid' ]]
`, 0700)
			fixture("bin/sleep", "#!/bin/bash\nexit 0\n", 0700)
			// PATHを隔離し、実docker・ssh・npmは解決できないようにする。
			// Dockerの設定・HOMEも隔離して、実環境の認証とcontextを参照しない。
			sed, err := exec.LookPath("sed")
			if err != nil {
				t.Fatal(err)
			}
			if err = os.Symlink(sed, filepath.Join(bin, "sed")); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "/bin/bash", script)
			cmd.Dir = dir
			cmd.Env = []string{
				"PATH=" + bin, "HOME=" + dir, "DOCKER_CONFIG=" + filepath.Join(dir, "docker"),
				"DOCKER_HOST=unix://" + filepath.Join(dir, "missing.sock"), "FIXTURE=" + dir, "MODE=" + mode,
			}
			out, err := cmd.CombinedOutput()
			if (err == nil) != (mode == "success") {
				t.Fatalf("mode=%s err=%v output=%s", mode, err, out)
			}
			contextFile, err := os.ReadFile(filepath.Join(dir, "context"))
			if err != nil || strings.TrimSpace(string(contextFile)) != "developer" {
				t.Fatal("元のDocker contextが復元されていない", string(contextFile), err)
			}
			raw, err := os.ReadFile(filepath.Join(dir, "calls"))
			if mode == "missing-env" || mode == "missing-config" {
				if !os.IsNotExist(err) {
					t.Fatal("設定不備で外部コマンドを呼び出した", string(raw), err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			calls := string(raw)
			required := []string{
				"docker context inspect production", "ssh\n",
				"docker compose -f docker-compose.yml -f docker-compose.shell.yml config --environment | context=developer | ips=192.168.0.7,100.64.0.7",
				"npm run package:extension -- https://fixture.invalid",
				"docker context use production",
				"docker compose -f docker-compose.yml -f docker-compose.shell.yml up -d --build --remove-orphans | context=production | ips=192.168.0.7,100.64.0.7",
				"docker context use developer",
			}
			last := -1
			for _, line := range required {
				i := strings.Index(calls, line)
				if i <= last {
					t.Fatalf("実際のデプロイ操作の欠落または順番が不正: %q\n%s", line, calls)
				}
				last = i
			}
			if mode == "success" {
				for _, line := range []string{"docker image prune -f | context=production", "docker builder prune -f --filter until=168h | context=production", "docker compose -f docker-compose.yml -f docker-compose.shell.yml logs --tail=30 server | context=production"} {
					if !strings.Contains(calls, line) {
						t.Fatalf("操作が欠落: %q\n%s", line, calls)
					}
				}
			} else if strings.Contains(calls, "docker image prune") || strings.Contains(calls, "logs --tail") {
				t.Fatal("起動失敗後も後処理を続行した", calls)
			}
		})
	}
}
