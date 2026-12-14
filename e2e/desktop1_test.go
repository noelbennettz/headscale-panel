package e2e

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
)

func TestDesktopSetupOverviewAndTheme(t *testing.T) {
	app := newAppPage(t, 1500, 950)
	_, err := app.page.Goto(setupURL, playwright.PageGotoOptions{WaitUntil: playwright.WaitUntilStateDomcontentloaded})
	check(t, err)
	app.waitSelector("#username")
	app.fill("#username", adminUser)
	app.fill("#password", adminPass)
	app.fill("#confirm", adminPass)
	app.click("button[type=submit]")
	check(t, app.page.WaitForURL(baseURL+secretPath+"/login"))

	app.fill("#username", adminUser)
	app.fill("#password", adminPass)
	app.click("button[type=submit]")
	check(t, app.page.WaitForURL(baseURL+secretPath+"/"))
	app.waitSelector("#main .page-head")

	app.expectText("Overview")
	app.expectText("v0.29.7")
	if brand := strings.TrimSpace(app.text(".brand b")); brand != "Headscale" {
		t.Fatalf("brand title = %q, want Headscale", brand)
	}
	if title, _ := app.eval("document.title").(string); title != "Headscale panel" {
		t.Fatalf("document title = %q", title)
	}
	if active, _ := app.eval("document.querySelector('.nav-item[aria-current=\"page\"]')?.innerText").(string); !strings.Contains(active, "Overview") {
		t.Fatalf("active nav = %q", active)
	}

	// Theme switch: light is white, dark is pure black (Tailscale-like).
	before, _ := app.eval("document.documentElement.dataset.theme").(string)
	beforeColor := app.bgColor()
	if before == "light" && beforeColor != "rgb(255, 255, 255)" {
		t.Fatalf("light background = %q", beforeColor)
	}
	if before == "dark" && beforeColor != "rgb(0, 0, 0)" {
		t.Fatalf("dark background = %q", beforeColor)
	}
	app.click("#theme")
	after, _ := app.eval("document.documentElement.dataset.theme").(string)
	if after == before {
		t.Fatalf("theme toggle did not change theme (still %s)", after)
	}
	afterColor := app.bgColor()
	if after == "light" && afterColor != "rgb(255, 255, 255)" {
		t.Fatalf("light background after toggle = %q", afterColor)
	}
	if after == "dark" && afterColor != "rgb(0, 0, 0)" {
		t.Fatalf("dark background after toggle = %q", afterColor)
	}
	app.click("#theme")

	// Sidebar navigation visits every page and updates the active item.
	for _, item := range []struct{ label, heading string }{
		{"Machines", "Every machine registered with headscale."},
		{"Users", "Headscale users and the machines they own."},
		{"Access control", "Headscale's ACL policy, as stored by the server."},
		{"DNS", "Headscale's DNS settings and extra records."},
		{"Auth keys", "Pre-auth keys let a machine join without interactive login."},
		{"Settings", "The panel's own account and connection."},
	} {
		app.clickText(".sidebar a.nav-item", item.label)
		app.waitText(item.heading)
		app.assertNoOverflow()
		if active, _ := app.eval("document.querySelector('.nav-item[aria-current=\"page\"]')?.innerText").(string); !strings.Contains(active, item.label) {
			t.Errorf("active nav for %s = %q", item.label, active)
		}
	}
	app.clickText(".sidebar a.nav-item", "Overview")
	app.waitText("Everything this headscale server runs")
	_ = time.Second
	app.noErrors()
}

func TestDesktopMachines(t *testing.T) {
	app := newAppPage(t, 1500, 950)
	app.login()
	app.clickText(".sidebar a.nav-item", "Machines")
	app.waitText("Every machine registered with headscale.")
	app.expectText("laptop")

	// Filter narrows the table without losing the input.
	app.fill(".toolbar input[type=search]", "zzz")
	app.waitText("0 of 1")
	app.fill(".toolbar input[type=search]", "")
	app.waitText("1 of 1")

	// Detail dialog from row click.
	app.click("#main tbody tr")
	app.waitSelector(".dialog")
	app.expectText("laptop")
	if !strings.Contains(app.text(".dialog"), "Machine laptop") {
		t.Fatalf("detail dialog = %q", app.text(".dialog"))
	}
	app.clickText(".dialog button", "Close")
	app.waitHidden(".dialog")

	// Rename, tags, routes through the row menu.
	app.rowMenu("laptop", "Rename")
	app.waitSelector(".dialog")
	app.fill(".dialog input", "laptop-e2e")
	app.submitDialog()
	app.waitText("laptop-e2e")

	app.rowMenu("laptop-e2e", "Edit tags")
	app.waitSelector(".dialog")
	app.fill(".dialog input", "tag:web, tag:mobile")
	app.submitDialog()
	app.waitText("tag:mobile")

	app.rowMenu("laptop-e2e", "Approved routes")
	app.waitSelector(".dialog")
	app.click(".dialog input[data-route=\"10.10.0.0/16\"]")
	app.submitDialog()
	app.waitText("Routes updated.")

	// Add machine using a registration URL; the fake records the auth id.
	app.click("#main .page-head .btn.filled")
	app.waitSelector(".dialog")
	app.fill(".dialog input", "https://panel.example.com/register/hskey-authreq-e2e")
	app.submitDialog()
	app.waitText("e2e-node")
	rawLog, err := os.ReadFile(logPath)
	check(t, err)
	if !strings.Contains(string(rawLog), "auth register --user alice --auth-id hskey-authreq-e2e") {
		t.Fatalf("register argv missing: %s", rawLog)
	}

	// Delete the new node with confirmation.
	app.rowMenu("e2e-node", "Delete")
	app.waitSelector(".dialog")
	app.click(".dialog .btn.filled")
	app.waitHidden(".dialog")
	app.waitFn("!document.body.innerText.includes('e2e-node')")
	app.assertNoOverflow()
	app.noErrors()
}
