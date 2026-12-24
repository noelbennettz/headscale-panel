# Headscale Panel security policy and limitations

`headscale-panel` is a web front end for the local `headscale` CLI. It runs as a
dedicated, unprivileged service user next to headscale, terminates TLS itself,
and answers only under one hidden path prefix.

## Reporting a problem

Open a **private security advisory** on this repository (Security → Advisories →
"Report a vulnerability"). Please do not open a public issue for anything that
would let someone run commands or read data they should not.

## What the panel can do

Every action goes through `headscale` with separate argv entries (no shell is
involved). As a member of the group that can use headscale's Unix socket and
read its config, the service user can do what the headscale CLI can do: list
and delete nodes, rename and expire them, change tags and routes, create users,
destroy users and mint or revoke pre-auth keys.

- **Panel accounts and roles.** The built-in administrator (`admin.hash`
  argon2id, `admin.user`, files 0600 in a 0700 state directory) always has full
  permissions. Managed accounts live beside it in `accounts.json` (0600) with
  argon2id hashes and one of three roles enforced by the panel's API allow list
  and object checks: administrator (same permissions as the built-in account,
  including Panel users, Settings, access control and DNS), zone operator
  (machines and auth keys only for selected Headscale user IDs; lists are
  filtered and node/key writes re-check the owner's Headscale user) and viewer
  (read endpoints only; own password change allowed). The roles are a panel
  access boundary, not an OS or Headscale RBAC boundary: the service user's
  Unix-socket group still grants the CLI everything.
- **Sessions.** HMAC-signed cookies scoped to the hidden path, `Secure`,
  `HttpOnly`, `SameSite=Strict`, valid for 12 hours. Both the built-in
  administrator and managed accounts use one strict versioned payload,
  `v3|kind|base64url(user)|expiry|nonce|version|account-id` (`kind` is `builtin`
  or `account`), with no legacy parsing path. The HMAC key is derived from the
  built-in hash. Editing, disabling or deleting a managed account bumps or
  removes its version, so old cookies stop working on the next request.
  Changing the built-in password rotates the shared signing key and ends every
  session; changing its username also signs every account out. Passwords
  require 12 to 1024 bytes; oversized login attempts are rejected before
  hashing.
- **First start.** With no stored hash the panel mints a one-time setup token,
  prints it once to the service log, and serves only the setup page for an hour
  until a password is chosen. Restarting prints a new token.
- **CSRF.** API writes need a double-submit token in `X-CSRF-Token`; login and
  setup forms carry it as a hidden field. Requests authenticated with a Bearer
  token skip CSRF because they carry no ambient cookie.
- **AI access tokens.** Administrators create named tokens on **AI access** or
  via `/api/tokens`; the full value (`hsp_<16-hex-id>_<43-char-secret>`) is
  shown once and only its SHA-256 is stored in `tokens.json` (0600). Each token
  carries an explicit permission list, optional zone IDs (empty means all
  Headscale users) and an optional expiry; revocation takes effect on the next
  request. Token requests pass the same route allow list, zone filters and
  owner checks as panel accounts. `/api/me/password` stays session-only. A
  token holding `accounts.manage` can manage accounts, tokens and read the
  audit log, like an administrator; tokens without it cannot. The MCP endpoint
  `<HP_PATH>/mcp` accepts tokens only (no session cookie).
- **Global AI access switch.** The admin-only switch on **AI access**
  (`PUT /api/ai-access`) persists `disabled` in `tokens.json`; while off every
  Bearer request to `/api/*` and `/mcp` returns 403 and tokens are not
  validated. Browser sessions are unaffected so the switch can be turned back
  on; tokens remain stored (and keep their expiry) until revoked. Dry-run
  previews share the real handlers' argument, permission and zone checks, never
  call a mutating CLI command or write the DNS file, and are audited with
  `dry_run: true`.
- **Login throttling.** Five failed attempts from one address lock it out for
  five minutes. Hash verification is constant-time, and an unknown username
  still runs a dummy argon2 verification so response time does not enumerate
  accounts.
- **TLS.** The panel requires a certificate and key and has no plain-HTTP mode.
  It does not open port 80 by default. HTTP reads time out after 30 seconds,
  response writes after 60 seconds and idle keep-alive connections after 60
  seconds. It checks the certificate and key files
  every `HP_TLS_RELOAD_INTERVAL` (default 30s) and swaps in a renewed pair
  without a restart; `SIGHUP` and the Settings reload action apply a change
  immediately. A missing, half-written or mismatched pair keeps the old
  certificate. An external private key must be readable by the
  `headscale-panel` service user; the installer checks this on a host install.

## The hidden path is not authentication

The installer generates a 128-bit path prefix by default; `--path` accepts
16–128 letters, digits, `_` or `-` after `/`, so a shorter custom prefix is
easier to guess than the generated 32-hex one. Requests outside the prefix —
including `/`,
`/favicon.ico` and `/robots.txt` — get a 404 with an empty body, no `Server`
header and no redirect. With `HP_UNKNOWN_PATH=444` the connection is closed
without any response at all (nginx's 444), so nothing confirms an HTTP server on
the path. Either way the port still completes a TLS handshake, and this does not
protect anyone who learns the URL from browser history, a screenshot or a
reverse proxy log. Authentication is still a panel account password (or the
built-in administrator password), or a Bearer token issued on **AI access**.

TLS certificates are public too: the SNI name and Certificate Transparency logs
show that a TLS service exists. Combine the panel with a firewall allowlist or
bind it to the tailnet interface when that matters.

## Secrets and logs

- **Pre-auth keys and registration keys.** `headscale preauthkeys list` returns
  masked keys. A newly created key is shown once in a dialog and returned once
  by the API. A registration URL/key pasted into **Add machine** is forwarded as
  an argv entry to `headscale auth register` and is not logged; the panel does
  not log request or response bodies.
- **headscale config access.** The CLI needs to read headscale's `config.yaml`
  (it contains paths and possibly OIDC secrets). The installer adds the service
  user to the group owning that file; it does not copy or store the file.
- **Audit log.** Every operation run with a token (REST, `/api/call` or MCP)
  appends one JSON line to `audit.log` (0600): time, token ID and name, tool,
  dry-run flag when set, outcome, error message and duration; arguments and
  results are never logged.
  The file rotates once to `audit.log.1` when it would exceed about 5 MiB.
  Session-cookie calls are not logged, and the file is a local plain-text log,
  not a tamper-evident store.
- **Systemd hardening.** The unit runs with `NoNewPrivileges`, an empty
  capability set, `ProtectSystem=strict`, `ProtectHome`, `PrivateTmp`,
  `PrivateDevices`, `ProtectKernelTunables`, `ProtectKernelModules`,
  `ProtectControlGroups`, `RestrictNamespaces`, `LockPersonality`,
  `MemoryDenyWriteExecute`, `RestrictAddressFamilies` limited to IPv4/IPv6/Unix,
  and `ReadWritePaths` limited to the state directory plus the extra-records
  file when one is configured and writable.

## Limits worth knowing

- **Coupled to headscale's CLI and JSON.** The panel parses `-o json` output by
  field name (`given_name`, `approved_routes`, `expiration.seconds`, …). A
  headscale upgrade that renames a field is not detected at runtime; treat a
  new headscale minor as unverified until the integration check is extended.
- **Access control edits need database policy mode.** The panel runs
  `headscale policy check` and `policy set`; both succeed only when Headscale
  uses `policy.mode: database`. When the policy cannot be read the page shows a
  notice and the error instead of the editor; a fresh database-mode server with
  `acl policy not found` opens as an editable empty policy. Structured edits
  regenerate the text and drop comments and trailing commas; the file editor
  preserves what is typed.
- **DNS settings are read-only; extra records are file-based.** The panel reads
  Headscale's `config.yaml` (and shows the DNS section) but never writes it.
  Extra A/AAAA records can only be changed through the file named by
  `dns.extra_records_path`, only when the service user can write that file, and
  only for A/AAAA entries. Headscale applies the change by watching the file.
  The systemd unit adds that file to `ReadWritePaths` when the installer finds
  it writable; otherwise the page is read-only.
- **No SSO, TOTP, recovery codes or browser SSH/machine agent.** Panel accounts
  are local passwords; there is no OIDC/LDAP, per-account TOTP or email invite.
  Zone scope is by Headscale user (namespace), not by tag or individual node,
  and viewer/operator restrictions are enforced only for requests through the
  panel; anyone with the headscale Unix socket or the service user's privileges
  bypasses them. AI tokens are not tied to a panel account, so disabling an
  account does not revoke its tokens; revoke tokens on **AI access** directly.
  Tokens have no rate limit or per-token IP binding, and a stolen token stays
  valid until it expires or is revoked.
- **MCP is stateless tools only.** `<HP_PATH>/mcp` exposes the operation
  registry as tools over POST JSON-RPC 2.0; there is no SSE stream, session ID,
  resources or prompts, and token calls are logged only in `audit.log`.
- **Self-signed certificate by default.** When the installer generates one,
  browsers must accept a warning; supply real certificate paths for a public
  deployment.
