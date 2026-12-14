# End-to-end UI tests

Headless Chrome through the Playwright Go driver, against the real panel binary
with a generated certificate, a temp state directory and a stateful fake
headscale CLI (`fake_headscale.py`). Nothing needs root, Docker, headscale or a
network connection.

```sh
cd e2e
go test -v ./...
```

Requirements: Go 1.26, Chrome installed (`channel: chrome`), Python 3 for the
fake CLI, and the Playwright browser driver (cached on first run, or preinstalled
in `~/.cache/ms-playwright`; browsers are not downloaded because Chrome is used).

Two viewports are covered in one ordered run that shares one backend:

- **Desktop 1500×950** — first-run setup and login, hidden-path flow, sidebar
  navigation and `aria-current`, dark/light theme computed background colours,
  Overview, Machines (filter, detail, rename, tags, approved routes, add by
  registration URL, delete), Users (create with display name/email, rename,
  delete), Access control (add rule, ports appended, diff preview, save, add
  group, edit file, format), DNS (settings, add record, invalid value rejected,
  records file written), Auth keys (create shows full key once, delete),
  Settings (TLS certificate reload, hidden path).
- **Mobile 390×844** — closed drawer off screen, hamburger opens the drawer via
  `body[data-nav=open]`, navigation closes it, theme toggle, dialogs fit the
  viewport, and every page has no horizontal overflow (`scrollWidth <=
  innerWidth + 1`).
- **Theme display** — light and dark computed colours and text contrast on
  desktop and mobile: body/card/field/dialog/menu/active-nav/tonal-button
  surfaces, light fields never share the card colour, dark cancel buttons
  differ from the dialog, neutral badges stay visible, the toggle persists in
  `localStorage`, and the login page follows `prefers-color-scheme` or the
  stored panel theme (those contexts keep CSP enabled to prove the nonce'd boot
  script works).

The fake writes every CLI argv to `cli.log` (inside the test temp dir) so tests
assert real flags, e.g. `auth register --user alice --auth-id …`. Unexpected
browser console errors and page errors fail the test; the deliberate 400 from
the invalid DNS record is cleared after its error hint is asserted.
