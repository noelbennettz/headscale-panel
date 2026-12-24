# Headscale Panel — a web panel for a host-installed Headscale server

> This tree documents the current `main`. Tagged releases are built by CI and
> published on [GitHub Releases](https://github.com/noelbennettz/headscale-panel/releases).

[![Go](https://img.shields.io/badge/Go-go.mod-00ADD8?logo=go&logoColor=white)](go.mod)
[![License](https://img.shields.io/badge/license-AGPL--3.0-blue)](LICENSE)

**Headscale Panel** (`headscale-panel`) is a web UI for a **Headscale** server on
the same host. It is one Go binary with the page, stylesheet, renderer and three
languages embedded; it terminates TLS itself and nothing answers at `/`: the
whole application lives under one hidden path prefix.

The panel runs as an unprivileged service user and calls the local `headscale`
CLI over its Unix socket with separate argv entries. No shell, Node runtime,
container or database is involved; the persistent state is the built-in admin
password's argon2id hash and login name, the managed accounts file and the AI
access tokens file in a service-owned 0700 state directory. Its pages follow headplane: Overview,
Machines (registration, tags, routes, expiry), Users, Access control (structured
rules and groups, diff preview, HuJSON editor), DNS (settings and extra
records), Auth keys, Settings, My account and Panel users. Panel users adds
three roles beside the always-full built-in administrator: another
administrator with the same permissions, a zone operator limited to machines
and auth keys of selected Headscale users (zones), and a read-only viewer. An
**AI access** page manages Bearer tokens (permissions, zones, expiry) that let
MCP clients and scripts use the same `<hidden-path>/api/*` operations and the
`<hidden-path>/mcp` MCP endpoint without a browser session; token calls are
audited, a global switch revokes all AI access at once, and mutating operations
support dry-run previews. The
look follows Material 3 (Android 14) in a black-and-white, Tailscale-like
palette: dark surfaces with a white primary, light surfaces with a black
primary, 20px cards, 28px dialogs, pill controls and filled fields; the login
page is a split layout with a brand and one abstract orbit mark on the left and
a Pocket ID-like sign-in card on the right whose title starts the card directly,
with no icon above it. The interface speaks English, Simplified Chinese and
Traditional Chinese.

<p align="center">
  <img src="screenshot.png" alt="Headscale Panel: light overview with the Headscale wordmark in the sidebar, four summary cards and a nothing-needs-attention card"/>
</p>

## Requirements

- Linux with systemd and a running Headscale server on the same host. The JSON
  the panel parses is the one from Headscale v0.29 (tested against v0.29.7).
- `headscale` on the same host and a Unix socket the service user's group can
  use: `unix_socket_permission: "0770"` in Headscale's `config.yaml`, with the
  config file group-readable (for example `root:headscale 0640`).
- Root for the host install; `openssl` to generate the hidden path (and a
  self-signed certificate when none is given). By default the installer
  downloads the latest GitHub release binary and verifies its SHA-256 checksum,
  so `curl` or `wget`, `tar`, `gzip` and `sha256sum` are needed until the
  binary is on disk; `--binary PATH` uses a local file instead, and `--build`
  compiles the checkout with Go 1.26. The installer checks dependencies before
  changing anything and prints a ready-to-copy package command when something
  is missing; `--install-deps` can install missing OS packages automatically
  (apt-get, dnf, yum, pacman, zypper, apk). Debian and Ubuntu use the apt-get
  path; the static release binary does not depend on the older Go package in
  their repositories. Headscale itself must already be installed.
- A certificate and key for a real deployment, both readable by the
  `headscale-panel` service user. Without `--tls-cert`/`--tls-key` the installer
  generates a self-signed one, which browsers warn about.

## Quick start

From a checkout of this repository, on the Headscale host:

```sh
git clone https://github.com/noelbennettz/headscale-panel.git
cd headscale-panel
sudo ./install.sh --hostname panel.example.com --check   # optional preflight
sudo ./install.sh --hostname panel.example.com
```

If the preflight names missing OS packages, either run the printed package
command or let the installer do it with `sudo ./install.sh --install-deps
--hostname panel.example.com`. Pin a version with `--version v0.5.0`; `--build`
builds the checkout with Go 1.26 instead of downloading a release. Pass
`--path /0123456789abcdef` (16-128 letters, digits, `_` or `-` after `/`) to choose
the hidden path; otherwise a random 32-hex path is generated and kept across
re-runs and updates. Pass `--unknown-path 444` to close connections outside the
hidden path instead of answering an empty 404.

### From a release (no Go needed)

Tagged releases contain static Linux binaries for `amd64` and `arm64` together
with the install/update/uninstall scripts, documentation and `checksums.txt`:

```sh
# download the tarball for your architecture and checksums.txt from
# https://github.com/noelbennettz/headscale-panel/releases
sha256sum -c checksums.txt
tar -xzf headscale-panel_<version>_linux_amd64.tar.gz
cd headscale-panel_<version>_linux_amd64
sudo ./install.sh --hostname panel.example.com
```

`install.sh` finds the prebuilt `headscale-panel` binary in the extracted
directory and uses it without downloading or building. Run from a clone with no
prebuilt binary, the same command downloads the latest release tarball,
verifies `checksums.txt` and installs that binary. To update a host install,
`sudo ./update.sh` downloads the latest release; `--version TAG` pins one and
`--binary ./headscale-panel` uses the binary from an extracted tarball.

### Install on the host

The installer creates the `headscale-panel` system user and group, adds the user
to the group that owns Headscale's config and socket, checks that the CLI works
as that user, writes `/etc/headscale-panel/panel.env` and the systemd unit,
starts the service and prints the URL and the one-time setup link. For a real
certificate pass it explicitly (the key must be readable by `headscale-panel`):

```sh
sudo ./install.sh --hostname panel.example.com \
  --tls-cert /etc/letsencrypt/live/panel.example.com/fullchain.pem \
  --tls-key  /etc/letsencrypt/live/panel.example.com/privkey.pem
```

Check it came up:

- `systemctl status headscale-panel` shows `active (running)`.
- `journalctl -u headscale-panel -n 20` prints the hidden path and the one-time
  setup link (`https://<host>:8443/<32-hex>/setup?token=…`).
- `curl -sk -o /dev/null -w '%{http_code}\n' https://<host>:8443/` answers `404`
  with an empty body (with `HP_UNKNOWN_PATH=444` the connection is closed
  instead and curl reports an empty reply); `curl -sk
  https://<host>:8443/<hidden-path>/` redirects to the setup page until a
  password exists and to the login page afterwards.
- Open the setup link within an hour, choose the admin name and a password of at
  least 12 characters, sign in, and Overview shows the Headscale version and
  machine count.

Update in one step with `sudo ./update.sh`: it downloads the latest release
binary (or `--build` compiles the checkout, with `--pull` to pull first),
replaces the binary, unit and environment file, keeps the hidden path (unless
`--path /0123456789abcdef` is given), TLS paths/files, Headscale config and
binary path, DNS records path, timeout, TLS reload interval, unknown-path
response mode and admin account, and restarts the service. Remove it with
`sudo ./uninstall.sh` — see
[DOCS.md](DOCS.md#removal).

For a local test without root, `./install.sh --prefix DIR` installs everything
under `DIR` and prints the command to run the binary in the foreground; add
`--build` to compile the checkout instead of downloading the latest release.

### Losing the admin password

The built-in password cannot be recovered. Remove `admin.hash` from
`/var/lib/headscale-panel`, run `sudo systemctl restart headscale-panel`, and
the journal prints a new one-time setup link. Changing the built-in password on
My account or the username in Settings signs every account out; managed
accounts are reset or deleted by an administrator on Panel users.

## Documentation

| Document | Contents |
| --- | --- |
| [DOCS.md](DOCS.md) | Features, architecture, building/running, configuration, TLS, hidden path, permissions, API, state, maintenance and backups, tests, FAQ, removal |
| [SECURITY.md](SECURITY.md) | Security model and limits: service user, hidden path, secrets, hardening, reporting |
| [e2e/README.md](e2e/README.md) | Desktop, mobile and light/dark browser tests with a stateful fake Headscale |
| [install.sh](install.sh) | Host installer: release binary by default, service user, config, TLS, systemd unit, setup link |
| [update.sh](update.sh) | One-step update: latest release by default, `--build`/`--pull`, install, restart, keep settings |
| [uninstall.sh](uninstall.sh) | Removes the service and its files; never touches Headscale |

## Security

The panel acts with everything Headscale's CLI can do: delete nodes, destroy
users, mint pre-auth keys. Run it only on the Headscale host, keep the hidden
path secret, and treat every administrator password as the tailnet's admin
password. The hidden path hides the panel from scanners; it is not
authentication. Viewer and zone-operator limits are enforced by the panel API,
not by Headscale itself.

## Licence

**[AGPL-3.0](LICENSE)** — running a modified panel as a network service gives
its users the right to the source of that version.

### Origins

The base stylesheet and parts of the embedded front end come from
`noelbennettz/amneziawg-ui` (AGPL-3.0), with a Material 3 black-and-white layer
on top; the page layout follows `tale/headplane` (MIT). `headscale` is
BSD-3-Clause and is not bundled.
