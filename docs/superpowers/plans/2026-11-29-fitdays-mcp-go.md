# FitDays MCP (Go) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a read-only Go MCP server that exposes every collection returned by the legacy FitDays and FitDays+ sync APIs, with normalized body-composition data, analytics, multi-account HTTP, and persistent credentials.

**Architecture:** Use the layered `cmd` → `internal/tools` → `internal/api` → `internal/fitdays` + `internal/config` + `internal/httpx` layout. `fitdays` is a pure protocol package (signing, clients, parsing, analytics) with no MCP dependency. `api` owns per-`X-MCP-User` state, sessions and a 5-minute sync cache. Tools are thin adapters.

**Tech Stack:** Go 1.27.4, `github.com/modelcontextprotocol/go-sdk v1.8.0`, `golang.org/x/sync v0.25.0`, stdlib `net/http`, `crypto/md5`, `encoding/json`.

**Spec:** `docs/superpowers/specs/2026-11-29-fitdays-mcp-go-design.md`

## Global Constraints

- Module `github.com/kondratjev/fitdays-mcp-go`; Go 1.27.4.
- Read-only: no FitDays writes, no APK reverse engineering, no nutrition diary.
- Exactly 14 tools: `check_auth_status`, `setup_credentials`, `list_users`, `list_devices`, `get_account`, `get_latest_weight`, `get_weight_history`, `get_trend`, `get_body_composition_summary`, `get_goal_progress`, `compare_measurements`, `refresh_sync`, `get_auxiliary_history`, `get_raw_collection`.
- Config at `~/.fitdays-mcp/config.json` (override `FITDAYS_CONFIG`), directory `0700`, file `0600`, unknown top-level keys preserved, atomic saves.
- Never log or return tokens, refresh tokens, password digests, or plaintext passwords. Redact recursively, including raw collections.
- Never log request URLs: legacy tokens are query parameters.
- Timestamps are UTC; tool inputs accept RFC3339 or `YYYY-MM-DD`; tool outputs include RFC3339.
- stdio by default; stateless Streamable HTTP at `/mcp` when `PORT` is set; `/healthz`.
- No new dependencies beyond `go-sdk` and `x/sync`.
- Every task ends with `gofmt`, its targeted tests, and a commit.

## Review Focus

These are the inputs most likely to break a real account. Each gets a test in the named task.

1. **Mixed wire types.** `weight_g`, `is_deleted`, and `measured_time` arrive as strings, floats, or missing; null lists must become empty collections. Task 4.
2. **Inverted sync bounds.** Legacy sends newest as `start_time`; Plus sends oldest. A swapped pair silently returns six years of nothing. Task 5/6.
3. **Redirects.** Legacy returns a domain without `/api`; Plus returns a full URL and allows three hops. A wrong join breaks login. Task 5/6.
4. **Token expiry mid-sync.** A valid login can expire before `sync`; one re-login and retry must not loop. Task 5/6.
5. **Profile/cache bleed.** `X-MCP-User` must select a separate session and cache; family `suid` filtering must not inherit another member's rows. Tasks 8/10.

---

### Task 1: Module, repository, and signing primitives

**Files:**
- Create: `go.mod`, `.gitignore`
- Create: `internal/fitdays/sign.go`
- Test: `internal/fitdays/sign_test.go`

**Interfaces:**
- Produces:
  - `func JavaURLEncode(s string) string`
  - `func MD5Lower(s string) string`
  - `func MD5Upper(s string) string`
  - `func LegacyPasswordDigest(password string) string`
  - `func PlusPasswordDigests(password string) (accessCode, accessSign string)`
  - `func SignLegacy(params map[string]string) string`
  - `func SignPlus(headers map[string]string) string`
  - `func NewClientID() string` (uppercase MD5 of a UUIDv4)
  - `func NewRequestID() string` (lowercase MD5 of a UUIDv4)

- [ ] **Step 1: Initialize the module and repository**

```bash
cd /Users/kondratjev/Development/fitdays-mcp-go
git init
go mod init github.com/kondratjev/fitdays-mcp-go
printf 'fitdays-mcp\nfitdays-probe\ndist/\n.env\n' > .gitignore
```

- [ ] **Step 2: Write the failing signing tests**

```go
package fitdays

import "testing"

func TestJavaURLEncode(t *testing.T) {
	cases := map[string]string{
		"p@ss word~/*": "p%40ss+word%7E%2F*",
		"plain-._*":    "plain-._*",
		"a/b~c d*e":    "a%2Fb%7Ec+d*e",
	}
	for in, want := range cases {
		if got := JavaURLEncode(in); got != want {
			t.Fatalf("JavaURLEncode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLegacyPasswordDigest(t *testing.T) {
	if got := LegacyPasswordDigest("p@ss word~/*"); got != "333F9EED3E7044DDF99822C690CEAE2F" {
		t.Fatalf("digest = %s", got)
	}
}

func TestPlusPasswordDigests(t *testing.T) {
	code, sign := PlusPasswordDigests("p@ss word~/*")
	if code != "9b046258bd7c81f8a8a652c60590083c" || sign != "e746b20a65d517ee554add72464cbb44" {
		t.Fatalf("code=%s sign=%s", code, sign)
	}
}

func TestSignLegacyVector(t *testing.T) {
	params := map[string]string{
		"app_ver": "1.27.6", "client_id": "0123456789ABCDEF0123456789ABCDEF",
		"country": "US", "device_model": "AndroidSDKbuiltforarm64-6.0",
		"language": "en", "os_type": "0",
		"request_id": "abcdefabcdefabcdefabcdefabcdefab", "source": "0",
		"timestamp": "1756000000", "token": "tok~en/+*", "uid": "123",
	}
	if got := SignLegacy(params); got != "36b8347ac186ffe43bdedfbb4c1e1bd9" {
		t.Fatalf("sign = %s", got)
	}
}

func TestSignPlusVector(t *testing.T) {
	headers := map[string]string{
		"account-id": "42", "app-ver": "1.14.4",
		"client-id": "0123456789abcdef0123456789abcdef", "country": "US",
		"device-model": "AndroidSDKbuiltforarm64-6.0",
		"package-name": "cn.icomon.fitdayspro",
		"request-id":   "abcdefabcdefabcdefabcdefabcdefab",
		"timestamp":    "1756000000", "token": "tok~en/+*",
		"user-agent": "FitdaysPlus-1.14.4",
	}
	if got := SignPlus(headers); got != "025be9c4ad7d52aae83eb8d36924c52b" {
		t.Fatalf("sign = %s", got)
	}
}
```

- [ ] **Step 3: Run the tests to verify they fail**

Run: `go test ./internal/fitdays -run 'Test(Java|Legacy|Plus|Sign)' -v`
Expected: FAIL because the package and functions do not exist.

- [ ] **Step 4: Implement signing**

Rules: sort keys; join `k=v` with `&`; append `hxsign` (legacy) or `fitdayspro` (Plus); `JavaURLEncode` uses UTF-8, space `+`, leaves alphanumerics and `.-*_`, encodes `/` as `%2F` and `~` as `%7E`; MD5 hex lowercase. Passwords: legacy `MD5Upper(MD5Upper(pw+"hx"))`; Plus `accessCode=MD5Lower(MD5Lower(pw+"fitdayspro"))`, `accessSign=MD5Lower(MD5Lower(JavaURLEncode(pw+"fitdayspro")))`.

- [ ] **Step 5: Run the tests to verify they pass**

Run: `go test ./internal/fitdays -run 'Test(Java|Legacy|Plus|Sign)' -v`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
gofmt -w internal/fitdays
git add go.mod .gitignore internal/fitdays
git commit -m "feat: add FitDays signing primitives"
```

---

### Task 2: Resilient HTTP transport

**Files:**
- Create: `internal/httpx/httpx.go`
- Test: `internal/httpx/httpx_test.go`

**Interfaces:**
- Produces:
  - `type Client struct { HTTP *http.Client; MaxAttempts int; RetryDelay time.Duration }`
  - `func New() *Client`
  - `func (c *Client) PostJSON(ctx context.Context, url string, body any, headers map[string]string) (status int, raw []byte, err error)`

- [ ] **Step 1: Write the failing retry tests**

Assertions:
- Server returns 500 twice then 200: `PostJSON` returns 200, handler count 3, no error.
- Server returns 400: handler count 1, returns 400, no error (HTTP errors are not transport errors).
- Server sleeps longer than `HTTP.Timeout`: error after 3 attempts.
- A retry resends the same JSON body.
- `New()` has `MaxAttempts=3`, `RetryDelay=500ms`, 20s timeout, and does not follow HTTP redirects (`CheckRedirect` returns `http.ErrUseLastResponse`).

Use `httptest.NewServer`, `atomic.Int32`, and `RetryDelay: time.Millisecond` in tests.

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/httpx -v`
Expected: FAIL, package missing.

- [ ] **Step 3: Implement `PostJSON`**

Marshal once; clone the request per attempt; retry only on transport error or status >= 500; never retry 4xx; return the final body and status. Use `errors.Is(err, context.Canceled)` to stop immediately.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./internal/httpx -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
gofmt -w internal/httpx
git add internal/httpx
git commit -m "feat: add retrying JSON transport"
```

---

### Task 3: Persistent config and environment overrides

**Files:**
- Create: `internal/config/config.go`
- Test: `internal/config/config_test.go`

**Interfaces:**
- Produces:
  - `type Profile struct { Email, LegacyPasswordDigest, PlusAccessCode, PlusAccessSign, PlusClientID, ResolvedBackend, Token, RefreshToken, AccountID, APIBase string; UID, ActiveSUID int64 }` with camelCase JSON tags from the spec.
  - `type Config struct { Region, Backend string; SyncDays int; Profiles map[string]Profile }`
  - `func Load(path string) (*Config, error)`
  - `func Resolve() (*Config, error)`
  - `func (c *Config) Save() error`
  - `func (c *Config) GetProfile(name string) *Profile`
  - `func (c *Config) PutProfile(name string, p Profile)`
  - `func (c *Config) Path() string`

- [ ] **Step 1: Write the failing config tests**

Assertions:
- `Load` on a missing file returns defaults: `Region="eu"`, `Backend="auto"`, `SyncDays=2200`, non-nil `Profiles`.
- `Save` then `Load` round-trips a profile; file mode is `0600`, directory `0700`.
- A pre-existing unknown top-level key (`"future": {"x":1}`) survives a load/save cycle.
- `FITDAYS_REGION=us`, `FITDAYS_BACKEND=plus`, `FITDAYS_SYNC_DAYS=30` override defaults.
- `FITDAYS_EMAIL` + `FITDAYS_PASSWORD` create/update `default` with both password digests and no plaintext password on disk.
- `FITDAYS_CONFIG` selects an alternate path when `Resolve` is called.

Use `t.Setenv`, `t.TempDir`, and `os.Stat`.

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/config -v`
Expected: FAIL, package missing.

- [ ] **Step 3: Implement config**

Load the file into `map[string]json.RawMessage` first, unmarshal known fields, keep the raw map for save. On save, start from the raw map, overwrite `region`, `backend`, `syncDays`, `profiles`, marshal indented, write a temp file in the same directory with `0600`, then rename. Guard saves with a mutex. `Resolve` uses `os.UserHomeDir()` and `~/.fitdays-mcp/config.json` unless `FITDAYS_CONFIG` is set.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./internal/config -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
gofmt -w internal/config
git add internal/config
git commit -m "feat: add persistent FitDays config"
```

---

### Task 4: Wire model, legacy parsing, and time helpers

**Files:**
- Create: `internal/fitdays/types.go`
- Create: `internal/fitdays/parse.go`
- Create: `internal/fitdays/time.go`
- Test: `internal/fitdays/parse_test.go`

**Interfaces:**
- Produces:
  - `type Measurement struct { SUID, UID int64; MeasuredAt time.Time; MeasuredAtUnix int64; WeightKg, WeightLb, BMI, BodyFatPct, BodyFatKg, SubcutaneousFatPct, VisceralFat, MusclePct, MuscleMassKg, SkeletalMusclePct, SkeletalMuscleKg, BoneMassKg, BodyWaterPct, BodyWaterKg, ProteinPct, ProteinKg, BMR, BodyAge, HeartRate, Impedance float64; Electrodes int; HeightCm float64; DeviceID, DataID string; Deleted, IsWeightOnly bool; Ext, Raw map[string]any }`
  - `type Account`, `type User`, `type Device`, `type Snapshot` with the fields from spec §5.
  - `func ParseLegacy(raw map[string]any) *Snapshot`
  - `func ParsePlus(syncData, increments map[string]any) *Snapshot`
  - `func ParseTime(v any) (time.Time, bool)`
  - `func Number(v any) (float64, bool)`
  - `func String(v any) string`
  - `func Bool(v any) bool`
  - `func (m Measurement) Metric(name string) (float64, bool)`

- [ ] **Step 1: Write the failing legacy parsing test**

Fixture:
```go
raw := map[string]any{
	"account": map[string]any{"uid": float64(1), "active_suid": "7", "weight_unit": "kg"},
	"users":   []any{map[string]any{"suid": float64(7), "nickname": "Ann", "sex": "1", "target_weight": "65.5"}},
	"devices": []any{map[string]any{"device_id": "d1", "name": "Scale"}},
	"weight_list": []any{
		map[string]any{"measured_time": "1756000000", "weight_g": "72500", "bmi": "22.1", "bfr": 18.5,
			"ext_data": `{"bodyType":5,"weightMin":60,"sex":1}`, "is_deleted": "0", "suid": float64(7)},
		map[string]any{"measured_time": float64(1755900000), "weight_kg": 72.4, "is_deleted": float64(1), "suid": float64(7)},
	},
	"height_list": nil, "rulers_list": []any{map[string]any{"measured_time": "1755800000", "waist": 80}},
}
```
Assertions: 2 measurements; first weight `72.5`, BMI `22.1`, body fat `18.5`, `Ext["bodyType"]==5`, `Deleted=false`; second `Deleted=true`; `ActiveSUID==7`; `Users[0].TargetWeight==65.5`; `Collections["height"]` empty; `Collections["girth"]` one row; `ParseTime("1756000000")` equals `time.Unix(1756000000,0).UTC()`.

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/fitdays -run TestParseLegacy -v`
Expected: FAIL, types missing.

- [ ] **Step 3: Implement defensive parsing**

`Number` accepts `float64`, `int`, `int64`, `json.Number`, and numeric strings; `Bool` accepts bool, `0/1`, `"0"/"1"`, `"true"/"false"`. `ParseTime` accepts unix seconds (number/string), RFC3339, and `2006-01-02`; returns UTC. `ParseLegacy` reads `weight_list` or `weights`, parses `ext_data` when it is a JSON string or object, maps `weight_g/1000` first, derives `body_fat_kg`, `muscle_mass_kg`, `skeletal_muscle_kg`, `body_water_kg`, `protein_kg` only when the percentage and weight are present, and sets `IsWeightOnly` when body fat and impedance are both absent. Missing/null lists become empty slices in `Collections`.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./internal/fitdays -run TestParseLegacy -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
gofmt -w internal/fitdays
git add internal/fitdays
git commit -m "feat: parse legacy sync payloads"
```

---

### Task 5: Legacy client (login, sync, redirect, re-login)

**Files:**
- Create: `internal/fitdays/client.go`
- Test: `internal/fitdays/client_test.go`

**Interfaces:**
- Produces:
  - `type Credentials struct { Email, Region, Backend, LegacyPasswordDigest, PlusAccessCode, PlusAccessSign, PlusClientID string }`
  - `type Session struct { Backend, APIBase, Token, RefreshToken, AccountID, ClientID string; UID, ActiveSUID int64 }`
  - `type APIError struct { Backend string; Code int; Message string }` implementing `error`.
  - `func NewClient(httpc *httpx.Client, creds Credentials, sess Session) *Client`
  - `func (c *Client) Login(ctx context.Context) (Session, error)`
  - `func (c *Client) Sync(ctx context.Context, days int) (*Snapshot, Session, error)`
  - `func (c *Client) Session() Session`

- [ ] **Step 1: Write the failing legacy client tests**

Use `httptest.NewServer` with a handler on `/api/users/login` and `/api/sync/syncFromServer`.

Assertions:
- Login body is `{"email":...,"password":<LegacyPasswordDigest>}`.
- Login query contains all 11 signed params plus `capp_ver=1.27.6`; recomputing `SignLegacy` from the query (after removing `sign` and `capp_ver`) equals the received `sign`.
- Sync body has `start_time` (newest) strictly greater than `end_time` (oldest); `start_time - end_time == days*86400`.
- Sync query carries the login token and uid.
- Session returned from login has backend `legacy`, token, uid, active suid.
- Redirect: first response `{"code":302,"data":{"domain":"http://<second-host>"}}`; the next request goes to `<second-host>/api/...` and succeeds. The returned `Session.APIBase` contains `/api`.
- Token error: first sync returns `{"code":10001,"msg":"token invalid"}`, server's login counter increments, second sync succeeds with the new token.
- Persisted session: `Session()` after `Sync` contains the refreshed token.

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/fitdays -run 'TestLegacyClient' -v`
Expected: FAIL, client missing.

- [ ] **Step 3: Implement the legacy client**

Base URL: `sess.APIBase` if set, else `https://online-<region>.fitdays.cn/api` (`cn` → `online.fitdays.cn/api`). Build signed queries with a per-request timestamp and request id. Login success codes `0`/`200`; read token from `data.token`, `data.account.token`, or nested account map. Redirect only on code `302`; append `/api` if absent; retry once. On sync auth codes `401/1002/1003/10001` or a token/login message, call `Login` once and retry. Never retry a non-auth API error. Store the updated session under a mutex and expose a copy via `Session()`.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./internal/fitdays -run 'TestLegacyClient' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
gofmt -w internal/fitdays
git add internal/fitdays
git commit -m "feat: add legacy FitDays client"
```

---

### Task 6: FitDays+ client, parsing, and auto-detection

**Files:**
- Create: `internal/fitdays/client_plus.go`
- Modify: `internal/fitdays/client.go` (auto dispatch)
- Test: `internal/fitdays/client_plus_test.go`
- Test: `internal/fitdays/parse_plus_test.go`

**Interfaces:**
- Consumes: Task 1 signing, Task 4 `ParsePlus`, Task 5 `Client`, `APIError`.
- Produces: same `Login`/`Sync` interface, with `Backend="plus"`; `ParsePlus` behavior from Task 4.

- [ ] **Step 1: Write the failing Plus tests**

Assertions:
- Login path is `/api/account/login`; query has `os_type=2`, `bapp_ver=1.0.0`, `country`, `language`, `source=0`.
- Login body has `type:1`, `vcode:""`, `access_code`, `access_sign` exactly equal to `PlusPasswordDigests("p@ss word~/*")`.
- Signed headers include the 10 spec keys plus `country`; recomputing `SignPlus` over them equals the `sign` header; `timezone` and `sign` are present and not part of the signed set.
- Sync path is `/api/sync/sync_from_server`; body has `start_time < end_time` and `start_time == end_time - days*86400`; headers carry `account-id` and `token`.
- Increments path is `/api/sync/sync_increments`; body has `sync_time` and `from_data_migration:false`.
- `weight_delete_list: [2]` marks weight id `2` deleted while `ParsePlus` still returns it.
- Plus login `11008` returns an `*APIError` with code `11008`; the message contains "migration".
- Auto mode: legacy login returns 11000, Plus login succeeds, resolved backend is `plus`.
- `region=global` + auto skips legacy (legacy login count 0).

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/fitdays -run 'TestPlus|TestAuto' -v`
Expected: FAIL.

- [ ] **Step 3: Implement Plus and auto dispatch**

Base: `https://plus-<region>.fitdays.cn` (`global` → `https://plus.fitdays.cn`). Use `sess.APIBase` only when `sess.Backend == "plus"`; a stored legacy base must not leak into Plus. Sign headers per spec, add `timezone` from `time.Now().Zone()` offset in milliseconds, add `sign`, send JSON. Login token from `data.account.token` or `data.token`; account id from `data.account.account_id` or `data.account_id`. `Sync` calls `sync_from_server`, then `sync_increments(now)`; if increments fails, keep weights and record `Raw["increments_error"]` rather than failing. On `10000`, re-login once and retry. On `11008`, return an error whose message says to finish migration in the FitDays+ app. Auto: legacy first; fall back only on legacy codes `11000/11008/11010/11022` or message contains "not exist"/"migrat"/"freeze"; network/5xx/malformed never fall back; if both fail, return an error containing both messages.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./internal/fitdays -run 'TestPlus|TestAuto' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
gofmt -w internal/fitdays
git add internal/fitdays
git commit -m "feat: add FitDays+ client and auto-detection"
```

---

### Task 7: Analytics

**Files:**
- Create: `internal/fitdays/analytics.go`
- Test: `internal/fitdays/analytics_test.go`

**Interfaces:**
- Produces:
  - `func Filter(ms []Measurement, since, until time.Time, includeDeleted bool) []Measurement`
  - `func Latest(ms []Measurement, since, until time.Time, includeDeleted bool) *Measurement`
  - `type TrendPoint struct { Start time.Time; Value float64; Count int }`
  - `type Trend struct { Metric string; Points []TrendPoint; Count int; First, Last, Change, Min, Max, Avg, SlopePerWeek *float64 }`
  - `func BuildTrend(ms []Measurement, metric string, since, until time.Time, bucket string) Trend`
  - `type GoalProgress struct { Target, Start, Current, Remaining, Percent, WeeklyRate, ETAWeeks *float64; Achieved bool; Direction string; StartAt, CurrentAt time.Time }`
  - `func BuildGoal(ms []Measurement, target float64, since, until time.Time) GoalProgress`
  - `type Comparison struct { From, To Measurement; Delta map[string]float64 }`
  - `func Compare(ms []Measurement, from, to time.Time) (Comparison, error)`

- [ ] **Step 1: Write the failing analytics tests**

Assertions:
- `Filter` excludes deleted by default and honors inclusive `since`/`until`.
- Weekly bucket uses the last measurement in the bucket and reports `Count`.
- Readings 80 kg then 79 kg seven days later give `SlopePerWeek == -1`.
- Goal: start 80, current 75, target 70 → `Percent=50`, `WeeklyRate=-1`, `ETAWeeks=5`, `Direction="lose"`, `Achieved=false`.
- Goal crossing: current 69.5, target 70 → `Achieved=true`, `ETAWeeks=0`.
- Fewer than two points → `SlopePerWeek`, `Change`, `ETAWeeks` nil.
- `start == target` → `Percent` nil, no divide-by-zero panic.
- `Compare` picks the last measurement at/before each bound and computes deltas for common metrics.

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/fitdays -run 'Test(Analytics|Trend|Goal|Compare|Filter)' -v`
Expected: FAIL.

- [ ] **Step 3: Implement analytics**

Sort by `MeasuredAt` ascending; use `metric` getter; bucket starts at 00:00 UTC for day, Monday 00:00 UTC for week, first of month 00:00 UTC for month; least-squares slope per week; pointers for nullable statistics. `Compare` returns an error when either bound has no preceding measurement.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./internal/fitdays -run 'Test(Analytics|Trend|Goal|Compare|Filter)' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
gofmt -w internal/fitdays
git add internal/fitdays
git commit -m "feat: add trend, goal and comparison analytics"
```

---

### Task 8: API state, sessions, cache, and redaction

**Files:**
- Create: `internal/api/server.go`
- Create: `internal/api/response.go`
- Test: `internal/api/server_test.go`

**Interfaces:**
- Produces:
  - `type SetupInput struct { Email, Password, Region, Backend string }`
  - `type AuthStatus struct { Configured bool; Profile, Backend, Region string; TokenPresent bool; CacheAge time.Duration; LastError, ConfigPath, Hint string }`
  - `func New(ms *mcp.Server) *Server`
  - `func NewWithConfig(ms *mcp.Server, cfg *config.Config) *Server`
  - `func (s *Server) MCP() *mcp.Server`
  - `func (s *Server) Snapshot(ctx context.Context, refresh bool) (*fitdays.Snapshot, error)`
  - `func (s *Server) Refresh(ctx context.Context, days int) (*fitdays.Snapshot, error)`
  - `func (s *Server) Setup(ctx context.Context, profile string, in SetupInput) (config.Profile, error)`
  - `func (s *Server) AuthStatus(ctx context.Context) AuthStatus`
  - `func (s *Server) ConfigPath() string`
  - `func WithUser(ctx context.Context, name string) context.Context`
  - `func UserID(ctx context.Context) string`
  - `func ToolResult(data any, failed bool) (*mcp.CallToolResult, any, error)`
  - `func ErrorResult(code, message, hint string) (*mcp.CallToolResult, any, error)`
  - `func Redact(v any) any`

- [ ] **Step 1: Write the failing API tests**

Assertions:
- Two profiles with separate fake servers never share a snapshot or token (`X-MCP-User` isolation).
- Second `Snapshot` within 5 minutes does not hit the fake (request count unchanged); `Refresh` does.
- Concurrent `Snapshot` calls make one upstream refresh (singleflight).
- `Setup` hashes the plaintext password, logs in, stores the resolved backend and session in config, and never writes plaintext.
- `AuthStatus` reports `Configured=false` with a setup hint before credentials exist.
- `Redact` removes `token`, `refresh_token`, `access_code`, `access_sign`, and `password` recursively from maps/slices, and `ToolResult` output contains no token value.

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/api -v`
Expected: FAIL.

- [ ] **Step 3: Add dependencies and implement server state**

Run: `go get github.com/modelcontextprotocol/go-sdk@v1.8.0 golang.org/x/sync@v0.25.0 && go mod tidy`

When building credentials, `Session.APIBase` precedence is `FITDAYS_API_BASE` (tests/proxy), then `profile.APIBase`, then empty (region default). Generate and save `PlusClientID` for Plus profiles when absent, using `fitdays.NewRequestID()` (lowercase, unlike the legacy client id).

`ErrorResult` returns `{"error":{"code","message","hint"}}` with `IsError:true`; every handler uses it for validation and API failures so the MCP client sees a stable shape.

`accountState` holds `client *fitdays.Client`, `snapshot *fitdays.Snapshot`, `fetchedAt`, `lastErr`, and `singleflight.Group`. `Snapshot` resolves the profile name, loads the profile, builds `fitdays.Credentials`/`Session`, logs in when no token or no resolved backend, calls `Sync(cfg.SyncDays)`, saves the returned session to config, and caches for 5 minutes. `Refresh` bypasses the cache and uses the requested days for that call. `Setup` computes both digests, reuses `PlusClientID` when present, defaults empty `region`/`backend` from config, validates with `Login`, saves `config.Profile`, clears that profile's cache, and returns the profile. Never log request URLs.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./internal/api -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
gofmt -w internal/api
git add internal/api
git commit -m "feat: add per-profile API state and cache"
```

---

### Task 9: Tool registration, auth, and account tools

**Files:**
- Create: `internal/tools/register.go`
- Create: `internal/tools/auth.go`
- Create: `internal/tools/account.go`
- Test: `internal/tools/tools_test.go`

**Interfaces:**
- Consumes: `api.Server`, `api.ToolResult`, `fitdays.Snapshot`.
- Produces:
  - `func RegisterAll(s *api.Server)`
  - `func bind[In, Out any](s *api.Server, h func(*api.Server, context.Context, *mcp.CallToolRequest, In) (*mcp.CallToolResult, Out, error)) func(context.Context, *mcp.CallToolRequest, In) (*mcp.CallToolResult, Out, error)`
  - `func readOnly() *mcp.ToolAnnotations`

- [ ] **Step 1: Write the failing tool tests**

Use the MCP in-memory client (`mcp.NewClient` + `mcp.NewInMemoryTransports`) to call `tools/list` and `tools/call`.

Assertions:
- After `RegisterAll`, exactly 14 tools are listed, all with `readOnlyHint:true` except `setup_credentials`.
- `check_auth_status` on an empty temp config returns `configured:false` and a non-empty `hint`.
- `setup_credentials` with a fake legacy server (via `FITDAYS_API_BASE`) saves the profile, reports `backend:"legacy"`, and `check_auth_status` then reports `configured:true` and `token_present:true`.
- `list_users` returns the fixture user with `target_weight`.
- `get_account` returns units and the active suid.
- Unknown `X-MCP-User` returns a tool error mentioning the missing profile.

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/tools -run 'TestTools|TestAuth|TestAccount' -v`
Expected: FAIL.

- [ ] **Step 3: Implement registration and tools**

`bind` follows the same adapter pattern as other Go MCP servers. `registerAuthTools`, `registerAccountTools`, then stubs for the other groups are added in later tasks; keep `RegisterAll` calling only implemented groups until then. `setup_credentials` input: `email`, `password`, `region?`, `backend?`, `profile?`; resolve profile name from input → `api.UserID(ctx)` → `"default"`. `check_auth_status` never performs network I/O. Descriptions include "Read-only. Call check_auth_status first."

- [ ] **Step 4: Run to verify pass**

Run: `go test ./internal/tools -run 'TestTools|TestAuth|TestAccount' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
gofmt -w internal/tools
git add internal/tools
git commit -m "feat: add auth and account MCP tools"
```

---

### Task 10: Measurement tools

**Files:**
- Create: `internal/tools/measurements.go`
- Modify: `internal/tools/register.go`
- Test: `internal/tools/measurements_test.go`

**Interfaces:**
- Consumes: `api.Snapshot`, `fitdays.Measurement`, `fitdays.Latest`, `fitdays.ParseTime`.
- Produces: `registerMeasurementTools(s *api.Server)` and handlers for `get_latest_weight`, `get_weight_history`, `refresh_sync`.

- [ ] **Step 1: Write the failing measurement tests**

Assertions:
- `get_latest_weight` defaults to `include_ext_data:true`, excludes deleted rows, and returns `weight_kg`.
- `get_weight_history` is newest-first, respects `limit=1`/`offset=1`, and filters `suid`.
- `since` older than the sync window sets `"truncated": true`; a recent `since` leaves it false.
- `include_deleted:true` includes the tombstoned row.
- `include_ext_data:false` omits the `ext` object.
- `refresh_sync` returns per-collection counts and a `synced_at` timestamp.
- Two `suid`s in one account do not mix.

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/tools -run 'TestLatest|TestHistory|TestRefresh' -v`
Expected: FAIL.

- [ ] **Step 3: Implement measurement tools**

Add input structs with jsonschema descriptions; `suid` is `*int64`; `limit` default 100 and max 1000; `offset` default 0. Resolve the active suid from `Snapshot.ActiveSUID`, else the first user. Use `fitdays.Filter`. Copy measurements before clearing `Ext` when `include_ext_data` is false. `truncated` is `since.Before(snapshot.FetchedAt.AddDate(0,0,-snapshot.SyncDays))`.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./internal/tools -run 'TestLatest|TestHistory|TestRefresh' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
gofmt -w internal/tools
git add internal/tools
git commit -m "feat: add measurement MCP tools"
```

---

### Task 11: Analytics tools

**Files:**
- Create: `internal/tools/analytics.go`
- Modify: `internal/tools/register.go`
- Test: `internal/tools/analytics_test.go`

**Interfaces:**
- Consumes: `fitdays.BuildTrend`, `BuildGoal`, `Compare`, `Filter`, `Latest`.
- Produces: `registerAnalyticsTools` and handlers for `get_trend`, `get_body_composition_summary`, `get_goal_progress`, `compare_measurements`.

- [ ] **Step 1: Write the failing analytics tool tests**

Assertions:
- `get_trend` with `metric:"weight_kg"`, `bucket:"week"` returns points, `slope_per_week:-1`, and the metric name.
- `slope_per_week` is a JSON number, not a pointer wrapper, when points exist.
- Invalid metric returns a tool error listing the enum.
- `get_body_composition_summary` returns `latest`, `stats` for weight/BMI/body fat/muscle/water, and `deltas`; Plus data has no reference status.
- `get_goal_progress` uses the profile target when `target_weight_kg` is omitted; override wins.
- `compare_measurements` requires both times and returns `from`, `to`, `delta`.
- A 30-day window with one measurement returns nulls, not zeros.

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/tools -run 'TestTrend|TestSummary|TestGoal|TestCompare' -v`
Expected: FAIL.

- [ ] **Step 3: Implement analytics tools**

Default `since` is 90 days before `snapshot.FetchedAt`; `until` defaults to `FetchedAt`. `get_body_composition_summary` uses `Latest` plus per-metric min/max/avg from `Filter`, and computes deltas against the oldest measurement in the window. Reference status is read only from legacy `Ext["weightMin"/"weightMax"/"weightStandard"]`-style keys; omit for Plus.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./internal/tools -run 'TestTrend|TestSummary|TestGoal|TestCompare' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
gofmt -w internal/tools
git add internal/tools
git commit -m "feat: add analytics MCP tools"
```

---

### Task 12: Auxiliary collections and raw escape hatch

**Files:**
- Create: `internal/tools/aux.go`
- Modify: `internal/tools/register.go`
- Test: `internal/tools/aux_test.go`

**Interfaces:**
- Consumes: `Snapshot.Collections`, `Snapshot.Raw`, `api.Redact`.
- Produces: `registerAuxTools` and handlers for `get_auxiliary_history`, `get_raw_collection`.

- [ ] **Step 1: Write the failing aux tests**

Assertions:
- `get_auxiliary_history` with `collection:"girth"` returns the fixture row and its `measured_time`.
- `collection:"height"` on a null legacy list returns an empty array, not an error.
- Unknown collection returns a tool error listing valid names.
- `get_raw_collection` with `collection:"account"` returns no `token` or `refresh_token` value.
- `get_raw_collection` with an unknown key lists available top-level keys.
- `limit`/`offset` paginate array collections.

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/tools -run 'TestAux|TestRaw' -v`
Expected: FAIL.

- [ ] **Step 3: Implement aux/raw tools**

Collection enum and mapping from spec §6. For history, filter by `suid` when a row has `suid`/`uid`; filter by time when `ParseTime` finds `measured_time`, `measure_time`, `created_at`, `time`, or `timestamp`; return rows raw. For raw, accept any key present; arrays paginate, objects return whole; call `api.Redact`.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./internal/tools -run 'TestAux|TestRaw' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
gofmt -w internal/tools
git add internal/tools
git commit -m "feat: add auxiliary and raw MCP tools"
```

---

### Task 13: Main binary and probe command

**Files:**
- Create: `cmd/fitdays-mcp/main.go`
- Create: `cmd/fitdays-probe/main.go`
- Test: `cmd/fitdays-mcp/main_test.go`

**Interfaces:**
- Consumes: `api.New`, `tools.RegisterAll`.
- Produces: `func buildServer() *api.Server`; `version` var for ldflags.

- [ ] **Step 1: Write the failing main test**

Set `FITDAYS_CONFIG` to a temp path before `buildServer()` so the test never reads the real config.

Assertions:
- `buildServer()` returns a server whose MCP tool list contains all 14 names.
- `/healthz` handler returns `{"status":"ok"}` (test the handler function directly, not a port).

- [ ] **Step 2: Run to verify failure**

Run: `go test ./cmd/fitdays-mcp -v`
Expected: FAIL.

- [ ] **Step 3: Implement main and probe**

Use the shared Go MCP layout: instructions constant; stdio via `s.MCP().Run(ctx, &mcp.StdioTransport{})`; HTTP on `PORT` with stateless handler and `X-MCP-User` context; 5s/10s/30s/1m timeouts; logs to stderr. Extract `healthz(w http.ResponseWriter, r *http.Request)` so the test can call it directly. Probe: flags `-out`, `-days` (default 2200); reads `FITDAYS_EMAIL`/`FITDAYS_PASSWORD`; logs in, syncs, writes `snapshot.Raw` as indented JSON to file or stdout.

- [ ] **Step 4: Run to verify pass**

Run: `go test ./cmd/fitdays-mcp -v && go build ./...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
gofmt -w cmd
git add cmd
git commit -m "feat: add MCP server and probe binaries"
```

---

### Task 14: Documentation and release artifacts

**Files:**
- Create: `README.md`, `LICENSE`, `.env.example`, `Dockerfile`, `.dockerignore`
- Create: `.goreleaser.yml`, `server.json`, `glama.json`
- Create: `.github/workflows/ci.yml`, `.github/workflows/release.yml`

**Interfaces:**
- Consumes: the finished server.

- [ ] **Step 1: Write README**

Sections: what it is; read-only disclaimer; legacy vs Plus migration; install/build; stdio config; HTTP + `X-MCP-User`; all 14 tools in a table; config file shape; env vars; security (password-equivalent digests, redaction, no URL logs); units and `suid`; limitations; license.

- [ ] **Step 2: Add release files**

Dockerfile: multi-stage `golang:1.27` build with `CGO_ENABLED=0`, distroless or alpine runtime, `PORT=8000`, `/healthz`. GoReleaser builds `fitdays-mcp` and `fitdays-probe` for darwin/linux amd64/arm64. CI runs `gofmt -l`, `go vet`, `go test -race`, `go build`. `server.json`/`glama.json` follow the same registry metadata pattern with FitDays names and 14 tools. MIT LICENSE.

- [ ] **Step 3: Validate artifacts**

Run: `go build ./... && jq empty server.json glama.json && test -f Dockerfile`
Expected: exit 0.

- [ ] **Step 4: Commit**

```bash
git add README.md LICENSE .env.example Dockerfile .dockerignore .goreleaser.yml server.json glama.json .github
git commit -m "docs: add usage and release artifacts"
```

---

### Task 15: Full verification and live probe

**Files:**
- Modify: any files required by failures.

- [ ] **Step 1: Run the full gate**

Run:
```bash
gofmt -l .
go vet ./...
go test -race ./...
go build ./...
```
Expected: `gofmt` prints nothing; all commands exit 0.

- [ ] **Step 2: Run the fake-server integration suite**

Run: `go test ./... -count=1`
Expected: PASS.

- [ ] **Step 3: Optional live probe**

Only with real credentials:
```bash
FITDAYS_EMAIL=... FITDAYS_PASSWORD=... go run ./cmd/fitdays-probe -out /tmp/fitdays.json
jq '.weight_list | length' /tmp/fitdays.json
```
Expected: non-zero weight count and a payload that parses without error. If the account is migrated, the probe must resolve `plus`.

- [ ] **Step 4: Final commit**

```bash
git add -A
git commit -m "chore: final verification fixes"
```

---

## Self-Review

- **Spec coverage:** Both backends (tasks 5/6), all collections (4/12), analytics (7/11), 14 tools (9–12), config/secrets (3/8), HTTP/stdio (13), tests (every task), release (14). No APK/write/nutrition work, per non-goals.
- **Type consistency:** `Credentials`/`Session` used by `api` and `fitdays`; `Snapshot` used by tools; `config.Profile` is the only persisted shape; `api.ToolResult` is the only response encoder.
- **Open choices pinned:** error codes, redirect limits, cache TTL, bucket boundaries, goal formula, tool defaults, redaction list, and exact signing vectors are all fixed above.
- **Proportion:** implementation bodies are left to the executor; only the signing vectors and parsing fixture carry exact values.
