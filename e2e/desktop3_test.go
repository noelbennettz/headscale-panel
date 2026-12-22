package e2e

import (
	"strings"
	"testing"

	"github.com/mxschmitt/playwright-go"
)

func (a *appPage) navLabels() []string {
	a.t.Helper()
	raw, err := a.page.Locator(".sidebar a.nav-item").AllInnerTexts()
	check(a.t, err)
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		out = append(out, strings.TrimSpace(strings.Split(item, "\n")[0]))
	}
	return out
}

func hasLabel(labels []string, want string) bool {
	for _, label := range labels {
		if label == want {
			return true
		}
	}
	return false
}

func TestDesktopPanelUsersAndRoleLimits(t *testing.T) {
	admin := newAppPage(t, 1500, 950)
	admin.login()

	// Create a viewer and an operator scoped to alice through the panel UI.
	admin.clickText(".sidebar a.nav-item", "Panel users")
	admin.waitText("Accounts that can sign in to this panel.")
	admin.expectText("Built-in administrator")

	admin.click("#main .page-head .btn.filled")
	admin.waitSelector(".dialog")
	admin.fill(".dialog input[type=text]", "viewer-e2e")
	admin.fill(".dialog input[type=password]", "viewer-password-123")
	admin.click(".dialog .btn.filled")
	admin.waitHidden(".dialog")
	admin.waitText("viewer-e2e")

	admin.click("#main .page-head .btn.filled")
	admin.waitSelector(".dialog")
	admin.fill(".dialog input[type=text]", "op-e2e")
	admin.fill(".dialog input[type=password]", "operator-pass-123")
	admin.eval("(() => { const s = document.querySelector('#account-role'); s.value = 'operator'; s.dispatchEvent(new Event('change', { bubbles: true })); })()")
	admin.waitSelector(".dialog .check-grid")
	aliceBox := admin.page.Locator(".dialog .check-grid label.switch", playwright.PageLocatorOptions{HasText: "alice"}).Locator("input")
	check(t, aliceBox.Check())
	admin.click(".dialog .btn.filled")
	admin.waitHidden(".dialog")
	admin.waitText("op-e2e")
	admin.assertNoOverflow()
	admin.noErrors()

	// Viewer: every page is reachable, but no write controls are drawn.
	viewer := newAppPage(t, 1500, 950)
	viewer.loginAs("viewer-e2e", "viewer-password-123")
	viewer.waitText("Overview")
	labels := viewer.navLabels()
	if hasLabel(labels, "Panel users") {
		t.Fatalf("viewer sidebar shows Panel users: %v", labels)
	}
	if !hasLabel(labels, "Access control") || !hasLabel(labels, "DNS") || !hasLabel(labels, "Settings") || !hasLabel(labels, "My account") {
		t.Fatalf("viewer sidebar missing read-only pages: %v", labels)
	}

	viewer.clickText(".sidebar a.nav-item", "Machines")
	viewer.waitText("Every machine registered with headscale.")
	if n, _ := viewer.eval("document.querySelectorAll('#main .page-head .btn.filled').length").(float64); n != 0 {
		t.Fatalf("viewer sees Add machine button (%v)", n)
	}
	viewer.click("#main tbody tr")
	viewer.waitSelector(".dialog")
	viewer.expectText("Machine")
	viewer.clickText(".dialog button", "Close")
	viewer.waitHidden(".dialog")

	viewer.clickText(".sidebar a.nav-item", "Users")
	viewer.waitText("Headscale users and the machines they own.")
	if n, _ := viewer.eval("document.querySelectorAll('#main .page-head .btn.filled, #main td.actions button').length").(float64); n != 0 {
		t.Fatalf("viewer sees headscale-user write controls (%v)", n)
	}

	viewer.clickText(".sidebar a.nav-item", "Access control")
	viewer.waitText("Access rules")
	viewer.expectText("Read-only: your role can view the policy")
	if n, _ := viewer.eval("document.querySelectorAll('#main .section-head button, #main .card-head .btn.filled, #main td.actions button').length").(float64); n != 0 {
		t.Fatalf("viewer sees ACL write controls (%v)", n)
	}
	viewer.clickText(".tabs button", "Edit file")
	viewer.waitSelector("textarea")
	if readonly, _ := viewer.eval("document.querySelector('textarea').readOnly").(bool); !readonly {
		t.Fatal("viewer policy editor is editable")
	}

	viewer.clickText(".sidebar a.nav-item", "DNS")
	viewer.waitText("Headscale DNS settings")
	viewer.expectText("Read-only: your role can view DNS settings")
	if n, _ := viewer.eval("document.querySelectorAll('#main .section-head button, #main td.actions button').length").(float64); n != 0 {
		t.Fatalf("viewer sees DNS write controls (%v)", n)
	}

	viewer.clickText(".sidebar a.nav-item", "Auth keys")
	viewer.waitText("Pre-auth keys let a machine join without interactive login.")
	if n, _ := viewer.eval("document.querySelectorAll('#main .page-head .btn.filled, #main td.actions button').length").(float64); n != 0 {
		t.Fatalf("viewer sees auth-key write controls (%v)", n)
	}

	viewer.clickText(".sidebar a.nav-item", "Settings")
	viewer.waitText("The panel's own account and connection.")
	viewer.expectText("CN=e2e-panel")
	if n, _ := viewer.eval("document.querySelectorAll('#main .card-head button, #main input').length").(float64); n != 0 {
		t.Fatalf("viewer sees settings write controls (%v)", n)
	}

	viewer.clickText(".sidebar a.nav-item", "My account")
	viewer.waitText("Your sign-in name, role and password.")
	viewer.expectText("Viewer")
	viewer.expectText("All zones")

	viewer.visit("/panel-users")
	viewer.waitText("No access")
	viewer.assertNoOverflow()
	viewer.noErrors()

	// Operator: only scoped pages and users; write controls stay available.
	operator := newAppPage(t, 1500, 950)
	operator.loginAs("op-e2e", "operator-pass-123")
	operator.waitText("Overview")
	labels = operator.navLabels()
	for _, hidden := range []string{"Access control", "DNS", "Settings", "Panel users"} {
		if hasLabel(labels, hidden) {
			t.Fatalf("operator sidebar shows %s: %v", hidden, labels)
		}
	}
	for _, shown := range []string{"Overview", "Machines", "Users", "Auth keys", "My account"} {
		if !hasLabel(labels, shown) {
			t.Fatalf("operator sidebar missing %s: %v", shown, labels)
		}
	}

	operator.clickText(".sidebar a.nav-item", "Users")
	operator.waitText("Headscale users and the machines they own.")
	operator.expectText("alice")
	if got := operator.bodyText(); strings.Contains(got, "bob") {
		t.Fatalf("operator sees bob outside its zone:\n%s", got)
	}
	if n, _ := operator.eval("document.querySelectorAll('#main .page-head .btn.filled, #main td.actions button').length").(float64); n != 0 {
		t.Fatalf("operator sees headscale-user management controls (%v)", n)
	}

	operator.clickText(".sidebar a.nav-item", "Machines")
	operator.waitText("Every machine registered with headscale.")
	operator.click("#main .page-head .btn.filled")
	operator.waitSelector(".dialog")
	options, err := operator.page.Locator(".dialog select option").AllInnerTexts()
	check(t, err)
	if len(options) != 1 || strings.TrimSpace(options[0]) != "alice" {
		t.Fatalf("operator owner options = %v, want only alice", options)
	}
	operator.clickText(".dialog .btn.tonal", "Cancel")
	operator.waitHidden(".dialog")

	operator.clickText(".sidebar a.nav-item", "Auth keys")
	operator.waitText("Pre-auth keys let a machine join without interactive login.")
	operator.click("#main .page-head .btn.filled")
	operator.waitSelector(".dialog")
	options, err = operator.page.Locator(".dialog select option").AllInnerTexts()
	check(t, err)
	if len(options) != 1 || strings.TrimSpace(options[0]) != "alice" {
		t.Fatalf("operator key owner options = %v, want only alice", options)
	}
	operator.clickText(".dialog .btn.tonal", "Cancel")
	operator.waitHidden(".dialog")

	operator.visit("/dns")
	operator.waitText("No access")
	operator.assertNoOverflow()
	operator.noErrors()

	// Clean up the two accounts so later tests see the original account table.
	admin.clickText(".sidebar a.nav-item", "Panel users")
	admin.waitText("Accounts that can sign in to this panel.")
	for _, name := range []string{"viewer-e2e", "op-e2e"} {
		admin.rowMenu(name, "Delete")
		admin.waitSelector(".dialog")
		admin.click(".dialog .btn.filled")
		admin.waitHidden(".dialog")
		admin.waitFn("!document.body.innerText.includes(" + jsonQuote(name) + ")")
	}
	admin.noErrors()
}
