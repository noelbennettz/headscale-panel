# Headscale Panel documentation

> This tree documents the current `main`. Tagged releases are built by CI and
> published on GitHub Releases; the Headscale fields the panel relies on come
> from Headscale v0.29 (tested against v0.29.7).

**Headscale Panel** is a single Go binary that serves a web UI for a Headscale
server on the same host. The page, stylesheet, renderer and three languages are
embedded; TLS is terminated by the panel itself and nothing exists outside one
hidden path prefix. It runs as the unprivileged `headscale-panel` user and
invokes the local `headscale` CLI over its Unix socket with separate argv
entries. No shell, Node runtime, container or database is involved, and the
persistent state is the built-in administrator's password hash and login name,
the optional managed accounts file and the AI access tokens file (plus a small
token-call audit log) in a 0700 directory.

<p align="center">
  <img src="screenshot.png" alt="Headscale Panel: light overview with the Headscale sidebar, summary cards and attention card"/>
</p>

## Contents

- [Features](#features)
- [Architecture](#architecture)
- [Building and running locally](#building-and-running-locally)
- [First start and login](#first-start-and-login)
- [Configuration](#configuration)
- [TLS](#tls)
- [Hidden path and response headers](#hidden-path-and-response-headers)
- [Headscale permissions](#headscale-permissions)
- [API endpoints](#api-endpoints)
- [AI access and MCP](#ai-access-and-mcp)
- [State and data](#state-and-data)
- [Maintenance](#maintenance)
- [Tests](#tests)
- [Implementation notes](#implementation-notes)
- [FAQ](#faq)
- [Removal](#removal)

## Features

The look follows Material 3 (Android 14 / Material You): a Navigation Drawer
with a pill-shaped active item, pill buttons and chips, filled fields, 20px
cards and 28px dialogs. The palette is a Tailscale-like two-tone scheme: black
surfaces with a white primary in dark mode, white surfaces with a black primary
in light mode; status colours stay semantic. In light mode cards are light grey
on white, fields are white with a visible hairline, dialogs and menus are white,
and the active nav item and tab are a black pill with white text. The sidebar
carries the Headscale wordmark alone and the signed-in account chip with its
role. The login page follows the system preference or the stored panel theme:
a split layout with the brand and one abstract orbit mark on the left and a
Pocket ID-like sign-in card on the right whose title starts the card directly,
with no icon above it. The Material 3 layer is a token and component override near the end of the base stylesheet from `amneziawg-ui`,
followed by a small light-mode clarity layer. The page set follows headplane.

### Panel users and roles

The built-in administrator is created on first start and always has every
permission. Administrators (including managed ones) can open **Panel users** and
create additional panel accounts; each account has one of three roles:

| Role | Permissions |
| --- | --- |
| Administrator | Everything the built-in administrator can do: machines, Headscale users, auth keys, access control, DNS, Settings and panel users. |
| Zone operator | View and operate machines and auth keys only for the selected zones (Headscale users). Headscale's Users page lists those zones read-only; Access control, DNS, Settings and Panel users are closed to it. |
| Viewer | Read-only view of every data page (Overview, Machines, Users, Access control, DNS, Auth keys, Settings) and no write endpoint. |

An operator must name at least one existing Headscale user as its zone; every
list (nodes, users, keys, overview figures and attention table) is filtered to
those user IDs, node and key mutations check the object's owner, registration
and key creation require a zone target, and global operations return 403.
Every role can change its own password on **My account**; doing so ends that
account's sessions. Editing, disabling or deleting a managed account ends its
sessions on the next request. Changing the built-in administrator's password or
username rotates the session key and signs every account out. Password hashes
are argon2id; passwords need 12 to 1024 bytes. The API enforces every
role with an allow list and object checks; the interface hides controls and
shows a "No access" page for closed routes.

### Overview

Four figures — machines with online/total, users, active auth keys (unused and
unexpired) with total, and the Headscale version with panel version — followed
by a table of machines that are expired or expire within seven days. When none
need attention the table is replaced by a "Nothing needs attention" state; row
names link to Machines. For a zone operator every figure and row covers only
the machines and users in its zones.

### Machines

Table of every node with name, user, addresses, online state, last seen, expiry
and tags. Filter box, sortable columns, a detail dialog on row click, and a row
menu with: Details, Rename, Log out now, Set expiry, Disable expiry, Edit tags,
Approved routes, Delete. Confirmation dialogs cover log out and delete.

**Add machine** opens a dialog that takes the login URL printed by `tailscale
up` (or the bare `hskey-authreq-…` key) and an owner user, then runs
`headscale auth register`; the URL's `/register/<key>` segment is extracted
before the CLI call. Approved routes are edited as checkboxes over the machine's
available and already approved routes. The page and row actions are shown to
administrators and zone operators (limited to their zones); a viewer gets the
table and detail dialog without write controls.

### Users

Headscale users with machine counts; add a user (optional display name and
email), rename a user, and delete a user after confirmation (Headscale's
`users destroy` also removes that user's pre-auth keys). Only administrators
can change these users: a zone operator sees only its own zones read-only and a
viewer sees every user read-only. Panel sign-in accounts are separate and live
under **Panel users**.

### Access control

Reads the policy with `headscale policy get`. Saving runs `headscale policy
check -f` and then `headscale policy set -f`; both succeed only when Headscale
uses `policy.mode: database`. When the policy cannot be read, the page shows a
notice and the error instead of the editor; a fresh database-mode server whose
`policy get` reports `acl policy not found` opens as an editable empty `{}`.

The editor has four tabs over one buffer:

- **Rules** — tables for access rules (`acls`), grants (`grants`), SSH rules
  (`ssh`), hosts (`hosts`) and auto approvers (`autoApprovers`). Dialogs add,
  edit and delete entries. Access-rule destinations without a port get `:*`
  appended; grant ports and protocols are entries like `tcp:443`; SSH `check`
  rules take a `checkPeriod`. A hint lists the known groups, tags, hosts and
  users.
- **Tags & groups** — `groups` and `tagOwners` tables; names are prefixed with
  `group:` or `tag:`, bare members are written as `user@`, and the tag table
  counts machines carrying each tag.
- **Edit file** — the raw HuJSON with a Format button that re-indents and drops
  comments.
- **Preview changes** — a line diff against the last loaded or saved text.

Structured edits regenerate the whole text as two-space indented JSON, which
drops comments and trailing commas; the page says so. A syntax error in the
file editor blocks the structured tabs until it is fixed, and a failed save
shows Headscale's message above the tabs. A viewer sees the same tabs
read-only: no save, add, edit or delete controls, and the raw editor is locked.
Zone operators do not see this page.

### DNS

Reads Headscale's `dns` section from the config file (`HP_HEADSCALE_CONFIG`, or
`/etc/headscale/config.yaml` when unset) and shows it read-only: MagicDNS, base
domain, override local DNS, global and split nameservers, search domains. The
panel never writes `config.yaml`.

Extra records live in the JSON file named by `dns.extra_records_path` (override
with `HP_DNS_RECORDS_PATH` when Headscale runs in a container or uses a
different host path). Headscale watches that file, so a save applies without
restarting Headscale. The page lists the records and adds, edits or deletes A
and AAAA entries when the file exists and is writable by the service user;
otherwise it shows the reason and a read-only table. Inline `dns.extra_records`
from the config are shown read-only below the file records when both exist.
Names must be DNS labels, values must match the family, duplicate name+type
pairs are rejected. The installer prints the `chgrp`/`chmod 0660` command when
the records file is not writable by `headscale-panel`; `--dns-records PATH` sets
the host path explicitly, and the systemd unit grants write access to that path
when the file is writable at install time. A viewer sees the page read-only
without add/edit/delete controls; zone operators do not see it.

### Auth keys

Lists pre-auth keys with the masked key value Headscale returns. The row menu
expires or deletes a key. Create key asks for user, expiration (default `1h`),
reusable, ephemeral and optional tags; the full key is shown once in a dialog
with a copy button and is never written to the journal. A zone operator sees
and manages only keys whose owner is in its zones and can pick only those
users in the create dialog; a viewer sees the list without controls.

### Settings

Built-in admin username change (confirmed with the current password), TLS
certificate details (subject, issuer, names, expiry with a days-left badge,
self-signed flag) with a **Reload certificate** button, and the panel facts:
admin user, hidden path with a copy button, panel and Headscale versions, and
the connection state (`Local headscale CLI` or `headscale CLI failed`, with the
CLI error in the Headscale version row). Changing the username signs every
session out. Administrators see the username form and reload button; viewers
see the same facts and certificate details without controls; zone operators do
not see Settings.

### My account

Every signed-in account can open **My account** to see its username, role,
zones and sign-in kind (built-in or panel account) and to change its own
password after proving the current one. A managed account's change bumps its
session version and ends every cookie it held; the built-in administrator's
change rotates the session key and signs every account out. Both return to the
login page.

### AI access

Administrators only. At the top, **Global AI access** is a switch that allows or
rejects every Bearer token at once (off means all tokens answer 403 with `AI
access is disabled`; tokens stay stored and browser sessions keep working).
Below it are the endpoint URLs (MCP, REST base, tool manifest, unified call),
the token table (name, permissions, zones, expiry, last used, created) and the
20 most recent token-call audit entries, with dry-run previews marked `dry run`.
**New token** asks for a name, expiry (never, 30/90 days, 1 year), permissions
and zones (all or selected Headscale users); the full token is shown once with a
copy button and only its SHA-256 is stored. The row menu revokes a token
immediately. See [AI access and MCP](#ai-access-and-mcp).

### Panel users

Administrators only. Lists the built-in administrator (read-only) and every
managed account with role, zones, active/disabled state and creation time. The
row menu edits the account (username, role, password, zones, enabled), toggles
enabled/disabled, or deletes it. The create/edit dialog offers the three roles
and, for a zone operator, a checkbox list of current Headscale users; at least
one zone is required. Self-protection refuses disabling, demoting or deleting
the signed-in account; editing oneself signs the current session out.


## Architecture

### Components

**Go/Fiber backend** (`main.go`, `internal/`)

- `main.go` — assembly: reads the environment, opens the state directory,
  generates the CSP nonce, loads the TLS pair, wires the certificate store with
  its file watcher and `SIGHUP`/`SIGTERM` handling, builds the Fiber app and
  serves it on a `tls.NewListener` (TLS 1.2+, HTTP/1.1).
- `internal/config` — reads and validates the `HP_*` environment variables.
- `internal/auth` — the built-in admin credential (`admin.hash` argon2id,
  `admin.user`), the managed account store (`accounts.json`, roles, permissions,
  zones, generation counter and session versions), the in-memory one-time setup
  token, HMAC-signed session cookies (one versioned `v3` format for both the
  built-in administrator and managed accounts), the double-submit CSRF token,
  the per-IP login limiter, the AI token store (`tokens.json`, SHA-256 hashes
  only, permissions,
  zones, expiry, last-used timestamp) and the server-rendered split
  login/setup page (`login.html`, EN/zh-Hans/zh-Hant texts in `texts.go`).
  `APIAuth` accepts either a session cookie or `Authorization: Bearer hsp_…`;
  `Bearer` guards `/mcp`, which takes tokens only.
- `internal/hsc` — the only place that runs a process: `headscale` with separate
  argv entries, `--config` prepended when configured, optional timeout, JSON
  decoding with empty `null` lists normalised to `[]`, and error extraction from
  `Error: …`, logrus `error="…"` and `rpc error: … desc = ` output.
- `internal/dnsconf` — reads Headscale's YAML config with `yaml.v3` for the DNS
  settings and inline records, and reads/writes the JSON extra-records file in
  place (preserving mode) for A and AAAA records.
- `internal/web` — hidden-prefix guard, security headers, Fiber routes and JSON
  handlers over `hsc`/`dnsconf`, route allow-list authorization
  (`authz.go`) with zone filtering and object checks, account CRUD, TLS leaf
  inspection and reload, the operation registry (`ops.go`: one definition per
  operation with schema, permission and handler) shared by the REST adapters,
  the `/api/call` dispatcher and the MCP server (`mcp.go`), token management
  and the audit log (`handlers_tokens.go`), and the embedded panel
  (`page.html`, `assets/` with vanilla ES modules and CSS,
  `i18n/{en,zh-Hans,zh-Hant}.json`).
- `internal/version` — the version string, set at build time with `-ldflags`.

### Directory layout

```text
main.go                     process assembly, TLS listener and signals
screenshot.png, login.png   panel overview and login page screenshots used by the docs
install.sh                  host installer (release binary by default, user, env, TLS, unit, link)
update.sh                   latest release by default, --build/--pull, keep settings, restart
uninstall.sh                remove service and files; never touches Headscale
scripts/prune-runs.sh       keep the newest workflow runs, called by the release workflow
.github/workflows/release.yml  tag-triggered tests, cross-builds, GitHub release, run pruning
internal/config/            HP_* configuration and validation
internal/auth/              admin state, sessions, CSRF, limiter, login page
internal/hsc/               Headscale CLI client, models, argv commands
internal/dnsconf/           Headscale YAML DNS view and extra-records file
internal/web/               Fiber app, REST/MCP over the operation registry, embedded SPA and i18n
  assets/                   app.css, app.js, ES modules
  i18n/                     en.json, zh-Hans.json, zh-Hant.json
e2e/                        separate Go module with Playwright browser tests
```

## Building and running locally

Requirements: Go 1.26, `openssl`, Chrome and Python 3 for the browser tests.
Headscale itself is only needed for a real run.

```sh
CGO_ENABLED=0 go build -o headscale-panel .   # one static binary
go test ./... && go vet ./...
bash -n install.sh update.sh uninstall.sh scripts/prune-runs.sh
shellcheck install.sh update.sh uninstall.sh scripts/prune-runs.sh
(cd e2e && go test -v ./...)       # browser tests; see e2e/README.md
```


### Releases (CI builds)

Pushing a tag matching `v*` runs `.github/workflows/release.yml` on GitHub
Actions: it runs `go test ./...` and `go vet ./...`, cross-builds static
`CGO_ENABLED=0` Linux binaries for `amd64` and `arm64` (version injected with
`-X headscale-panel/internal/version.Version=<tag>`), packs each tarball with
`headscale-panel`, `install.sh`, `update.sh`, `uninstall.sh` and the docs,
writes `checksums.txt`, and creates or updates the GitHub Release with
`--generate-notes`. A manual `workflow_dispatch` runs the same tests and builds
and uploads the tarballs as Actions artifacts without publishing a release.
The workflow prunes its own runs before and after the jobs, keeping the newest
three (`scripts/prune-runs.sh 3`, needs `actions: write`).

```sh
git tag v0.5.0
git push origin v0.5.0
```

`install.sh` and `update.sh` download the latest release tarball from GitHub by
default, verify its `checksums.txt` line and use the binary inside; `--version
TAG` pins a release and `--binary PATH` uses a local binary without the
network. The Go toolchain is only needed for `--build` (and `--pull`). A manual
release install can also extract the tarball and run `sudo ./install.sh
--hostname …`; the bundled prebuilt binary is used without downloading.

### Install on a host

Run as root next to Headscale:

```sh
sudo ./install.sh --hostname panel.example.com
```

The installer downloads the latest release binary when no local prebuilt binary
is present; `--build` compiles this checkout instead and `--version TAG` pins a
release. Debian and Ubuntu are covered by the apt-get path in the preflight and
`--install-deps`; the release binary is static (`CGO_ENABLED=0`), so the older
Go package in their repositories is not needed.

Installer options:

| Option | Default | Meaning |
| --- | --- | --- |
| `--listen ADDR` | `:8443` | TLS listen address |
| `--path PATH` | keep existing, else generated | Hidden path prefix: `/` plus 16–128 letters, digits, `_` or `-` in one segment |
| `--unknown-path MODE` | keep existing, else `404` | Response outside the hidden path: `404` (empty body) or `444` (close the connection without a response) |
| `--headscale-bin PATH` | `headscale` | Headscale binary, resolved with `command -v` |
| `--headscale-config PATH` | `/etc/headscale/config.yaml` | Headscale config passed as `--config` and read for DNS settings |
| `--dns-records PATH` | from config | Host path of `dns.extra_records_path` when it differs from the config path |
| `--tls-cert PATH` | generated | PEM certificate (full chain); use with `--tls-key` |
| `--tls-key PATH` | generated | PEM private key; must be readable by `headscale-panel` |
| `--hostname NAME` | host FQDN | Name for a generated certificate and the printed URL |
| `--binary PATH` | bundled or latest release | Prebuilt `headscale-panel` binary; skips download and Go |
| `--build` | off | Build from this checkout with Go 1.26+ instead of downloading |
| `--version TAG` | latest | Download release tag `TAG` from GitHub (checksum verified) |
| `--prefix DIR` | unset | Install under `DIR` without `useradd`/systemd (local test) |
| `--no-systemd` | off | Write the unit but do not enable or start it |
| `--check` | off | Run the dependency/host preflight only and exit without changes |
| `--install-deps` | off | Install missing OS packages via the detected package manager (needs root) |
| `-h`, `--help` | — | Show usage |

### Dependency preflight

Before creating a user, directory or binary, `install.sh` checks everything it
needs and reports all missing pieces at once:

- OS tools (`openssl`, coreutils, `sed`, `awk`, `grep`, and on a host also
  `systemctl`, `journalctl`, `useradd`, `usermod`, `groupadd`, `runuser`);
- for the default release download: `curl` or `wget`, `tar`, `gzip`,
  `sha256sum` and `uname`;
- `go` only for `--build` (a prebuilt `headscale-panel` in the checkout,
  `--binary PATH` or a release download needs no Go toolchain);
- on a host: systemd is running, the Headscale binary and config exist, the
  Headscale Unix socket exists, and `headscale users list -o json` works as
  root;
- a supplied `--tls-cert`/`--tls-key` pair is present, readable and parses as
  PEM.

Missing packages are printed as a ready-to-copy command for apt-get, dnf, yum,
pacman, zypper or apk; `--install-deps` runs that package manager to install
them, including `curl` and `openssl` on a minimal Debian or Ubuntu image, and
`golang-go`/`golang` when `--build` is used. `--build` requires Go 1.26 or newer
and fails with that message on older toolchains. Headscale itself is
never installed automatically: its binary/config/socket must already exist and
the error tells you to install Headscale or pass `--headscale-bin`/`--headscale-config`.
No files are touched while the preflight fails. `--check` runs only this
preflight and exits 0/1, so a minimal host can be inspected before installing.

What the installer does:

1. Creates the `headscale-panel` system user and group and a 0700 state
   directory at `/var/lib/headscale-panel`; installs the binary to
   `/usr/local/bin/headscale-panel`.
2. Uses `--tls-cert`/`--tls-key`, or keeps the previous pair from `panel.env`,
   or generates a self-signed pair under `/etc/headscale-panel/tls` for
   `--hostname`. On a host install it verifies the service user can read both
   files and fails with advice if not.
3. Adds the service user to the group of the Headscale config and socket, then
   checks that the config is readable and `headscale users list -o json` works
   as that user. If either fails it stops and prints the exact command to fix
   the permission or socket setting.
4. Resolves the records file from `--dns-records` or the config and notes when
   it is not writable by the service user.
5. Writes `/etc/headscale-panel/panel.env` (0640 root:headscale-panel) with the
   hidden path from `--path`, the existing `panel.env` or a generated 32-hex
   prefix, writes the systemd unit, enables and restarts the service, and prints
   the URL plus the one-time setup link when found in the journal.

Re-running `install.sh` keeps the existing hidden path (unless `--path` is
given), listen address, TLS paths, Headscale config and binary path, DNS
records path, timeout, TLS reload interval, unknown-path response mode and admin
account.

### Update

```sh
sudo ./update.sh                # download the latest release, reinstall, restart
sudo ./update.sh --path /0123456789abcdef # change the hidden path prefix as well
sudo ./update.sh --unknown-path 444 # close the connection outside the hidden path
sudo ./update.sh --version TAG  # install a specific release
sudo ./update.sh --build --pull # git pull --ff-only, build, reinstall, restart
sudo ./update.sh --binary PATH  # install a prebuilt binary
```

`update.sh` requires an existing install (`panel.env`), replaces the binary,
unit and environment file, keeps every setting listed above (unless `--path`
changes the hidden path or `--unknown-path` changes that response), and restarts
the service. By default it downloads the
latest release tarball and verifies its checksum; `--version TAG` pins one,
`--build` compiles the checkout (with `--pull` pulling first), and `--binary
PATH` skips both network and Go. It also takes `--prefix DIR`, `--no-systemd`
and `--install-deps` for test installs; before pulling, downloading or building
it reports missing tools with the same package hints.
`systemctl reload headscale-panel` sends `SIGHUP` and applies a renewed TLS
certificate immediately; changed certificate files are also picked up on their
own (see [TLS](#tls)).

### Local test install

`./install.sh --prefix DIR` puts the binary, config, TLS files, state and unit
under `DIR`, skips user creation and systemd, and prints a foreground
`set -a; . panel.env; exec …` command. It uses a prebuilt binary in the
directory when present, otherwise downloads the latest release, unless `--build`
or `--binary` is given. `./uninstall.sh --prefix DIR` removes it.
`update.sh --prefix DIR` updates it in place.

The systemd unit runs with `NoNewPrivileges`, an empty capability set,
`ProtectSystem=strict`, `ProtectHome`, `PrivateTmp`, `PrivateDevices`,
`ProtectKernelTunables`, `ProtectKernelModules`, `ProtectControlGroups`,
`RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX`, `RestrictNamespaces`,
`LockPersonality`, `MemoryDenyWriteExecute`, and `ReadWritePaths` limited to
the state directory plus the extra-records file when one is configured and
writable.

## First start and login

On a fresh state directory the service logs a one-time link:

```
https://<host>:8443/<hidden-path>/setup?token=<token>
```

The token lives in memory for an hour and dies on restart; the link works once.
The setup page asks for an admin user name and a password of at least 12
characters. Only the argon2id hash goes to `admin.hash`, the name to
`admin.user`. The login page is under `<hidden-path>/login`; it is a split page
with the brand and abstract mark on the left and the sign-in card on the right
(its title starts the card, with no icon above it), and it accepts the built-in
administrator or any enabled managed panel account. A
session cookie is valid for 12 hours. Changing the built-in password (on My
account) or username (in Settings) rotates the session key, ends every session
and returns to the login page. Managed accounts live in `accounts.json`; their
edits bump a persisted session version so old cookies stop working at once.

<p align="center">
  <img src="login.png" alt="Headscale Panel login page: brand and abstract orbit mark on the left, sign-in card on the right"/>
</p>

Forgetting the built-in password: remove `admin.hash` in
`/var/lib/headscale-panel` and run `systemctl restart headscale-panel`; a new
setup link appears in the journal. Managed accounts can be reset or deleted by
an administrator on Panel users, or by editing/removing `accounts.json` while
the service is stopped.


## Configuration

All settings are environment variables read from
`/etc/headscale-panel/panel.env`.

| Variable | Default | Meaning |
| --- | --- | --- |
| `HP_LISTEN` | `:8443` | TLS listen address |
| `HP_TLS_CERT` | required | PEM certificate (full chain) |
| `HP_TLS_KEY` | required | PEM private key |
| `HP_TLS_RELOAD_INTERVAL` | `30s` | How often the certificate and key files are checked for changes; any non-negative Go duration, `0` disables the watcher (`SIGHUP` and Settings reload still work) |
| `HP_PATH` | required | Hidden path prefix: `/` plus 16–128 letters, digits, `_` or `-`; one segment, no trailing slash; set with `--path` or edit `panel.env` |
| `HP_STATE_DIR` | `/var/lib/headscale-panel` | Directory for `admin.hash`, `admin.user`, `accounts.json`, and temporary policy files |
| `HP_HEADSCALE_BIN` | `headscale` | Headscale CLI binary |
| `HP_HEADSCALE_CONFIG` | empty | Passed as `--config` when set; empty lets Headscale search its default paths. The DNS page reads this file, or `/etc/headscale/config.yaml` when it exists |
| `HP_DNS_RECORDS_PATH` | empty | Host path of Headscale's `dns.extra_records_path` file when it differs from the path in the config (for example, Headscale in a container) |
| `HP_HEADSCALE_TIMEOUT` | `15s` | Per-command timeout; any positive Go duration |
| `HP_UNKNOWN_PATH` | `404` | Response outside `HP_PATH`: `404` sends an empty body with no `Server` header; `444` closes the connection without any response (nginx-style drop; clients see an empty reply) |

The process refuses to start when `HP_PATH` is missing or weak, when TLS files
are unset, when the certificate pair cannot be loaded, when
`HP_HEADSCALE_TIMEOUT` is not a positive duration, when
`HP_TLS_RELOAD_INTERVAL` is not a non-negative duration, or when
`HP_UNKNOWN_PATH` is neither `404` nor `444`.

## TLS

The panel terminates TLS itself: it loads `HP_TLS_CERT` and `HP_TLS_KEY` at
startup, serves TLS 1.2+ over HTTP/1.1, and has no plain-HTTP listener. It
checks both files for content changes every `HP_TLS_RELOAD_INTERVAL` (default
`30s`) and swaps in a renewed pair without a restart, so ACME renewals take
effect on their own. `SIGHUP` or **Reload certificate** in Settings applies a
change immediately. A missing, half-written or mismatched pair keeps the old
certificate in service, logs the error once and is retried when the files
change again; the watcher logs successful reloads. No port 80 redirect is
served, so `/` reveals nothing on either scheme. A self-signed installer
certificate produces browser warnings until replaced. External certificate/key
files must be readable by the `headscale-panel` user.

## Hidden path and response headers

Every route — panel, assets, login, setup, logout and API — sits under
`HP_PATH`. Any other path, including `/`, `/favicon.ico` and `/robots.txt`,
answers `404` with an empty body, no `Server` header and no redirect. With
`HP_UNKNOWN_PATH=444` the connection is closed instead, without a status line,
headers or body (nginx's 444; clients report an empty reply). Response
cookies use `Path=<HP_PATH>` and are `Secure`; the session cookie is `HttpOnly`
and `SameSite=Strict`, the CSRF cookie is readable by the page for the
double-submit header. Inside the hidden prefix every response carries:

- `Content-Security-Policy: default-src 'none'; script-src 'self' 'nonce-…';
  style-src 'self' 'nonce-…'; connect-src 'self';
  form-action 'self'; base-uri 'none'; frame-ancestors 'none'`
- `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`,
  `X-Frame-Options: DENY`,
  `Permissions-Policy: camera=(), microphone=(), geolocation=()`,
  `Strict-Transport-Security: max-age=31536000`.
- API responses also send `Cache-Control: no-store`; the panel document is not
  cached, while hashed static assets are `immutable`.

Changing `HP_PATH` invalidates existing bookmarks and cookies; edit `panel.env`
and restart. The installer preserves the existing path on reinstall.

## Headscale permissions

The service user needs exactly what the CLI needs:

- **Config read access.** `headscale` reads its `config.yaml` on every CLI run.
  The installer adds the service user to the group owning the file and checks
  that the user can read it; fix with `chgrp <group> config.yaml && chmod 0640
  config.yaml` when needed.
- **Socket access.** The CLI talks to Headscale over `unix_socket` (from the
  config, default `/var/run/headscale/headscale.sock`). Headscale must create
  the socket with group read/write access, for example
  `unix_socket_permission: "0770"`. The socket inherits the group of the
  directory or the Headscale process; the installer adds the service user to
  the group it finds on the socket or the config and verifies with `users list`.
- **Extra records write access.** When `dns.extra_records_path` is configured,
  the service user needs write access to that file (for example
  `chgrp headscale-panel <file> && chmod 0660 <file>`). The systemd unit also
  adds that file to `ReadWritePaths` when the installer finds it writable.

The installer never edits Headscale's configuration and never restarts
Headscale.


## API endpoints

Public pages under `<HP_PATH>`: `GET /login`, `POST /login` (form), `GET /logout`,
`GET /setup`, `POST /setup` (form). Everything else uses the SPA shell, assets
under `<HP_PATH>/static/<name>`, JSON under `<HP_PATH>/api/`, and the MCP
endpoint at `<HP_PATH>/mcp` (see [AI access and MCP](#ai-access-and-mcp)). API calls
need either the session cookie (writes also need `X-CSRF-Token` matching the
`hp_csrf` cookie) or `Authorization: Bearer hsp_...` (no CSRF; permissions and
zones come from the token, see [AI access and MCP](#ai-access-and-mcp)). Errors
are `{"error": "..."}`; `POST /call` answers `{"ok": true, "result": ...}` or
`{"ok": false, "error": "..."}`.

| Method and path | Body / result |
| --- | --- |
| `GET /meta` | panel version, admin user, hidden path, Headscale version or `headscale_error`, and TLS leaf info (`tls`) or `tls_error` |
| `GET /overview` | snapshot: versions, TLS summary, node/user/key counts and DNS/policy availability; sections appear only when the caller holds the matching view permission, filtered by zones |
| `GET /diagnose` | expired and 7-day-expiring nodes, users without nodes, unused expired and 24h-expiring pre-auth keys (sections follow the caller's view permissions) |
| `GET /me` | signed-in account: username, role, permissions, zones (`headscale_user_ids`), `all_headscale_users`, `builtin` |
| `POST /me/password` | `{"current": "...", "new": "..."}` changes the signed-in account's password; clears the session cookie |
| `GET /accounts` | built-in administrator followed by managed accounts (no hashes) |
| `POST /accounts` | `{"username", "password", "role", "headscale_user_ids"?, "disabled"?}` creates an account; 201 |
| `PUT /accounts/:id` | partial update of username, password, role, zones or disabled; 400 for self-disable/self-role-change |
| `DELETE /accounts/:id` | deletes a managed account; refused for the built-in admin and oneself |
| `GET /nodes` | `{"nodes": [...]}` with epoch-second timestamps and display name; filtered to the operator's zones |
| `GET /nodes/:id` | `{"node": {...}}`; 404 for an unknown or out-of-zone node |
| `POST /nodes/register` | `{"key": "login URL or hskey-authreq key", "user": "..."}` |
| `POST /nodes/:id/rename` | `{"name": "..."}` |
| `POST /nodes/:id/expire` | `{"mode": "now" \| "disable"}` or `{"mode": "at", "at": RFC3339}` |
| `POST /nodes/:id/tags` | `{"tags": ["tag:..."]}` (at least one) |
| `POST /nodes/:id/routes` | `{"routes": ["10.0.0.0/8"]}` replaces approved routes |
| `DELETE /nodes/:id` | deletes the node |
| `GET /users` | `{"users": [...]}`; filtered to the operator's zones |
| `POST /users` | `{"name": "...", "display_name"?: "...", "email"?: "..."}` |
| `POST /users/:id/rename` | `{"name": "..."}` |
| `DELETE /users/:id` | destroys the user |
| `GET /keys` | `{"keys": [...]}` with masked keys; filtered to the operator's zones |
| `POST /keys` | `{"user_id", "expiration"?: "1h", "reusable", "ephemeral", "tags"}` → `{"key": "full value"}` |
| `POST /keys/:id/expire`, `DELETE /keys/:id` | expire or delete a key |
| `GET /policy` | `{"available": bool, "text": HuJSON, "error"?: "..."}` |
| `POST /policy/check` | `{"text": HuJSON}` runs `policy check -f` only (dry run) → `{"ok": true, "valid": true}`; errors return 400 |
| `PUT /policy` | `{"text": HuJSON}` runs `policy check -f` then `policy set -f`; errors return 400 |
| `GET /dns` | DNS settings, inline records, records file path, records, `editable`, error fields |
| `PUT /dns/records` | `{"records": [{"name", "type", "value"}]}` rewrites the records file; 403 when not writable, 400 for no path or validation errors |
| `GET /tools` | operation manifest (`name`, `description`, `permission`, `read_only`, `input_schema`) filtered to the caller's permissions |
| `POST /call` | `{"tool": "rename_node", "arguments": {...}}` runs one operation; tool names match MCP tools |
| `GET /tokens` | `{"tokens": [...]}` without hashes or secrets; admin only (`accounts.manage`) |
| `POST /tokens` | `{"name", "permissions", "headscale_user_ids"?, "expires_at"?}` → 201 `{"token": "hsp_...", "record": {...}}`; the full token is shown once |
| `DELETE /tokens/:id` | revokes a token immediately; 404 when unknown |
| `GET /ai-access` | `{"enabled": bool}` global AI access switch; admin only |
| `PUT /ai-access` | `{"enabled": bool}` flips the global switch; tokens answer 403 while off; admin only |
| `GET /audit` | `{"entries": [...]}` newest last; `?limit=` 1–500 (default 50); admin only |
| `POST /settings/username` | `{"current_password": "...", "name": "..."}` changes the built-in admin name; clears the session cookie |
| `POST /settings/tls/reload` | reloads the configured certificate and key |

Every API call is checked against an allow list keyed by method and route:
view and write permissions follow the role table above, operator lists are
filtered to zone user IDs, and node/key writes re-check the object's owner.
Unknown API routes and routes outside the account's role return 403 with a JSON
error; the built-in administrator and managed administrators carry every
permission.

Request values are validated (identifiers, names, tags, CIDR routes, RFC3339
timestamps, durations) before any Headscale command runs, and no value reaches
a shell. Node and key IDs are positive integers. Invalid JSON bodies return 400;
Headscale CLI failures return 502 except policy saves and checks, which return
400 with Headscale's message.

Each read or write operation is defined once in the operation registry
(`internal/web/ops.go`): schema, required permission, read-only flag, real
implementation and, for mutating operations, a dry-run preview. Argument
parsing, validation and zone checks live in `ops_prepare.go` and are shared by
the real call and the preview. REST routes (`handlers.go`, `handlers_users.go`,
`handlers_settings.go`, `handlers_dns.go`) are thin adapters that marshal path
and body values into the same registry call; `/api/call` and the MCP tools call
the registry directly. Adding an operation means one registry entry plus, if it
should have a dedicated REST URL or page, a route and an `authz.go` rule.

## AI access and MCP

**Tokens.** An administrator creates tokens on **AI access** or through
`/api/tokens` (both need `accounts.manage`). A token value looks like
`hsp_<16-hex-id>_<43-char-secret>` and carries an explicit permission list, an
optional zone list (Headscale user IDs; empty means all users) and an optional
expiry. Only the SHA-256 of the secret is stored (`tokens.json`, 0600); the
full value is returned once at creation. A revoked or expired token returns 401
on the next call. `last_used_at` is refreshed at most once a minute.

**Global switch.** `GET /api/ai-access` and `PUT /api/ai-access`
(`{"enabled": bool}`, admin only) back the **Global AI access** switch on the
AI access page. Turning it off persists `"disabled": true` in `tokens.json`;
every Bearer request to `/api/*` and `/mcp` then returns 403
`{"error": "AI access is disabled"}`, including valid tokens. Tokens are kept
(expiry keeps counting) and work again as soon as the switch is turned back on;
session cookies, token management and the setup/login pages are unaffected.
While off, `/api/tokens` still lists and revokes tokens so a compromised token
can be removed.

**REST.** Send `Authorization: Bearer hsp_...` to any route under
`<HP_PATH>/api/`. The request is authorized by the same allow list, zone
filters and object checks as a session account; the token's permissions limit
every call (a missing permission returns 403), and the token does not need a
cookie or CSRF header. Browser-only actions stay session-only: `/api/me/password`
refuses tokens. A token with `accounts.manage` can manage tokens, accounts and
read the audit log, like an administrator.

```sh
TOKEN=hsp_...
curl -sk -H "Authorization: Bearer $TOKEN" https://host:8443/<hidden-path>/api/overview
curl -sk -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"text":"{\"acls\":[]}"}' https://host:8443/<hidden-path>/api/policy/check
curl -sk -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"tool":"list_nodes","arguments":{}}' https://host:8443/<hidden-path>/api/call
```

**MCP.** `<HP_PATH>/mcp` is a stateless Streamable HTTP MCP endpoint: POST
JSON-RPC 2.0 requests (single or batch) with `Authorization: Bearer hsp_...`;
GET returns 405; there is no SSE stream and no session id. Supported methods
are `initialize`, `notifications/initialized`, `ping`, `tools/list` and
`tools/call`; protocol versions `2025-06-18` (default), `2025-03-26` and
`2024-11-05` are negotiated, and any other requested version gets
`2025-06-18`. `tools/list` returns only tools the token's permissions allow.
`tools/call` returns the operation result as JSON text content and sets
`isError: true` with the error message for validation, permission or Headscale
failures; an unknown tool is JSON-RPC error `-32602`. The tools are the
registry operations: `get_meta`, `overview`, `diagnose`, `list_nodes`,
`get_node`, `register_node`, `rename_node`, `expire_node`, `set_node_tags`,
`set_node_routes`, `delete_node`, `list_users`, `create_user`, `rename_user`,
`delete_user`, `list_keys`, `create_key`, `expire_key`, `delete_key`,
`get_policy`, `check_policy`, `set_policy`, `get_dns`, `set_dns_records`.
Mutating tools take effect immediately; `check_policy` validates HuJSON without
saving it.

```sh
curl -sk -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}' https://host:8443/<hidden-path>/mcp
```

**Dry run.** Every mutating operation accepts `"dry_run": true` inside its
arguments. Through MCP send it in `tools/call` `arguments`; through REST use
`POST /api/call` with the same flag inside `arguments`. The call then runs the
same argument parsing, permission and zone checks, validates the change, reads
the current object for context and returns a preview instead of touching
Headscale or the DNS file:

```sh
curl -sk -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"tool":"delete_node","arguments":{"id":4,"dry_run":true}}' \
  https://host:8443/<hidden-path>/api/call
```

The result is `{"ok": true, "result": {"dry_run": true, "tool": "delete_node",
"effect": "would permanently delete machine …", "current": {…}, "changes": {…},
"impact": {…}}}`; `current`, `changes` and `impact` appear when relevant.
`delete_user` reports `nodes_owned` and `keys_owned`; `create_key` and
`register_node` never echo the key; `set_policy` validates with `policy check -f`;
`set_dns_records` returns the sorted records that would be written. Read-only
operations ignore `dry_run` and return their normal result. Dry-run calls are
also audited with `"dry_run": true`. To apply the real change, call again
without `dry_run` (or drop it from the arguments).

**Audit.** Every operation run with a token (REST, `/api/call` or MCP) appends
one JSON line to `audit.log` (`time`, `token_id`, `token_name`, `tool`,
`dry_run` when true, `ok`, `status`, `error`, `duration_ms`). Arguments and
results are never logged, so pre-auth keys and policy text do not reach the
file. The file keeps at most about 5 MiB of entries; when full it rotates once
to `audit.log.1` and restarts. Session-cookie calls are not logged.

## State and data

`/var/lib/headscale-panel` (0700, owned by the service user) holds:

- `admin.hash` — argon2id PHC string of the built-in admin password (0600).
- `admin.user` — the built-in admin login name (0600).
- `accounts.json` — managed panel accounts: argon2id hashes, roles, zone IDs,
  disabled flag, session versions and a forward-only generation counter (0600).
- `tokens.json` — AI access tokens (SHA-256 secret hashes, names, permission
  lists, zone IDs, expiry, creation and last-used timestamps) and the global
  `disabled` switch flag (0600).
- `audit.log` and its one rotated copy `audit.log.1` — token-call audit lines
  (0600).
- short-lived `policy-*.hujson` files while checking or saving a policy.

There is no database. The audit log records token calls only; Headscale keeps
its own users, nodes, keys and policy.

## Maintenance

### Status, logs and restarts

```sh
systemctl status headscale-panel
journalctl -u headscale-panel -f
systemctl restart headscale-panel     # after env/config permission changes
systemctl reload headscale-panel      # SIGHUP: reload TLS certificate only
```

The panel logs startup (URL, setup link when pending, version) and certificate
reload results, automatic or manual; it does not log request or response
bodies. Headscale's own log is separate.

### Backups

Back up what the panel cannot regenerate:

- `/var/lib/headscale-panel` — `admin.hash`, `admin.user`, `accounts.json`,
  `tokens.json` and `audit.log`/`audit.log.1` (0700/0600). The hash is the
  built-in admin credential; restoring it restores the old password,
  `accounts.json` carries the managed accounts and `tokens.json` the hashed AI
  tokens (a restored token file revives revoked tokens, and a token file without
  its matching backup revokes them). Restart the service after restoring
  state.
- `/etc/headscale-panel` — `panel.env` (hidden path, listen address, paths,
  timeout, TLS reload interval, unknown-path response mode) and generated TLS
  files under `tls/`. Keep mode 0640 for `panel.env` and `root:headscale-panel`
  on it.
- Any external certificate/key paths named in `panel.env`, and the
  `dns.extra_records_path` JSON file if used.

Headscale's own database, configuration and keys are separate; back those up
with Headscale. Restoring files requires the original ownership/modes or the
service user cannot read them.

### TLS renewal with certbot

The default install stores its pair under `/etc/headscale-panel/tls/`, and
`panel.env` points there. Point certbot's deploy hook at those files so renewal
needs no manual copy; the hook only makes the copy readable by the service user,
because the panel picks up changed files on its own:

```sh
# /etc/letsencrypt/renewal-hooks/deploy/headscale-panel.sh
#!/bin/sh
set -e
install -m 0644 /etc/letsencrypt/live/panel.example.com/fullchain.pem /etc/headscale-panel/tls/cert.pem
install -m 0640 -g headscale-panel /etc/letsencrypt/live/panel.example.com/privkey.pem /etc/headscale-panel/tls/key.pem
```

The panel swaps in the new pair within `HP_TLS_RELOAD_INTERVAL` (default 30s);
`systemctl reload headscale-panel` applies it immediately. Pointing
`HP_TLS_CERT` and `HP_TLS_KEY` straight at `/etc/letsencrypt/live/…` works the
same way when the service user can read both files, because certbot updates the
symlink targets. Make the hook executable (`chmod 0755`). If you installed with
`--tls-cert`/`--tls-key` pointing at other paths, update those files in place
instead and make sure the service user can read the key.

### Changing the hidden path or settings

Change the hidden path with `sudo ./update.sh --path /0123456789abcdef` (or
`sudo ./install.sh --path /0123456789abcdef`); the installer validates the prefix,
rewrites `panel.env` and restarts the service. For other settings, edit
`/etc/headscale-panel/panel.env` and run `systemctl restart headscale-panel`.
Changing `HP_PATH` invalidates bookmarks and cookies and the old prefix returns
empty 404s (or dropped connections with `HP_UNKNOWN_PATH=444`); changing
`HP_TLS_CERT`/`HP_TLS_KEY` requires the service user to be able to read the new
files and content changes are picked up without a restart; changing
`HP_HEADSCALE_TIMEOUT`, `HP_DNS_RECORDS_PATH`, `HP_TLS_RELOAD_INTERVAL` or
`HP_UNKNOWN_PATH` takes effect on restart. `update.sh` and a re-run of
`install.sh` keep the values already written in `panel.env` unless the matching
option is passed.

### Upgrading Headscale

Upgrade Headscale with its own package/database backup procedure, then open the
panel and check Overview, Machines and Access control. The panel parses
Headscale v0.29 JSON fields by name; treat a new Headscale minor as unverified
until checked. Changing Headscale's config permissions or socket group may
require rerunning `sudo ./install.sh` so the service user is added to the new
group.

### Restoring an admin account

Remove `/var/lib/headscale-panel/admin.hash` and restart the service to get a
fresh one-time setup link in the journal; or restore `admin.hash`/`admin.user`
from backup and restart. Restoring `accounts.json` restores the managed
accounts; leaving it out leaves only the built-in administrator. Changing the
built-in password on My account or the username in Settings signs every account
out.

## Tests

### Go tests

The unit and HTTP tests build the Fiber app with a fake `headscale` script and
cover: empty 404 and dropped connections outside the hidden path, setup token
and login flow, session expiry, password-change invalidation, managed account
store validation/CRUD/roles/scopes/session versions, administrator versus
viewer versus zone-operator API permissions and out-of-scope refusals, CSRF
refusal, validation rejection
(including display name, email and user rename), argv construction,
`users create`/`users rename` flags, policy check-before-set, an empty database
policy reported as `acl policy not found`, DNS status/save validation/read-only
handling, machine registration URL/key normalisation and argv, token store
validation/expiry/revocation, constant-time token ID and hash comparison, Bearer and session access on
`/api/*`, token permission and zone limits, operation registry parity, MCP
initialize/tools/list/tools/call/batch/error handling, token audit logging and
rotation, the global AI access switch, dry-run previews for every mutating
operation (no CLI mutation, no file write), username change, manual and
automatic TLS reload (including a certificate replaced before its
key), gzip negotiation and compressed responses, zero-allocation checks for
headers and route matching, versioned module imports, meta fields, error
extraction and timeouts.

```sh
go test ./...
go vet ./...
staticcheck ./...
gofumpt -l .
```

### Browser tests

The `e2e` directory is a separate Go module so playwright-go stays out of the
root `go.mod`. Its `TestMain` builds the panel, generates a certificate, starts
the real binary with a temp state directory and a stateful Python fake
Headscale, and drives Chrome at 1500×950 and 390×844. The suite covers setup
and login, sidebar navigation and the mobile drawer, machine filter/detail/
rename/tags/approved routes/registration/delete, user create/rename/delete,
access-control rule and group editing with preview/save and file formatting,
DNS settings/record add/rejected invalid value, auth-key create/delete,
certificate reload, Panel users create/delete with a viewer and a zoned
operator signing in to check hidden controls, scoped lists and the No access
page, AI access token creation/revocation with live Bearer REST, `/api/call` and
`/mcp` calls, dry-run preview and the global switch (off rejects the token,
on restores it), plus the recent-activity card, dialog fit, no horizontal
overflow, and theme display in light and dark
on desktop, phone and the split login page (left mark/right card geometry, no
icon in the sign-in card, computed colours, contrast, field/card separation,
dark cancel-button separation, neutral badges, no sidebar logo or favicon,
localStorage persistence, and CSP-enabled login boot).
Browser console and page errors fail the test.

```sh
cd e2e && go test -v ./...
```

It needs Go, Chrome (`channel: chrome`), Python 3 for the fake CLI and the
Playwright driver; no Docker and no Headscale binary. See
[e2e/README.md](e2e/README.md).

A local verification run against a real Headscale v0.29.7 container (dedicated
user, socket 0770, config 0640, `policy.mode: database`, shared extra-records
file) covered setup, login, structured ACL edits, DNS settings and records,
certificate reload, username change, and registering a real `tailscale up`
login URL from the Machines dialog (node joined with "Success."). A later run
against the Headscale v0.29.7 binary verified managed accounts end to end:
creating non-administrator accounts, zone-operator node/key scope and refusals,
viewer read-only API access and self password change, and immediate session
invalidation after disabling an account.

## Implementation notes

- `internal/hsc` runs `headscale` with argv only; `--config` is prepended when
  configured. Error extraction only trusts an anchored `Error: ...` line,
  logfmt `error="..."` fields with proper quote/escape parsing, or an error/fatal
  `msg="..."`, then strips the gRPC prefix `rpc error: code = … desc = `. The
  configured config path and temporary policy file path are replaced with
  generic labels, and a silent CLI failure returns a generic message instead of
  `exec` details; filesystem paths stay in server logs. API handlers likewise
  log internal errors server-side and return generic 500/502 bodies.
- Headscale serialises empty lists as `null`; every list is normalised to `[]`.
  Timestamps arrive as `{seconds, nanos}` and are sent to the page as epoch
  seconds.
- Pre-auth keys are created with `-o json` to capture the full key; the list
  endpoint masks them.
- Access control parses HuJSON in the browser: a tolerant parser strips line and
  block comments and trailing commas, structured edits write two-space JSON, and
  the preview uses an LCS line diff. Headscale validates every save.
- Users create appends `--display-name`/`--email` only when non-empty; rename
  uses `users rename -i <id> --new-name <name>`. Machine registration extracts
  the auth id from a `/register/<id>` URL (or accepts a bare key) and runs
  `headscale auth register --user <user> --auth-id <id>`.
- Session cookies use one signed format, `v3|kind|base64url(user)|expiry|nonce|version|account-id`
  with `kind` either `builtin` or `account`. The HMAC key is derived from the
  built-in hash; parsing is strict and there is no legacy fallback. Every
  managed-account request reloads the account by ID and checks enabled plus
  version. Scope checks fetch the node/key owner from Headscale only for
  restricted accounts, so administrators pay no extra CLI call. Self password
  changes and Panel user edits clear the cookie; built-in password changes
  rotate the shared key.
- The Material 3 layer lives near the end of `internal/web/assets/app.css` as a
  token and component override over the older stylesheet, followed by a small
  light-mode clarity layer for fields, dialogs, menus and active pills.
- `internal/dnsconf` parses Headscale's YAML config with `yaml.v3`, reads the
  extra records JSON file, and writes it in place (preserving its mode) so
  Headscale's file watcher picks the change up. No record types beyond A and
  AAAA are accepted, matching Headscale's config example.
- `meta` carries the hidden path and parsed TLS leaf details; the Settings
  reload endpoint, `SIGHUP` and the automatic file watcher share one loader
  that keeps the old certificate on a bad pair. The watcher fingerprints file
  contents every `HP_TLS_RELOAD_INTERVAL` (default 30s), so in-place writes,
  timestamp-preserving copies and symlink flips all count.
- The front end is plain ES modules and hand-written CSS embedded with
  `go:embed`; there is no build step. Every asset URL (including module imports)
  carries its content hash and is served immutable; the page also emits
  `modulepreload` links so the module graph loads in parallel. Static assets
  and the pre-rendered page documents are gzip-compressed once at startup and
  served with `Vary: Accept-Encoding`; API JSON bodies of 256 bytes or more are
  gzip-compressed when the client accepts gzip. The page dictionary is merged
  from `internal/web/i18n/{en,zh-Hans,zh-Hant}.json` at startup and embedded in
  the document as data. The API route allow-list is compiled into path
  segments at startup, and `Accept-Encoding` is parsed in place, so both
  per-request checks allocate nothing on the common path.


## FAQ

### What if the host is missing dependencies?

Run `sudo ./install.sh --check` first: it changes nothing and lists every
missing command with one package-manager command. Either run that command or
rerun with `--install-deps` to install missing OS packages with apt-get, dnf,
yum, pacman, zypper or apk. Debian and Ubuntu need `openssl` and `curl` at
most, both installed by `--install-deps`; the default release binary avoids the
Go toolchain entirely. Headscale itself is not installed automatically: install
Headscale first (or point `--headscale-bin`/`--headscale-config` at it) and
make sure it is running with its Unix socket present. If Go is only needed to
build, `--binary PATH` skips the Go requirement, and `--prefix DIR` tests the
panel without systemd or root. The preflight runs before any file, user or
service is changed.

### Do I need HTTPS, and how do I get a certificate?

The panel always speaks HTTPS: `HP_TLS_CERT` and `HP_TLS_KEY` are required and
there is no plain-HTTP mode and no port 80 listener. The installer generates a
self-signed pair when neither is given; browsers warn until you replace it.
There is no ACME client built in. Obtain a certificate with any tool (for
example certbot), make both files readable by `headscale-panel`, install with
`--tls-cert`/`--tls-key`, and reload with `systemctl reload headscale-panel` or
**Reload certificate** in Settings after renewal.

### Why is Access control read-only?

The panel edits the policy with `headscale policy set`, which only works when
Headscale uses `policy.mode: database`. In file mode the page shows Headscale's
error instead of the editor. A fresh database-mode server whose `policy get`
returns `acl policy not found` opens as an editable `{}`. Structured edits drop
comments and trailing commas; the file editor preserves what you type until
saved.

### Why can't I edit DNS records?

The DNS settings table only reads `config.yaml`; the panel never writes it.
Extra records are editable only when `dns.extra_records_path` (or
`HP_DNS_RECORDS_PATH`) names a JSON file that exists and is writable by the
service user, and only A/AAAA records are accepted. Inline `dns.extra_records`
in the config are shown read-only. If the file is not writable, run
`chgrp headscale-panel <file> && chmod 0660 <file>` and reinstall so the systemd
unit adds it to `ReadWritePaths`.

### How do I update or keep settings?

Run `sudo ./update.sh` to install the latest release, `--path PATH` to change
the hidden path, `--unknown-path MODE` to switch the response outside it,
`--version TAG` to pin one, `--build --pull` to pull and build
this checkout, or `--binary PATH` for a local binary. It keeps the hidden path
(unless `--path` is given), listen address, TLS paths/files, Headscale config
and binary path, DNS records path, timeout, TLS reload interval, unknown-path
response mode and admin account, rewrites the binary/unit/env and restarts the
service. Re-running
`install.sh` preserves the same settings.

### I forgot the admin password

Remove `/var/lib/headscale-panel/admin.hash`, run
`systemctl restart headscale-panel`, and the journal prints a new one-time
setup link. Changing the password or username in Settings ends every session.
See [Restoring an admin account](#restoring-an-admin-account).

### Which Headscale versions does it support?

The panel parses the CLI JSON of Headscale v0.29 and was verified against
v0.29.7. Fields such as `given_name`, `approved_routes` and
`expiration.seconds` are read by name; treat a new Headscale minor as unverified
until the tests and a real check cover it.

### Is the hidden path authentication?

No. It keeps the panel out of scanner results; anyone who learns the URL still
needs a panel account password (or the built-in administrator password). Bind
the panel to a tailnet interface or firewall it when the network matters, and
treat TLS SNI/certificate transparency as public.

## Removal

`sudo ./uninstall.sh` stops and disables the service, removes
`/usr/local/bin/headscale-panel`, the unit, `/etc/headscale-panel` (including
generated TLS files) and `/var/lib/headscale-panel` (the admin hash), then
deletes the `headscale-panel` system user and group. `--keep-state` keeps the
state directory. `--prefix DIR` removes a test install under `DIR` and prunes
the empty installer directories it created, leaving other files in `DIR` alone.

What is left behind: Headscale, its configuration, database and keys, and the
Headscale group membership entries for other users are untouched. The
`headscale-panel` user's membership of the Headscale group disappears with the
user. External certificates and extra-records files are not removed.

