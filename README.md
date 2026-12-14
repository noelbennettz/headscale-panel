# headscale-panel — a small web panel for a host-installed headscale

`headscale-panel` is one Go binary that serves a web UI for a headscale server
on the same host. The page is compiled into the binary, TLS is terminated by the
panel itself, and nothing answers at `/`: the whole application lives under one
hidden path prefix.

> This tree documents `main`. No tagged release exists yet.

[![Go](https://img.shields.io/badge/Go-go.mod-00ADD8?logo=go&logoColor=white)](go.mod)
[![License](https://img.shields.io/badge/license-AGPL--3.0-blue)](LICENSE)

The panel runs as an unprivileged service user and calls the local `headscale`
CLI over its Unix socket. It keeps no database: the only state is the admin
password's argon2id hash and the login name, both in a root-only state
directory. Its layout follows headplane (Overview, Machines with dialog-based
registration, Users, Access control with structured rules/groups editing and a
diff preview, DNS settings and extra records, Auth keys, Settings). The look
follows Material 3 (Android 14): 20px cards, 28px dialogs, pill buttons and
filled fields, in dark and light themes. The palette is black-and-white like
Tailscale's site: black surfaces with a white primary in dark mode, white
surfaces with a black primary in light mode, applied as a layer over the
stylesheet that came from `amneziawg-ui`.
The interface speaks English, Simplified Chinese and Traditional Chinese.

## Requirements

- Linux with systemd, a running headscale (the versions pinned in CI are up to
  date; the JSON the panel parses is the one from headscale v0.29).
- `headscale` on the same host and a Unix socket the service user's group can
  use: `unix_socket_permission: "0770"` in headscale's `config.yaml`, and the
  config file group-readable (for example `root:headscale 0640`).
- Root for the host install; `openssl` (to generate a self-signed certificate
  when none is given); Go 1.26 to build, or a prebuilt binary via `--binary`.
- A certificate and key for a real deployment. Without `--tls-cert`/`--tls-key`
  the installer generates a self-signed one, which browsers warn about.

## Quick start

```sh
git clone https://github.com/noelbennettz/headscale-panel.git
cd headscale-panel
sudo ./install.sh --hostname panel.example.com --tls-cert /etc/letsencrypt/live/panel.example.com/fullchain.pem --tls-key /etc/letsencrypt/live/panel.example.com/privkey.pem
```

The installer creates the `headscale-panel` service user, adds it to the group
that owns headscale's config and socket, checks that the CLI works as that user,
writes `/etc/headscale-panel/panel.env` and the systemd unit, starts the service
and prints the URL and the one-time setup link.

Check it came up:

- `systemctl status headscale-panel` shows `active (running)`.
- `journalctl -u headscale-panel -n 20` prints the hidden path and the one-time
  setup link (`https://<host>:8443/<32-hex>/setup?token=…`).
- `curl -sk -o /dev/null -w '%{http_code}\n' https://<host>:8443/` answers `404`
  with an empty body; `curl -sk https://<host>:8443/<hidden-path>/` redirects to
  the setup page until a password exists and to the login page afterwards.
- Open the setup link within an hour, choose the admin name and a password of at
  least 12 characters, sign in, and the Overview page shows the headscale version
  and the machine count.

Update in one step with `sudo ./update.sh --pull`: it builds the checkout,
replaces the binary, unit and environment file, keeps the hidden path, TLS
files and admin account, and restarts the service. Remove it with
`sudo ./uninstall.sh` — see [DOCS.md](DOCS.md#removal).

For a local test without root, `./install.sh --prefix DIR` installs everything
under `DIR` and prints the command to run the binary in the foreground.

## Documentation

| Document | Contents |
| --- | --- |
| [DOCS.md](DOCS.md) | Pages and operations, configuration reference, TLS, hidden path, headscale permissions, API, state, tests, removal |
| [SECURITY.md](SECURITY.md) | Security model and limits: what the service user can do, the hidden path, reporting a problem |
| [install.sh](install.sh) | Host installer: service user, config, TLS, systemd unit, setup link |
| [update.sh](update.sh) | One-step update: build or `--pull`, install, restart, keep settings |
| [uninstall.sh](uninstall.sh) | Removes the service and its files; never touches headscale |
| [e2e/](e2e/) | Desktop and mobile Playwright UI tests with a stateful fake headscale |

## Security

The panel acts with everything headscale's CLI can do: delete nodes, destroy
users, mint pre-auth keys. Run it only on the headscale host, keep the hidden
path secret, and treat the admin password as the tailnet's admin password. The
hidden path hides the panel from scanners; it is not authentication.

## Licence

AGPL-3.0 — see [LICENSE](LICENSE). The base stylesheet and parts of the embedded
front end come from `noelbennettz/amneziawg-ui` (AGPL-3.0), with a Material 3
visual layer on top; the page structure follows `tale/headplane` (MIT).
`headscale` is BSD-3-Clause and is not bundled.
