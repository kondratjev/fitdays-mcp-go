# FitDays MCP (Go) — Design

Date: 2026-11-29
Status: Ready for implementation (awaiting approval)
Repo: `/Users/kondratjev/Development/fitdays-mcp-go`
Module: `github.com/kondratjev/fitdays-mcp-go`

## 1. Problem

FitDays / FitDays+ are the cloud apps for ICOMON body-composition scales (Robi S6
and many rebadged models). There is no public API. Existing MCP servers expose
only 4–5 read-only weight tools and only the legacy backend. FitDays 1.28.5
migrates accounts to FitDays+ and freezes, then deletes, the legacy account, so
those servers stop working after migration.

Goal: a Go MCP server with maximum read coverage of both backends: every
collection the sync API returns, full body-composition data, multi-profile
accounts, trend/goal analytics, and the same operational shape as
an existing Go MCP server (stdio + stateless HTTP, `X-MCP-User`, persistent config).

Read-only in v1. No writes, no nutrition diary, no APK reverse engineering.

## 2. What the API actually offers

The protocol is login plus bulk sync. There are no per-metric endpoints. The
public clients (`roquerodrigo/fitdays-api`, `AboveColin/fitdays`) and the three
existing MCP servers all rely on the same calls.

### Legacy FitDays (`cn.fitdays.fitdays`)

- Hosts: `online.fitdays.cn` (cn), `online-eu.fitdays.cn` (eu),
  `online-us.fitdays.cn` (us). Base includes `/api`.
- `POST /api/users/login` `{email, password}` where password is the legacy
  digest `MD5_upper(MD5_upper(password + "hx"))`.
- `POST /api/sync/syncFromServer` `{start_time: newest, end_time: oldest}`.
- `POST /api/sync/syncIncrements` `{sync_time}`.
- Signed query: 11 public params sorted by key, `k=v&...` + `hxsign`,
  Java `URLEncoder` quoting, lowercase MD5. `capp_ver` is appended after
  signing. Region redirect is code `302` with `data.domain`; retry once.
- Success code `0` (some responses `200`). Token errors: `401`, `1002`, `1003`,
  `10001`, plus message sniffing for token/login.
- Sync payload: `account`, `users`, `devices`, `bind_device`, `weight_list`,
  `height_list`, `rulers_list`, `balance_list`, `gravity_list`, `hr_list`,
  `impedance_list`, `skip_list`, `products`. Lists may be null or absent.

Exact legacy derivation:

- `app_ver` and `capp_ver` = `1.27.6`; UA `okhttp/4.9.3`; `device_model`
  `AndroidSDKbuiltforarm64-6.0`; `os_type=0`; `source=0`.
- Locale: `cn` → `CN`/`zh`; `eu` and `us` → `US`/`en`; `global` → `US`/`en`.
- `client_id` = uppercase MD5 of a UUIDv4, one per installation; `request_id` =
  lowercase MD5 of a UUIDv4 per request.
- Signed query keys: `app_ver`, `client_id`, `country`, `device_model`,
  `language`, `os_type`, `request_id`, `source`, `timestamp`, `token`, `uid`
  (empty token and uid 0 when unauthenticated).
- `sign` = lowercase MD5 of Java-URL-encoded (`sorted k=v` joined with `&` +
  `hxsign`). `capp_ver` is appended to the query after signing.
- Password digest = `MD5_upper(MD5_upper(password + "hx"))`.
- Login body `{email, password}`; full sync body
  `{start_time: newest, end_time: oldest}`; increments `{sync_time}`.
- Redirect: code `302`, host in `data.domain`; append `/api` if absent; retry
  once with freshly signed params.

### FitDays+ (`cn.icomon.fitdayspro`)

- Hosts: `plus.fitdays.cn` (global), `plus-eu.fitdays.cn`, `plus-us.fitdays.cn`,
  `plus-cn.fitdays.cn`. Base has no `/api` suffix; paths include it.
- `POST /api/account/login` `{type: 1, account, vcode: "", access_code,
  access_sign}` with two password digests.
- `POST /api/sync/sync_from_server` `{start_time: now - days, end_time: now,
  count: 0}` (opposite bounds from legacy).
- `POST /api/sync/sync_increments` `{sync_time, from_data_migration: false}`
  returns profiles and changes.
- Signature moved into headers: 9 headers + `country` sorted, `&` joined,
  `fitdayspro` appended, Java-quoted, lowercase MD5; `timezone` and `sign` are
  unsigned headers. Query: `os_type=2`, `bapp_ver=1.0.0`, `country`,
  `language`, `source=0`.
- Region redirect code `302`, full URL in `data.domain`, max 3 hops.
- Success code `0` (may be a string). Token invalid `10000`; frozen `11008`;
  login errors `11000`, `11008`, `11010`, `11022`; legacy upgrade required
  `11050`.
- `sync_from_server` returns `weights`, `weight_delete_list`, `devices`,
  `bind_device`; profiles come from `sync_increments`. Weight rows carry
  `measure_time`, `weight_g`, `bmi`, `pbf`, `imps`, and an `ext` JSON string
  whose `body_composition` object holds the rest.

Exact Plus derivation:

- `app-ver` and UA suffix = `1.14.4`; `package-name`
  `cn.icomon.fitdayspro`; salt `fitdayspro`.
- Signed headers: `account-id`, `app-ver`, `client-id`, `country`,
  `device-model`, `package-name`, `request-id`, `timestamp`, `token`,
  `user-agent`. `sign` = lowercase MD5 of Java-URL-encoded (sorted `k=v` joined
  with `&` + `fitdayspro`). `timezone` (raw UTC offset in ms) and `sign` are
  unsigned headers.
- Query: `os_type=2`, `bapp_ver=1.0.0`, `country`, `language`, `source=0`.
- `access_code` = `MD5_lower(MD5_lower(password + "fitdayspro"))`;
  `access_sign` = `MD5_lower(MD5_lower(JavaURLEncode(password + "fitdayspro")))`.
- Login body `{type: 1, account: email, vcode: "", access_code, access_sign}`.
- Sync bodies: `{start_time: oldest, end_time: now, count: 0}` and
  `{sync_time: now, from_data_migration: false}`.
- Redirect: code `302`, full URL in `data.domain`, no `/api` append, max 3.
- Java URL encoding: UTF-8; space `+`; `*` left as-is; `~` → `%7E`;
  `/` → `%2F`.

Plus weight row mapping:

| Wire | Normalized |
|---|---|
| `measure_time` | `measured_at` |
| `weight_g/1000`, else `weight_kg` | `weight_kg` |
| `weight_lb` | `weight_lb` |
| `bmi` | `bmi` |
| `pbf` | `body_fat_pct` |
| first value of `imps` | `impedance` |
| `electrode` | `electrodes` |
| `height` | `height_cm` |
| `device_id`, `data_id` | same |
| `ext.body_composition.subcutaneousFatPercent` | `subcutaneous_fat_pct` |
| `ext.body_composition.visceralFat` | `visceral_fat` |
| `ext.body_composition.musclePercent` | `muscle_pct` |
| `ext.body_composition.smPercent` | `skeletal_muscle_pct` |
| `ext.body_composition.boneMass` | `bone_mass_kg` |
| `ext.body_composition.moisturePercent` | `body_water_pct` |
| `ext.body_composition.proteinPercent` | `protein_pct` |
| `ext.body_composition.bmr` | `bmr` |
| `ext.body_composition.physicalAge` | `body_age` |
| `ext.body_composition.hr` | `heart_rate` |

All API calls are read-only, so transport retries are safe.

## 3. Goals / non-goals

### Goals

- Support legacy and FitDays+ accounts, with automatic backend detection.
- Expose every sync collection, not just weight.
- Normalize both backends into one data model.
- Provide analytics that the apps provide visually: trends, body-composition
  summary, goal progress, measurement comparison.
- Multi-profile (`suid`) filtering on every data tool.
- Persist session/token and password-equivalent digests so re-login works
  unattended, like the official app.
- stdio by default; stateless Streamable HTTP when `PORT` is set; `/healthz`.
- Per-user profiles via `X-MCP-User`, using the same deployment pattern as other Go MCP servers.
- Defensive parsing of undocumented, nullable, mixed-type payloads.
- Tests that pin signing, redirects, re-login, parsing and tool behavior.

### Non-goals (v1)

- Creating, editing or deleting measurements, profiles, goals or devices.
- Food/nutrition diary, recipes, food search.
- BLE scale communication, APK reverse engineering.
- A database, background sync, webhooks, or hosted multi-tenant OAuth.
- Unit conversion beyond what the API already returns (kg/lb).

## 4. Architecture

Use the same layering and operations as other Go MCP servers.

```
cmd/fitdays-mcp/main.go          stdio / HTTP wiring, health, version
cmd/fitdays-probe/main.go        dev-only: login + raw sync dump
internal/config/                 ~/.fitdays-mcp/config.json, env overrides
internal/httpx/                  timeout, retries, JSON decode
internal/fitdays/                protocol: signing, clients, models, parsing
internal/api/                    Server state: profiles, sessions, sync cache
internal/tools/                  MCP tool definitions grouped by domain
```

Dependency direction: `cmd` → `tools` → `api` → `fitdays`/`config`/`httpx`.
`fitdays` is pure protocol and has no MCP dependency, so it is testable against
`httptest`.

### Profile / session model

A **profile** is one FitDays account (email + password), not a family member.
Family members are `suid`s inside one account.

```go
type Profile struct {
    Name    string
    Email   string
    Region  string // eu | us | cn | global
    Backend string // auto | legacy | plus
    // password-equivalent digests, never plaintext
    LegacyPasswordDigest string
    PlusAccessCode       string
    PlusAccessSign       string
    PlusClientID         string
    // session
    ResolvedBackend string
    Token           string
    RefreshToken    string
    UID             int64
    ActiveSUID      int64
    AccountID       string
    APIBase         string
}
```

`internal/api.Server` holds `map[string]*accountState` guarded by a mutex.
`accountState` holds the client, cached snapshot, TTL and a `singleflight.Group`
to collapse concurrent refreshes. The active profile comes from the
`X-MCP-User` header; stdio and missing header use `default`.

### Config

Path: `~/.fitdays-mcp/config.json`, created `0600` in a `0700` directory.
Unknown keys are preserved on save.

```json
{
  "region": "eu",
  "backend": "auto",
  "syncDays": 2200,
  "profiles": {
    "default": {
      "email": "you@example.com",
      "legacyPasswordDigest": "...",
      "plusAccessCode": "...",
      "plusAccessSign": "...",
      "plusClientId": "...",
      "resolvedBackend": "legacy",
      "token": "...",
      "uid": 123,
      "activeSuid": 1,
      "apiBase": "https://online-eu.fitdays.cn/api"
    }
  }
}
```

Environment overrides apply to the default profile:

- `FITDAYS_EMAIL`, `FITDAYS_PASSWORD`
- `FITDAYS_REGION` (`eu` default, `us`, `cn`, `global`)
- `FITDAYS_BACKEND` (`auto` default, `legacy`, `plus`)
- `FITDAYS_API_BASE` (testing / self-hosted proxy)
- `FITDAYS_SYNC_DAYS` (default 2200, ~6 years)
- `PORT` (enables HTTP), `FITDAYS_CONFIG` (alternate config path)

`FITDAYS_PASSWORD` is hashed at startup and never written as plaintext.

### Authentication flow

1. `auto`: try legacy login and sync first. Fall back to Plus only for account-level
   legacy codes `11000`, `11008`, `11010`, `11022`, `11050`, or a message containing
   “not exist”, “migrat” or “freeze”. Network, 5xx and malformed responses never
   switch backends. If Plus also fails, return both messages once.
2. `region=global` is Plus-only. With `backend=auto` it skips legacy; with
   `backend=legacy` it errors and suggests `plus`.
3. Persist the resolved backend, token, uid/account id, active suid, client id
   and any region redirect base.
4. On a token error, re-login once from the stored digest and retry the call.
   A per-profile mutex prevents concurrent re-logins.
5. `setup_credentials` replaces digests/session for the profile named by its
   `profile` argument, else by `X-MCP-User`, else `default`; it validates by
   logging in, clears that profile's cache, then saves. This is the supported
   way to create named HTTP profiles; the config file remains editable.
6. Plus `11008` (frozen during migration) is reported with a hint to finish the
   migration in the FitDays+ app; it does not trigger another backend probe.

Region redirects update `apiBase` and are persisted. Legacy appends `/api` to
the returned domain; Plus uses the domain as-is and caps at 3 hops.

### Sync and cache

- One snapshot per profile: normalized data + raw `data` block.
- TTL 5 minutes. `refresh_sync` bypasses it. Concurrent reads share one
  in-flight refresh.
- Legacy: one `syncFromServer` with `start_time=now`,
  `end_time=now-syncDays*86400`.
- Plus: `sync_from_server` with `start_time=now-syncDays*86400`,
  `end_time=now`, plus `sync_increments(now)` for profiles.
- If `since` on a tool predates the window, the response includes
  `"truncated": true`; it does not silently pretend the history is complete.
- Upserts/deletions: legacy drops `is_deleted=1` by default (the app uses
  tombstones); Plus drops rows listed in `weight_delete_list` always. Raw tools
  can include deleted rows.

## 5. Normalized model

### Measurement

Common fields, all optional except `suid` and time:

`suid`, `measured_at` (UTC RFC3339 + unix), `weight_kg`, `weight_lb`, `bmi`,
`body_fat_pct`, `body_fat_kg`, `subcutaneous_fat_pct`, `visceral_fat`,
`muscle_pct`, `muscle_mass_kg`, `skeletal_muscle_pct`, `skeletal_muscle_kg`,
`bone_mass_kg`, `body_water_pct`, `body_water_kg`, `protein_pct`, `protein_kg`,
`bmr`, `body_age`, `heart_rate`, `impedance`, `electrodes`, `height_cm`,
`device_id`, `data_id`, `deleted`, `is_weight_only`, `ext` (parsed extension),
`raw`.

Derived masses are percentage × weight / 100. Zero means "not measured" for
optional metrics. `is_weight_only` is true when neither body fat nor impedance
is present. Legacy prefers `weight_g/1000` over the float `weight_kg`; Plus does
the same.

Normalized tools serialize the normalized fields only; the internal `raw` map is
never emitted. `get_raw_collection` is the only raw path, and
`get_auxiliary_history` emits raw rows because those schemas are unknown. Both
redact secrets.

### Other entities

- **Account**: units (`weight_unit`, `ruler_unit`, `kitchen_unit`), email/phone,
  active suid, created/updated, backend, raw.
- **User**: `suid`, nickname, sex, birthday, height, target weight,
  people/pet type, photo, deleted, raw. Plus maps `uid` → `suid` and
  `account_id` → `uid`.
- **Device**: id, remark/name, mac, serial, model, firmware, hardware, type,
  heart-rate/offline flags, raw. Legacy rename is `remark_name`; Plus `remark`.
- **Aux record**: collection name, time (if known), suid (if known), raw row.

## 6. Tool surface

All tools are read-only. Times are RFC3339 strings (date-only accepted) unless
noted. `suid` is optional and defaults to the account's active profile. Data
tools exclude deleted rows unless stated.

### Setup and account

| Tool | Arguments | Returns |
|---|---|---|
| `check_auth_status` | — | configured?, backend, region, token present, cache age, last error, setup hint |
| `setup_credentials` | `email`, `password`, `region?`, `backend?`, `profile?` | validation result, resolved backend, account summary |
| `list_users` | — | normalized family profiles |
| `list_devices` | — | scales and bindings |
| `get_account` | — | units, active profile, backend, account fields |

`check_auth_status` never returns the password or digests.

### Measurements and analytics

| Tool | Arguments | Returns |
|---|---|---|
| `get_latest_weight` | `suid?`, `include_deleted?=false`, `include_ext_data?=true` | newest measurement, full metrics |
| `get_weight_history` | `suid?`, `since?`, `until?`, `limit?=100`, `offset?=0`, `include_deleted?=false`, `include_ext_data?=false` | newest-first measurements |
| `get_trend` | `metric`, `suid?`, `since?`, `until?`, `bucket?=week`, `include_deleted?=false` | points, per-bucket last value, first/last/change/min/max/avg, slope per week |
| `get_body_composition_summary` | `suid?`, `since?`, `until?`, `include_deleted?=false` | latest metrics, period stats, deltas, reference range/status from legacy ext |
| `get_goal_progress` | `suid?`, `since?`, `until?`, `target_weight_kg?` | start/current/target, remaining, percent, weekly rate, ETA, direction |
| `compare_measurements` | `suid?`, `from`, `to` | the last measurement at/before each time, per-metric delta |
| `refresh_sync` | `days?` | forced refresh, counts per collection, cache timestamp |

`metric` enum: `weight_kg`, `weight_lb`, `bmi`, `body_fat_pct`, `body_fat_kg`,
`subcutaneous_fat_pct`, `visceral_fat`, `muscle_pct`, `muscle_mass_kg`,
`skeletal_muscle_pct`, `skeletal_muscle_kg`, `bone_mass_kg`, `body_water_pct`,
`body_water_kg`, `protein_pct`, `protein_kg`, `bmr`, `body_age`, `heart_rate`,
`impedance`.

### Auxiliary collections

| Tool | Arguments | Returns |
|---|---|---|
| `get_auxiliary_history` | `collection`, `suid?`, `since?`, `until?`, `limit?=100`, `offset?=0` | normalized time/suid plus raw rows |
| `get_raw_collection` | `collection`, `limit?=50`, `offset?=0` | raw top-level rows, escape hatch for unknown fields |

`collection` enum: `height`, `girth`, `balance`, `gravity`, `heart_rate`,
`impedance`, `jump_rope`. Mapping:

| Name | Legacy key | Plus key(s) |
|---|---|---|
| height | `height_list` | `height_list`, `heights` |
| girth | `rulers_list` | `rulers_list`, `rulers` |
| balance | `balance_list` | `balance_list`, `balances` |
| gravity | `gravity_list` | `gravity_list`, `gravities` |
| heart_rate | `hr_list` | `hr_list`, `hrs` |
| impedance | `impedance_list` | `impedance_list`, `impedances` |
| jump_rope | `skip_list` | `skip_list`, `skips` |

Unknown schemas are returned raw rather than dropped. `get_raw_collection`
accepts any key present in the sync payload (`account`, `products`,
`bind_device`, `weight_delete_list`, …).

### Optional dev command

`cmd/fitdays-probe` logs in with env credentials and writes the raw sync JSON to
stdout or a file. Not part of the MCP surface or release artifacts. It is how a
real FitDays+ account can be validated without trusting the parser.

## 7. Analytics semantics

- All timestamps stored in UTC. Buckets start at 00:00 UTC for day, Monday for
  week, first of month for month.
- Trend takes the **last** measurement in each bucket (weight fluctuates within
  a day); bucket `count` reports how many measurements it contains.
- Slope is least squares over the raw selected measurements, expressed per week.
- Summary period defaults: 90 days, ending now. If fewer than two measurements
  exist, deltas, slope and ETA are null instead of zero.
- Goal progress uses `target_weight_kg` when supplied, else the profile's
  `target_weight`. Start is the oldest and current the newest measurement in the
  window (default 90 days). `percent = (start - current) / (start - target) *
  100`, not clamped (null when start equals target); `achieved` is true when
  current has crossed the target.
  `weekly_rate` is the least-squares slope in kg/week. `eta_weeks = (target -
  current) / weekly_rate`; it is null when the rate is zero or moves away from
  the target, and 0 when achieved. Direction is `lose`, `gain` or `maintain`
  from start vs target. Missing target or fewer than two measurements yields
  nulls, not zeros.
- Reference status uses legacy `ext_data` (`weightMin/Max/Standard`,
  `bfpMin/Max/Standard`, etc.): `below`, `within`, `above`. Plus payloads do not
  carry ranges, so status is omitted.
- Body type label mapping (legacy `bodyType` 0–10) is included when present.

## 8. HTTP and MCP behavior

- stdio when `PORT` is unset; Streamable HTTP, stateless, at `/mcp` when set.
- `GET /healthz` returns `{"status":"ok"}` without touching FitDays.
- Bind address `:PORT`. No auth on HTTP; deploy behind the existing Caddy
  pattern used by other Go MCP servers.
- `X-MCP-User` selects a named profile; unknown names return a clear tool error.
- Server instructions explain: read-only, credentials setup, backend migration,
  `suid` meaning, units, and data freshness.
- Tool errors are structured `{code, message, hint?}`; API messages are
  preserved. No secrets in errors. Plus `11008` (frozen during migration) tells
  the user to open the FitDays+ app and finish the migration.
- Request timeout 20 s; 3 attempts for transport errors and HTTP 5xx, no retry
  for 4xx/API error codes. All endpoints are read-only, so POST retries are safe.

## 9. Security

- Config directory `0700`, file `0600`; saves are atomic (temp file + rename)
  and serialized by a mutex.
- Plaintext password is accepted only by `setup_credentials`/env, hashed
  immediately, and never stored or logged.
- Stored digests are password-equivalent: possessing them allows login. This is
  documented in README and `check_auth_status` output.
- Tokens, refresh tokens and password digests are redacted recursively from
  every tool response, including `get_raw_collection` and `account` raw data.
- Request URLs are never logged: the legacy token travels in the query string.
  Errors include the API path only.
- TLS verification is never disabled. `FITDAYS_API_BASE` is for tests/proxies
  and still uses normal TLS rules.
- No writes to the FitDays account in v1.

## 10. Testing and verification

Unit tests:

- Signing: fixed timestamp/client id vectors for legacy query and Plus headers;
  Java URL encoding including spaces, `*`, `~`, `/`; double-MD5 digests.
- Parsing: legacy and Plus fixtures covering null lists, string numbers,
  `is_deleted`, Plus `weight_delete_list`, `ext`/`ext_data` JSON strings,
  derived masses, `is_weight_only`.
- Analytics: buckets, slope, deltas, goal ETA, truncated windows, <2 points.

Integration tests:

- `httptest` fake legacy and Plus servers: login, region redirect (once / max 3),
  token expiry + re-login, sync bounds and signing presence, cache TTL,
  `refresh_sync`, `X-MCP-User` isolation.
- MCP in-memory client: tool list and representative calls.

Verification commands:

```
gofmt -l .
go vet ./...
go test ./...
go build ./...
```

Live check (requires user credentials):

```
FITDAYS_EMAIL=... FITDAYS_PASSWORD=... go run ./cmd/fitdays-probe -out /tmp/fitdays.json
```

Acceptance when credentials are available: a real account logs in on the correct
backend, the probe dumps a non-empty sync payload, and
`get_latest_weight`/`get_weight_history` return the same values as the official
app for the same dates. Without credentials, the fake-server suite is the gate.

## 11. Deliverables

- Go module, MCP server, both backends, 14 tools, config, tests.
- `README.md` with setup, tool reference, security notes, HTTP/Docker usage.
- `Dockerfile`, `.dockerignore`, `.env.example`.
- `.goreleaser.yml` and GitHub Actions for test + release (mirroring
  an existing edge proxy, trimmed if needed).
- `server.json`, `glama.json`, MIT `LICENSE`.
- Design doc and implementation plan under `docs/superpowers/`.

## 12. Risks

- **Unofficial API.** Endpoints and signing may change without notice. The
  Python author could not verify FitDays+ body-composition values against real
  measurements; our parser must stay defensive and the raw tools must always
  expose the wire payload.
- **Legacy deletion.** Post-migration legacy logins fail; auto-detection and
  Plus support are mandatory, not optional.
- **Unknown collection schemas** (girth, balance, gravity, HR, impedance,
  jump-rope). Returned raw with best-effort time/suid normalization.
- **Credential storage.** Password-equivalent digests on disk are a deliberate
  tradeoff for unattended token refresh, documented and mode-restricted.
- **Large payloads.** Six years of measurements can be large; history tools
  paginate, raw tools cap limits, and normalized tools never emit `raw`.

## 13. Later phases (not in v1)

- APK reverse engineering for writes: delete measurement, edit profile/target,
  add girth/height records.
- FitDays+ nutrition diary and food database.
- Incremental sync merge instead of full refresh.
- CSV export resource or tool.
