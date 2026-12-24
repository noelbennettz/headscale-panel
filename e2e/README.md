# Browser tests

End-to-end tests that drive the real panel in Chrome through
[playwright-go](https://github.com/mxschmitt/playwright-go) against the real
binary, a generated certificate, a temp state directory and a stateful Python
fake Headscale CLI (`fake_headscale.py`). Nothing needs root, Docker, a network
connection or a Headscale binary.

The panel is an ordinary document, so a test says what it means: a selector, a
click, an expectation. Nothing in here carries a coordinate. A card that grows a
row cannot silently send a click somewhere else, and a table that reorders
itself cannot make an assertion pass by accident.

## Layout

This directory is its own Go module, so playwright-go stays out of the root
`go.mod`.

- `main_test.go` — `TestMain` builds the panel, generates a certificate, starts
  it with a fresh temp state directory and fake Headscale, and launches Chrome
  once. Every test gets a fresh browser context at its viewport.
- `fixtures_test.go` — initial fake state (users, one node, one key, policy,
  DNS config and extra records), the certificate helper and token extraction.
- `helpers_test.go` — login, navigation, text/selector waits, CSS property,
  contrast and theme helpers. Browser console errors and page errors fail the
  test; the deliberate 400 from the invalid DNS record is cleared after its
  error hint is asserted.
- `fake_headscale.py` — stateful fake CLI covering nodes, users, pre-auth keys,
  auth registration, policy and version. Every argv is appended to `cli.log` in
  the test temp directory so tests assert real flags.
- `desktop1_test.go` — first-run setup and login, hidden-path flow, brand and
  document title, sidebar navigation and `aria-current`, theme computed
  backgrounds, Machines (filter, detail, rename, tags, approved routes, add by
  registration URL, delete).
- `desktop2_test.go` — Users (create with display name/email, rename, delete),
  Access control (add rule, appended port, preview diff, save, add group, edit
  file, format), DNS (settings, add record, invalid value rejected, file
  written), Auth keys (full key once, delete), Settings (certificate reload,
  hidden path).
- `desktop3_test.go` — Panel users (create viewer and zone-scoped operator,
  built-in row read-only), sign in as the viewer to check read-only pages,
  absent write controls and the No access page, sign in as the operator to
  check hidden global pages, zone-filtered Users list and owner selects, then
  delete both accounts.
- `desktop4_ai_test.go` — AI access (endpoint card, create a token with
  selected permissions, one-time token dialog), Bearer REST `/api/overview`,
  `/api/call` and `/mcp` calls with the token, disallowed MCP tool refusal,
  dry-run preview leaving the node unchanged, the global switch (off returns
  403 for REST and MCP, on restores access), recent-activity card, then revoke
  and confirm the token returns 401.
- `mobile_test.go` — 390×844: closed drawer off screen, hamburger opens the
  drawer via `body[data-nav=open]`, navigation closes it, theme toggle, dialogs
  fit the viewport, and every page has no horizontal overflow.
- `theme_desktop_test.go`, `theme_login_test.go`, `theme_mobile_test.go` — light
  and dark display checks: body/card/field/dialog/menu/active-nav/tonal-button
  colours and contrast, light fields separated from cards, dark cancel buttons
  separated from dialogs, neutral badges, no sidebar logo or favicon,
  localStorage persistence, and the split login page (abstract orbit mark
  left of the sign-in card, no icon inside the card) following
  `prefers-color-scheme` or the stored panel theme with CSP enabled (proving the nonce'd theme boot script works).

## Authentication

The login page sits at `<hidden-path>/login`, server-rendered plain HTML. The
helper fills `#username` and `#password` and presses the submit button. The
first test performs setup from the one-time URL printed into the captured
process log; later tests log in with the same admin account, and the Panel-users
test signs in with the viewer and operator accounts it created. Tests share one
backend and run in file order, one at a time, never in parallel.

## Running

```sh
cd e2e
go test -v ./...
```

Requirements: Go 1.26, Chrome installed (`channel: chrome`), Python 3 for the
fake CLI, and the Playwright driver (cached on first run in
`~/.cache/ms-playwright-go`; browsers are not downloaded because Chrome is
used). Each run starts with a fresh temp directory and state, so it does not
touch a running Headscale or panel. No Node.js is needed.
