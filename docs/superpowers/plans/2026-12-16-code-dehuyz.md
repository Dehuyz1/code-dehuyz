# code.dehuyz.com Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Web terminal at https://code.dehuyz.com: project/session sidebar for Claude Code + omp, resume on click, image paste → path, mobile input bar, sessions survive in tmux.

**Architecture:** One Go binary (`package main`) on the VPS at 127.0.0.1:8160 behind Caddy + Cloudflare. It lists projects and agent sessions from disk, runs agents in a dedicated tmux server (`tmux -L codedeck`), and bridges a browser xterm.js to `tmux attach` through a PTY over WebSocket. Static frontend is embedded with `go:embed`.

**Tech Stack:** Go 1.25.7, `github.com/creack/pty`, `github.com/coder/websocket`, `golang.org/x/crypto/bcrypt`; vanilla JS + vendored `@xterm/xterm` and `@xterm/addon-fit`; tmux 3.4; Caddy; systemd.

**Spec:** `docs/superpowers/specs/2026-12-16-code-dehuyz-design.md`

## Global Constraints

- Source lives in `D:\PROJECT\CLI\code-dehuyz\` (git repo at `D:\PROJECT\CLI`); built and tested on VPS `dehuyz` (ssh alias) at `/opt/code-dehuyz/src`.
- Listen `127.0.0.1:8160` only. Config `/etc/code-dehuyz/config.json`, mode 0600. Never commit config, password, or HMAC secret.
- tmux always invoked as `tmux -L codedeck -f <embedded conf written to /opt/code-dehuyz/tmux.conf>`.
- Agents run via `bash -lc '<cmd>'` in the project dir. claude: `/root/.local/bin/claude`, resume `... --resume {id}`. omp: `/root/.local/bin/omp`, resume `... --resume {id}`.
- Claude sessions dir: `/root/.claude/projects/<path with every [^A-Za-z0-9] → '-'>/<uuid>.jsonl`.
- omp sessions: `/root/.omp/agent/sessions/*/*.jsonl`; line 1 `{"type":"title","title":...}`, line 2 `{"type":"session","id":...,"cwd":...}`; group by `cwd`.
- Upload: png/jpeg/webp/gif by magic bytes, ≤ 20 MB, saved as `<random hex>.<ext>` in `/tmp/code-dehuyz-paste`, delete > 7 days.
- Auth: bcrypt password, cookie `cd_session=<unix-exp>.<hex hmac-sha256(secret, exp)>`, 30 days, `HttpOnly; Secure; SameSite=Strict`; 1 s delay per failure; > 10 failures / IP (`CF-Connecting-IP`, else RemoteAddr) / 15 min → 429.
- WebSocket Origin must equal config `origin` (`https://code.dehuyz.com`).
- No `alert()/confirm()` in the UI (Chrome automation must not be blocked).

## Review Focus

1. Claude jsonl with first lines that are not human text (summary lines, `<command-...>` caveats, array content) → title must be the first real human text, never a crash or tag soup. → Task 2 test `TestClaudeTitleSkipsMeta`.
2. Agent exits (user types `/exit`) while browser attached → WS closes cleanly, sidebar shows session inactive, clicking resumes again. → Task 3 test `TestSessionEndsWhenCommandExits`, Task 6 E2E.
3. Two clients (PC + phone) attached to the same session with different sizes → no crash; tmux uses `window-size latest`. → tmux.conf line + Task 6 E2E.
4. Service restart while sessions run → tmux sessions survive (`KillMode=process`), browser reconnects. → Task 5 unit file + Task 6 E2E.
5. Upload with a spoofed name like `../../etc/x.png` or non-image bytes → stored name is random, non-image rejected 415. → Task 4 tests.

---

### Task 1: Module, config, auth

**Files:** Create `code-dehuyz/go.mod`, `config.go`, `auth.go`, `auth_test.go`, `main.go` (flags + mux skeleton)

**Interfaces — Produces:**
- `type Agent struct{ Name, New, Resume, Sessions string }` (json: name,new,resume,sessions)
- `type Config struct{ Listen, Origin, ProjectsRoot, PasteDir, PasswordHash, Secret string; Agents []Agent; Insecure bool }` (json snake_case; `Insecure` = dev only: cookie without `Secure`)
- `func LoadConfig(path string) (*Config, error)`
- `type Auth struct{...}`; `func NewAuth(c *Config) *Auth`; `func (a *Auth) Sign(exp time.Time) string`; `func (a *Auth) Valid(cookie string, now time.Time) bool`; `func (a *Auth) Middleware(next http.Handler) http.Handler` (exempt `/login`, `/login.css`); `func (a *Auth) HandleLogin(w, r)` (GET → login.html, POST form `password`)
- `main` flags: `-config path`, `-hash-password` (reads stdin, prints bcrypt hash, exits), `-gen-secret` (prints 32-byte hex).

- [ ] Step 1: tests `TestCookieValid` (Sign(now+1h) valid), `TestCookieExpired`, `TestCookieTampered` (flip a hex char → invalid), `TestCookieMissingOrGarbage` ("", "abc", "1.2.3"), `TestLoginRateLimit` (11 bad POSTs from same IP → 11th is 429; delay injectable via `a.failDelay = 0` in test), `TestLoginSuccessSetsCookie` (correct password → 303 to `/`, cookie has HttpOnly, SameSite=Strict, Secure when !Insecure), `TestMiddlewareBlocks` (`/api/projects` no cookie → 401; `/` no cookie → 303 `/login`).
- [ ] Step 2: run on VPS `cd /opt/code-dehuyz/src && go test ./...` → FAIL (undefined).
- [ ] Step 3: implement. Compare HMAC with `hmac.Equal`. Rate limiter: map[ip][]time pruned on access, mutex.
- [ ] Step 4: `go test ./...` → PASS.
- [ ] Step 5: commit `feat(code-dehuyz): config and password auth`.

### Task 2: Session readers

**Files:** Create `sessions.go`, `sessions_test.go`, `testdata/claude/*.jsonl`, `testdata/omp/*.jsonl`

**Interfaces — Produces:**
- `type Session struct{ Agent, ID, Title string; Mtime time.Time; Tmux string }` (json lowercase; `Tmux` = live tmux name or "")
- `func ClaudeDirName(projectPath string) string`
- `func ReadClaude(claudeRoot, projectPath string) []Session` (title from first `"type":"user"` line whose content is human text; content may be string or `[{type:text,text}]`; skip `isMeta:true` and text starting with `<`; truncate to 60 runes; ID = filename sans `.jsonl`; mtime = file mtime)
- `func ReadOmp(ompRoot string) map[string][]Session` (key = cwd; title = title line if non-empty else first user message text)
- `func ListProjects(root string) []string` (abs paths: `root` itself + its subdirs, skip dot-dirs, sorted by name)

- [ ] Step 1: tests `TestClaudeDirName` (`/home/project/payment-amanah` → `-home-project-payment-amanah`, `/home/project` → `-home-project`), `TestClaudeTitleSkipsMeta` (fixture: summary line, `<command-name>` user line, isMeta line, then `"cek apikey"` → title `cek apikey`), `TestClaudeTitleArrayContent`, `TestClaudeBrokenLines` (garbage line + empty file → no panic, empty file gets title ""), `TestOmpGroupsByCwd` (two fixtures cwd `/home/project` and `/home/project/wahub2`, one with title "Check prod" and one with empty title + user "ping" → titles `Check prod`, `ping`), `TestListProjects`.
- [ ] Step 2: run → FAIL.
- [ ] Step 3: implement with `bufio.Scanner` buffer 10 MB, stop scanning a file after title found or 200 lines.
- [ ] Step 4: run → PASS.
- [ ] Step 5: commit `feat(code-dehuyz): claude and omp session readers`.

### Task 3: tmux manager

**Files:** Create `tmux.go`, `tmux.conf` (embedded), `tmux_test.go` (integration; `t.Skip` if no tmux)

`tmux.conf`: `set -g status off`, `set -g mouse on`, `set -g history-limit 50000`, `set -sg escape-time 0`, `set -g default-terminal "tmux-256color"`, `set -ga terminal-overrides ",xterm-256color:RGB"`, `set -g window-size latest`, `set -g aggressive-resize on`.

**Interfaces — Produces:**
- `type Tmux struct{ Socket, Conf string }`
- `type Live struct{ Name, Project, Agent, SID string; Created time.Time }`
- `func (t *Tmux) List() ([]Live, error)` (no server running → empty, nil)
- `func (t *Tmux) Start(name, dir, cmd, project, agent, sid string) error` (`new-session -d -s name -c dir -x 200 -y 50 bash -lc cmd`, then set `@cd_project @cd_agent @cd_sid`)
- `func (t *Tmux) SetSID(name, sid string) error`
- `func (t *Tmux) Kill(name string) error`
- `func (t *Tmux) AttachCmd(name string) *exec.Cmd`
- `func SessionName(agent, id string) string` (`agent + "-" + first 8 of id` with non-alnum stripped; id "" → `agent + "-n" + 6 random hex`)

- [ ] Step 1: tests (socket `cdtest-<pid>`, cleanup kill-server): `TestStartListKill` (start `sleep 30` → List contains name with project/agent/sid; Kill → gone), `TestSessionEndsWhenCommandExits` (start `true` → within 2 s not in List), `TestListNoServer`, `TestSessionName`.
- [ ] Step 2: run on VPS → FAIL. Step 3: implement (List format `#{session_name}\t#{@cd_project}\t#{@cd_agent}\t#{@cd_sid}\t#{session_created}`). Step 4: PASS. Step 5: commit `feat(code-dehuyz): tmux manager`.

### Task 4: HTTP API, terminal WebSocket, upload

**Files:** Create `api.go`, `term.go`, `upload.go`, `upload_test.go`, `api_test.go`; Modify `main.go` (routes)

**Routes (all behind `Auth.Middleware`):**
- `GET /api/projects` → `{"agents":["claude","omp"],"projects":[{"name","path","active","total","sessions":[Session…]}]}`. Live tmux sessions with empty SID are listed first as `{agent, id:"", title:"sesi baru", tmux}`; a live session with empty SID gets SID bound to the newest file of its agent in that project with mtime ≥ Created (then `SetSID`). `name` of root = `(root)`.
- `POST /api/sessions` JSON `{project, agent, id}` → validate project ∈ ListProjects and agent ∈ config; if live tmux with that SID exists return it; else Start with `Resume` (id≠"") or `New`; → `{"tmux":name}`.
- `DELETE /api/sessions?tmux=name` → Kill (name must exist in List).
- `POST /api/upload` multipart field `file` → `{"path":"/tmp/code-dehuyz-paste/<hex>.png"}`; 413 if > 20 MB, 415 if not image.
- `GET /ws/term?tmux=name` → Origin check, 404 if not live; spawn `AttachCmd` with `pty.StartWithSize`; binary frames = raw bytes both ways; text frame `{"t":"resize","cols":N,"rows":N}` → `pty.Setsize`; on PTY EOF close WS with 1000; on WS close kill only the attach process.
- Background goroutine: every hour delete paste files older than 7 days.

- [ ] Step 1: tests `TestUploadPNG` (valid PNG header → 200, file exists in temp dir, name matches `^[0-9a-f]{32}\.png$`), `TestUploadRejectsText` (415), `TestUploadIgnoresClientName` (filename `../../x.png`, PNG bytes → stored inside PasteDir), `TestUploadTooBig` (413), `TestCleanupOld` (file with mtime -8d removed, -1d kept), `TestCreateSessionValidates` (unknown project / agent → 400).
- [ ] Step 2: FAIL. Step 3: implement (`http.MaxBytesReader`, `http.DetectContentType` on first 512 bytes). Step 4: PASS + manual: `go run . -config dev.json` on VPS, `curl` login → cookie → `/api/projects` returns real projects. Step 5: commit `feat(code-dehuyz): api, terminal websocket, upload`.

### Task 5: Frontend

**Files:** Create `web/index.html`, `web/app.js`, `web/app.css`, `web/login.html`, `web/login.css`, `web/vendor/xterm.js`, `web/vendor/xterm.css`, `web/vendor/addon-fit.js` (from npm `@xterm/xterm`, `@xterm/addon-fit`, latest); Modify `main.go` (`//go:embed web`).

Layout: wide screen = terminal left, sidebar right (300 px); ≤ 768 px = sidebar is a drawer toggled by ☰ in a top bar, input bar visible. Dark theme, amber accent like the reference.

Behaviour:
- Sidebar: "Filter projects…" input; per project row: chevron, name, badge `active/total`, `+` (agent menu inline, no dialog); session rows: title, agent tag, relative time, green dot when live, `×` on live (inline "yakin?" second click). Poll `/api/projects` every 5 s. Collapsed state in `localStorage`.
- Click session → `POST /api/sessions` → open WS → terminal; top bar shows `project · agent`; URL hash `#tmux=<name>` so reload reattaches.
- WS reconnect with backoff (1,2,4,…10 s) while tab visible and session still live; status dot in top bar.
- Paste: capture-phase `paste` listener on terminal container; if `clipboardData.files` has an image → `preventDefault`, upload, send path + " " to WS. Also drop events and 📎 `<input type=file accept=image/*>`.
- Input bar: textarea + ➤; send = `\x1b[200~` + text + `\x1b[201~` + `\r`; keys row Esc `\x1b`, Tab `\t`, ↑ `\x1b[A`, ↓ `\x1b[B`, ^C `\x03`, `/`. Image paste in textarea uploads and appends path to textarea.
- Resize: FitAddon on `ResizeObserver` → send resize frame.
- 401 from any fetch → `location = "/login"`.

- [ ] Step 1: manual verification only (UI): run dev server on VPS behind ssh tunnel `ssh -L 8160:127.0.0.1:8160 dehuyz`, open `http://127.0.0.1:8160` in Chrome: login, list shows real projects, click Claude session opens and resumes, paste screenshot inserts path.
- [ ] Step 2: commit `feat(code-dehuyz): web ui`.

### Task 6: Deploy + E2E

**Files:** Create `deploy/code-dehuyz.service`, `deploy/Caddyfile.snippet`, `deploy/install.sh`

- unit: `ExecStart=/opt/code-dehuyz/code-dehuyz -config /etc/code-dehuyz/config.json`, `Restart=always`, `KillMode=process`, `User=root`, `Environment=HOME=/root`.
- Caddy: backup `/etc/caddy/Caddyfile.bak-<YYYYMMDD-HHMMSS>-code`; add `code.dehuyz.com { tls /etc/caddy/certs/code.pem /etc/caddy/certs/code.key; reverse_proxy 127.0.0.1:8160 }` (+ `header_up X-Real-IP {http.request.header.CF-Connecting-IP}` like neighbours); `caddy validate` then `systemctl reload caddy`.
- Cloudflare API (token from `D:\PROJECT\Profil\CF.txt`, never printed): create Origin CA cert for `code.dehuyz.com` (15 y, RSA) → `/etc/caddy/certs/code.pem|key` 0600; DNS A `code` → 141.11.78.45 proxied. If token lacks permission: report, fall back to dashboard instructions.
- Password: generate 24 chars, store bcrypt in config, save plaintext to `D:\PROJECT\Profil\CODE-DEHUYZ.txt` (local, next to CF.txt), tell user where.
- Record the new subdomain in `CF.txt` notes section ("A code.dehuyz.com … proxied, sejak 2026-12-16").

- [ ] E2E in Chrome (claude-in-chrome), each a pass/fail line in the final report:
  1. wrong password → error shown; right password → app.
  2. `curl -k https://141.11.78.45/api/projects -H 'Host: code.dehuyz.com'` → 401.
  3. new Claude session in `/tmp`-like scratch project (`/home/project/_codedeck-test`) → type `ping` → reply appears.
  4. close tab, reopen → same session still live, history visible.
  5. kill via `×` → inactive; click it → resumes (`--resume`) with previous `ping` in history.
  6. paste a PNG screenshot → path appears in prompt, ask Claude to describe image → describes it.
  7. omp: new session, `ping`, resume.
  8. mobile viewport (resize 390×844) → drawer, input bar sends `ping`, keys row works.
  9. `systemctl restart code-dehuyz` → page reconnects, session still live.
- [ ] Remove the scratch project after tests; commit `chore(code-dehuyz): deploy files`.
