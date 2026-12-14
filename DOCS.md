# headscale-panel documentation

This document describes the current `main` tree. No tagged release exists yet.
The headscale fields the panel relies on come from headscale v0.29.

## Contents

- [What it is](#what-it-is)
- [Install and update](#install-and-update)
- [First start and login](#first-start-and-login)
- [Pages](#pages)
- [Configuration](#configuration)
- [TLS](#tls)
- [Hidden path](#hidden-path)
- [Headscale permissions](#headscale-permissions)
- [API](#api)
- [State and data](#state-and-data)
- [Tests](#tests)
- [Implementation notes](#implementation-notes)
- [Removal](#removal)

## What it is

One static Go binary with the page, stylesheet, renderer and three languages
embedded. It runs as the `headscale-panel` service user on the headscale host,
answers on one HTTPS port, and invokes the local `headscale` CLI over its Unix
socket with separate argv entries. No shell is involved, no Node runtime, no
container, no database and no state beyond two small files in the state
directory.

The look follows Material 3 (Android 14 / Material You): a Navigation Drawer
with a pill-shaped active item, pill buttons and chips, filled fields, 20px
cards and 28px dialogs. The palette is a Tailscale-like two-tone scheme: pure
black surfaces with a white primary in dark mode, white surfaces with a black
primary in light mode; status colours stay semantic. In light mode cards are
light grey on white, fields are white with a visible hairline, dialogs and
menus are white, and the active nav item / tab is a black pill with white text.
The login page follows the system preference or the stored panel theme. It is
applied as a layer over the neutral stylesheet that came from `amneziawg-ui`.
The page set follows headplane: Overview, Machines, Users, Access control, DNS,
Auth keys and Settings.

## Install and update

On the host, run as root:

```sh
sudo ./install.sh --hostname panel.example.com \
  --tls-cert /etc/letsencrypt/live/panel.example.com/fullchain.pem \
  --tls-key  /etc/letsencrypt/live/panel.example.com/privkey.pem
```

Without `--tls-cert`/`--tls-key` the installer generates a self-signed
certificate under `/etc/headscale-panel/tls` for `--hostname` (default: the
host's FQDN). Other options: `--listen ADDR` (default `:8443`),
`--headscale-bin PATH` (default `headscale`), `--headscale-config PATH` (default
`/etc/headscale/config.yaml`), `--dns-records PATH` (host path of the extra
records file), `--binary PATH`, `--no-systemd`.

What the installer does:

1. Creates the `headscale-panel` system user and a 0700 state directory at
   `/var/lib/headscale-panel`.
2. Installs the binary to `/usr/local/bin/headscale-panel`.
3. Adds the service user to the group of the headscale config and socket, then
   checks that the config is readable and `headscale users list -o json` works
   as that user. If either fails it stops and prints the exact command to fix
   the permission or socket setting.
4. Writes `/etc/headscale-panel/panel.env` (0640 root:headscale-panel) with a
   generated hidden path, then writes and starts the systemd unit.
5. Prints the URL and, when found in the journal, the one-time setup link.

Update in one command on the host:

```sh
sudo ./update.sh --pull        # git pull --ff-only, build, reinstall, restart
sudo ./update.sh --binary PATH # install a prebuilt binary instead of building
```

`update.sh` requires an existing install, keeps the hidden path, TLS files, DNS
records path and admin account, replaces the binary, unit and environment file,
and restarts the service (a plain re-run of `install.sh` does the same). It
also takes `--prefix DIR` and `--no-systemd` for test installs. Running
`install.sh` again is supported for initial setup or recovery.
`systemctl reload headscale-panel` sends `SIGHUP` and reloads the certificate.

For a local test without root, `./install.sh --prefix DIR` puts the binary,
config, self-signed certificate, state and unit under `DIR`, skips user
creation and systemd, and prints a foreground `set -a; . panel.env; …` command.
`./uninstall.sh --prefix DIR` removes it.

The systemd unit runs with `NoNewPrivileges`, an empty capability set,
`ProtectSystem=strict`, `ProtectHome`, `PrivateTmp`, `PrivateDevices`,
`RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX`, `RestrictNamespaces`,
`LockPersonality`, `MemoryDenyWriteExecute` and `ReadWritePaths` limited to the
state directory.

## First start and login

On a fresh state directory the service logs a one-time link:

```
https://<host>:8443/<hidden-path>/setup?token=<token>
```

The token lives in memory for an hour and dies on restart; the link works once.
The setup page asks for an admin user name and a password of at least 12
characters. Only the argon2id hash goes to `admin.hash`, the name to
`admin.user`. The login page is under `<hidden-path>/login`; a session cookie is
valid for 12 hours. Changing the password in Settings rotates the session key,
ends every session and returns to the login page.

Forgetting the password: remove `admin.hash` in `/var/lib/headscale-panel` and
restart the service; a new setup link appears in the journal.

## Pages

### Overview

Four figures — machines (online/total), users, active auth keys, headscale
version with the panel version — and a table of machines that are expired or
expire within seven days.

### Machines

Table of every node with name, user, addresses, online state, last seen, expiry
and tags. **Add machine** opens a dialog that takes the login URL printed by
`tailscale up` (or the bare `hskey-authreq-…` key) and an owner user, then runs
`headscale auth register`; the URL's `/register/<key>` segment is extracted
before the CLI call. Filter box, sortable columns, a detail dialog on row click,
and a row menu with: Details, Rename, Log out now, Set expiry, Disable expiry,
Edit tags, Approved routes, Delete. Confirmation dialogs cover log out and
delete. Approved routes are edited as checkboxes over the machine's available
and already approved routes.

### Users

Headscale users with machine counts; add a user (optional display name and
email), rename a user, and delete a user (with its pre-auth keys) after
confirmation.

### Access control

Reads the policy with `headscale policy get`. Saving runs `headscale policy
check -f` and then `headscale policy set -f`; both succeed only when headscale
uses `policy.mode: database`. In file mode the page shows a notice and the
server's error instead of the editor; a fresh database-mode server whose
`policy get` reports `acl policy not found` opens as an empty policy.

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
shows headscale's message above the tabs.

### DNS

Reads headscale's `dns` section from the config file (`HP_HEADSCALE_CONFIG`, or
`/etc/headscale/config.yaml` when unset) and shows it read-only: MagicDNS, base
domain, override local DNS, global and split nameservers, search domains. The
panel never writes `config.yaml`.

Extra records live in the JSON file named by `dns.extra_records_path` (override
with `HP_DNS_RECORDS_PATH` when headscale runs in a container on the same host).
Headscale watches that file, so a save applies without restarting headscale.
The page lists the records and adds/edits/deletes A and AAAA entries when the
file exists and is writable by the service user; otherwise it shows the reason
and a read-only table, plus the inline `dns.extra_records` from the config.
Names must be DNS labels, values must match the family, duplicate name+type
pairs are rejected. The installer prints the `chgrp`/`chmod 0660` command when
the records file is not writable by `headscale-panel`, and `--dns-records PATH`
sets the host path explicitly.

### Auth keys

Lists pre-auth keys with the masked key value headscale returns. The row menu
expires or deletes a key. Create key asks for user, expiration, reusable,
ephemeral and optional tags; the full key is shown once in a dialog with a copy
button and is never written to the journal.

### Settings

Admin username change (confirmed with the current password), admin password
change, TLS certificate details (subject, issuer, names, expiry with a days-left
badge, self-signed flag) with a **Reload certificate** button, and the panel
facts: admin user, hidden path with a copy button, panel and headscale versions,
and the connection state (`Local headscale CLI` or the CLI error). Changing the
username or password signs every session out.

## Configuration

All settings are environment variables read from
`/etc/headscale-panel/panel.env`.

| Variable | Default | Meaning |
| --- | --- | --- |
| `HP_LISTEN` | `:8443` | TLS listen address |
| `HP_TLS_CERT` | required | PEM certificate (full chain) |
| `HP_TLS_KEY` | required | PEM private key |
| `HP_PATH` | required | Hidden path prefix: `/` plus 16–128 URL-safe characters, no trailing slash and no nested segments |
| `HP_STATE_DIR` | `/var/lib/headscale-panel` | Directory for `admin.hash` and `admin.user`, and temporary policy files |
| `HP_HEADSCALE_BIN` | `headscale` | headscale CLI binary |
| `HP_HEADSCALE_CONFIG` | empty | Passed as `--config` when set; empty lets headscale search its default paths. The DNS page reads this file, or `/etc/headscale/config.yaml` when it exists |
| `HP_DNS_RECORDS_PATH` | empty | Host path of headscale's `dns.extra_records_path` file when it differs from the path in the config (for example, headscale in a container) |
| `HP_HEADSCALE_TIMEOUT` | `15s` | Per-command timeout |

The process refuses to start when `HP_PATH` is missing or weak, when TLS files
are unset, or when the certificate pair cannot be loaded.

## TLS

The panel terminates TLS itself: it loads `HP_TLS_CERT` and `HP_TLS_KEY` at
startup, serves TLS 1.2+ over HTTP/1.1, and has no plain-HTTP listener. `SIGHUP`
reloads both files; if the new pair fails to load the old certificate stays in
service and an error is logged. No port 80 redirect is served, so `/` reveals
nothing on either scheme. A self-signed installer certificate produces browser
warnings until replaced.

## Hidden path

Every route — panel, assets, login, setup, logout and API — sits under
`HP_PATH`. Any other path, including `/`, `/favicon.ico` and `/robots.txt`,
answers `404` with an empty body, no `Server` header and no redirect. Cookies
use `Path=<HP_PATH>` so they are not sent to other paths. Responses carry a
CSP with a per-process nonce (`default-src 'none'`, self plus nonce for scripts
and styles, no framing), `X-Content-Type-Options`, `Referrer-Policy:
no-referrer`, `X-Frame-Options`, `Permissions-Policy` and HSTS.

Changing `HP_PATH` invalidates existing bookmarks and cookies; edit `panel.env`
and restart. The installer preserves the existing path on reinstall.

## Headscale permissions

The service user needs exactly what the CLI needs:

- **Config read access.** `headscale` reads its `config.yaml` on every CLI run.
  The installer adds the service user to the group owning the file and checks
  that the user can read it; fix with `chgrp <group> config.yaml && chmod 0640
  config.yaml` when needed.
- **Socket access.** The CLI talks to headscale over `unix_socket` (from the
  config, default `/var/run/headscale/headscale.sock`). Headscale must create
  the socket with group read/write access, for example
  `unix_socket_permission: "0770"`. The socket inherits the group of the
  directory or the headscale process; the installer adds the service user to the
  group it finds on the socket or the config and verifies with `users list`.

The installer never edits headscale's configuration and never restarts
headscale.

## API

JSON under `<HP_PATH>/api/`; session cookie required, writes need `X-CSRF-Token`
matching the `hp_csrf` cookie. Errors are `{"error": "..."}`.

| Method and path | Body / result |
| --- | --- |
| `GET /meta` | panel version, admin user, headscale version or error |
| `GET /nodes` | `{"nodes": [...]}` with epoch-second timestamps and display name |
| `POST /nodes/register` | `{"key": "login URL or hskey-authreq key", "user": "..."}` |
| `POST /nodes/:id/rename` | `{"name": "..."}` |
| `POST /nodes/:id/expire` | `{"mode": "now" \| "disable"}` or `{"mode": "at", "at": RFC3339}` |
| `POST /nodes/:id/tags` | `{"tags": ["tag:..."]}` (at least one) |
| `POST /nodes/:id/routes` | `{"routes": ["10.0.0.0/8"]}` replaces approved routes |
| `DELETE /nodes/:id` | deletes the node |
| `GET /users` | `{"users": [...]}` |
| `POST /users` | `{"name": "...", "display_name"?: "...", "email"?: "..."}` |
| `POST /users/:id/rename` | `{"name": "..."}` |
| `DELETE /users/:id` | destroys the user |
| `GET /keys` | `{"keys": [...]}` with masked keys |
| `POST /keys` | user_id, expiration, reusable, ephemeral, tags → `{"key": "full value"}` |
| `POST /keys/:id/expire`, `DELETE /keys/:id` | expire or delete a key |
| `GET /policy` | `{"available": bool, "text": HuJSON, "error"?: "..."}` |
| `PUT /policy` | `{"text": HuJSON}` runs check then set |
| `GET /dns` | DNS settings, inline records, records file path, records, `editable`, error fields |
| `PUT /dns/records` | `{"records": [{"name", "type", "value"}]}` rewrites the records file |
| `POST /settings/password` | `{"current": "...", "new": "..."}` |
| `POST /settings/username` | `{"current_password": "...", "name": "..."}` |
| `POST /settings/tls/reload` | reloads the configured certificate and key |

Request values are validated (identifiers, names, tags, CIDR routes, RFC3339
timestamps, durations) before any headscale command runs, and no value reaches
a shell.

## State and data

`/var/lib/headscale-panel` (0700, owned by the service user) holds:

- `admin.hash` — argon2id PHC string of the admin password (0600).
- `admin.user` — the admin login name (0600).
- short-lived `policy-*.hujson` files while saving a policy.

There is no database and no audit log. headscale keeps its own users, nodes,
keys and policy.

## Tests

```sh
go test ./...                                    # unit and HTTP tests, fake headscale
go vet ./...
go build ./...
bash -n install.sh update.sh uninstall.sh
shellcheck install.sh update.sh uninstall.sh
(cd e2e && go test -v ./...)                     # headless Chrome, desktop + 390px phone
```

The `e2e` module builds the panel, starts it with a generated certificate and a
stateful fake headscale, and drives Chrome through setup, login, every page and
its dialogs at 1500×950 and 390×844: sidebar navigation and mobile drawer,
machine rename/tags/routes/registration/delete, user create/rename/delete, ACL
rule and group editing with preview/save, DNS record add and rejected invalid
value, auth-key create/delete, certificate reload, dialog fit and no
horizontal page overflow on any page, with browser console errors failing the
test. Theme display is checked separately on the login page (CSP enabled),
desktop and mobile for both light and dark: computed body, card, field,
dialog, menu, active-nav and tonal-button colours, text contrast ratios, light
fields vs card separation, dark cancel vs dialog separation, neutral badges,
localStorage persistence, and login following either the system preference or
the stored panel theme. It needs Go, Chrome (`channel: chrome`), Python 3 for
the fake CLI and the Playwright driver; no Docker and no headscale binary.

The HTTP tests build the Fiber app with a fake `headscale` shell script and
cover: empty 404 outside the hidden path, setup token and login flow, cookie
scope and flags, session expiry, password-change invalidation, CSRF refusal,
validation rejection (including display name, email and user rename), argv
construction, `users create`/`users rename` flags, policy check-before-set, an
empty database policy reported as `acl policy not found`, DNS status/save
validation/read-only handling, machine registration URL/key normalisation and
argv, username change, TLS reload and meta fields, error extraction and
timeouts. A local end-to-end run against a real headscale v0.29.7 container
(dedicated user, socket 0770, config 0640, `policy.mode: database`, shared
extra-records file) covered setup, login, users with display name/email and
rename, structured ACL edits (add rule, appended port, add group, format,
preview diff, save), DNS settings display and record add/validation with the
shared file updated inside the container, certificate reload showing a new
subject, admin username change, and registering a real `tailscale up` login URL
from the Machines dialog (node joined with "Success."); headless Chrome reviewed
the pages in dark, light and mobile layouts.

## Implementation notes

- `internal/hsc` runs `headscale` with argv only; `--config` is prepended when
  configured. Errors are taken from `Error: ...` or logrus `error="..."` and the
  gRPC prefix `rpc error: code = … desc = ` is removed.
- headscale serialises empty lists as `null`; every list is normalised to `[]`.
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
- The Material 3 layer lives at the end of `internal/web/assets/app.css` as a
  token and component override over the older stylesheet, so the M3 values
  (surface containers, shape, pill controls) are edited in one place.
- `internal/dnsconf` parses headscale's YAML config with `yaml.v3`, reads the
  extra records JSON file, and writes it in place (preserving its mode) so
  headscale's file watcher picks the change up. No record types beyond A and
  AAAA are accepted, matching headscale's config example.
- `meta` carries the hidden path and parsed TLS leaf details; the reload
  endpoint runs the same `load` as `SIGHUP` and keeps the old certificate on a
  bad pair.
- The front end is plain ES modules and hand-written CSS embedded with
  `go:embed`; there is no build step. Assets are content-hashed in their URLs
  and served immutable. The page dictionary is merged from
  `internal/web/i18n/{en,zh-Hans,zh-Hant}.json` at startup and embedded in the
  document as data.

## Removal

`sudo ./uninstall.sh` stops and disables the service, removes
`/usr/local/bin/headscale-panel`, the unit, `/etc/headscale-panel` (including
generated TLS files) and `/var/lib/headscale-panel` (the admin hash), then
deletes the `headscale-panel` system user. `--keep-state` keeps the state
directory. `--prefix DIR` removes a test install under `DIR`.

What is left behind: headscale, its configuration, database and keys, and the
headscale group membership entries for other users are untouched. The
`headscale-panel` user's membership of the headscale group disappears with the
user.

