package e2e

import (
	"os"
	"strings"
	"testing"
	"time"
)

func waitPolicyContains(t *testing.T, needle string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		policy, _ := loadState(t)["policy"].(string)
		if strings.Contains(policy, needle) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("fake policy never contained %q: %v", needle, loadState(t)["policy"])
}

func TestDesktopUsersAndACL(t *testing.T) {
	app := newAppPage(t, 1500, 950)
	app.login()

	app.clickText(".sidebar a.nav-item", "Users")
	app.waitText("Headscale users and the machines they own.")
	app.expectText("Alice Example")

	app.click("#main .page-head .btn.filled")
	app.waitSelector(".dialog")
	inputs := app.page.Locator(".dialog input")
	check(t, inputs.Nth(0).Fill("carol"))
	check(t, inputs.Nth(1).Fill("Carol C"))
	check(t, inputs.Nth(2).Fill("carol@example.com"))
	app.submitDialog()
	app.waitText("carol")

	app.rowMenu("carol", "Rename user")
	app.waitSelector(".dialog")
	app.fill(".dialog input", "carol2")
	app.submitDialog()
	app.waitText("carol2")

	app.rowMenu("carol2", "Delete user")
	app.waitSelector(".dialog")
	app.click(".dialog .btn.filled")
	app.waitHidden(".dialog")
	app.waitFn("!document.body.innerText.includes('carol2')")

	// Access control: add rule with appended port, preview, save.
	app.clickText(".sidebar a.nav-item", "Access control")
	app.waitText("Access rules")
	app.clickText(".section-head button", "Add rule")
	app.waitSelector(".dialog")
	inputs = app.page.Locator(".dialog input")
	check(t, inputs.Nth(1).Fill("*"))
	check(t, inputs.Nth(2).Fill("tag:web"))
	app.submitDialog()
	app.waitText("tag:web:*")
	app.clickText(".tabs button", "Preview changes")
	app.waitSelector(".diff")
	if !strings.Contains(app.text(".diff"), "tag:web:*") {
		t.Fatalf("preview diff missing new rule:\n%s", app.text(".diff"))
	}
	app.clickText(".card-head .btn.filled", "Save policy")
	waitPolicyContains(t, `"tag:web:*"`)

	// Tags & groups: add group (bare member gets @) and save.
	app.clickText(".tabs button", "Tags & groups")
	app.clickText(".section-head button", "Add group")
	app.waitSelector(".dialog")
	inputs = app.page.Locator(".dialog input")
	check(t, inputs.Nth(0).Fill("ops"))
	check(t, inputs.Nth(1).Fill("alice"))
	app.submitDialog()
	app.waitText("group:ops")
	app.expectText("alice@")
	app.clickText(".card-head .btn.filled", "Save policy")
	waitPolicyContains(t, "group:ops")

	// Edit file and format.
	app.clickText(".tabs button", "Edit file")
	app.waitSelector("textarea")
	if value := app.inputValue("textarea"); !strings.Contains(value, "group:ops") {
		t.Fatalf("file editor missing saved group:\n%s", value)
	}
	app.clickText(".row-actions button", "Format")
	app.waitText("Formatted")
	app.assertNoOverflow()
	app.noErrors()
}

func TestDesktopDNSKeysAndSettings(t *testing.T) {
	app := newAppPage(t, 1500, 950)
	app.login()

	app.clickText(".sidebar a.nav-item", "DNS")
	app.waitText("Headscale DNS settings")
	app.expectText("example.com")
	app.expectText("100.64.0.3")

	app.clickText(".section-head button", "Add record")
	app.waitSelector(".dialog")
	inputs := app.page.Locator(".dialog input")
	check(t, inputs.Nth(0).Fill("nas.example.com"))
	check(t, inputs.Nth(1).Fill("100.64.0.5"))
	app.submitDialog()
	app.waitText("nas.example.com")
	raw, err := os.ReadFile(recPath)
	check(t, err)
	if !strings.Contains(string(raw), "nas.example.com") {
		t.Fatalf("records file not updated: %s", raw)
	}

	app.clickText(".section-head button", "Add record")
	app.waitSelector(".dialog")
	inputs = app.page.Locator(".dialog input")
	check(t, inputs.Nth(0).Fill("bad.example.com"))
	check(t, inputs.Nth(1).Fill("not-an-ip"))
	app.click(".dialog .btn.filled")
	app.waitSelector(".dialog .hint.error")
	if msg := app.text(".dialog .hint.error"); !strings.Contains(msg, "not an IPv4") {
		t.Fatalf("dns error = %q", msg)
	}
	app.clickText(".dialog .btn.tonal", "Cancel")
	app.waitHidden(".dialog")
	time.Sleep(250 * time.Millisecond)
	app.clearErrors() // the rejected record above is the expected 400

	// Auth keys: create shows the full key once, then delete the row.
	app.clickText(".sidebar a.nav-item", "Auth keys")
	app.waitText("Pre-auth keys let a machine join without interactive login.")
	app.expectText("***")
	app.click("#main .page-head .btn.filled")
	app.waitSelector(".dialog")
	check(t, app.page.Locator(".dialog input").Nth(0).Fill("24h"))
	app.click(".dialog .btn.filled")
	app.waitText("Pre-auth key created")
	if !strings.Contains(app.text(".dialog"), "hskey-auth-e2e-secret-2") {
		t.Fatalf("key dialog = %q", app.text(".dialog"))
	}
	app.clickText(".dialog button", "Done")
	app.waitHidden(".dialog")
	app.waitText("2 of 2")
	app.rowMenu("hskey-auth-e2e-sec", "Delete")
	app.waitSelector(".dialog")
	app.click(".dialog .btn.filled")
	app.waitHidden(".dialog")
	app.waitFn("!document.body.innerText.includes('hskey-auth-e2e-sec')")

	// Settings: TLS details, hidden path, certificate reload.
	app.clickText(".sidebar a.nav-item", "Settings")
	app.waitText("The panel's own account and connection.")
	app.expectText("CN=e2e-panel")
	app.expectText(secretPath)
	app.expectText("Local headscale CLI")
	app.clickText(".card-head button", "Reload certificate")
	app.waitText("Certificate reloaded.")
	app.assertNoOverflow()
	app.noErrors()
}
