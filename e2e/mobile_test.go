package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
)

func TestMobileDrawerLayoutAndPages(t *testing.T) {
	app := newAppPage(t, 390, 844)
	app.login()
	app.waitText("Everything this headscale server runs")
	app.assertNoOverflow()

	// Drawer starts off screen and opens from the hamburger.
	closedBox, err := app.page.Locator("#sidebar").BoundingBox()
	check(t, err)
	if closedBox == nil || closedBox.X >= 0 {
		t.Fatalf("closed drawer box = %+v, want off screen", closedBox)
	}
	if !visible(app.page, "#nav-toggle") {
		t.Fatal("hamburger not visible on phone")
	}
	app.click("#nav-toggle")
	app.waitSelector("body[data-nav=\"open\"]")
	time.Sleep(350 * time.Millisecond) // drawer transform transition is 200ms
	openBox, err := app.page.Locator("#sidebar").BoundingBox()
	check(t, err)
	if openBox == nil || openBox.X < 0 {
		t.Fatalf("open drawer box = %+v, want on screen", openBox)
	}
	if expanded, _ := app.eval("document.getElementById('nav-toggle').getAttribute('aria-expanded')").(string); expanded != "true" {
		t.Fatalf("aria-expanded = %q", expanded)
	}
	app.clickText(".sidebar a.nav-item", "Machines")
	app.waitText("Every machine registered with headscale.")
	if open, _ := app.eval("document.body.dataset.nav === 'open'").(bool); open {
		t.Fatal("drawer stayed open after navigating")
	}
	app.assertNoOverflow()

	// Theme toggle works at phone width.
	before, _ := app.eval("document.documentElement.dataset.theme").(string)
	app.click("#theme")
	after, _ := app.eval("document.documentElement.dataset.theme").(string)
	if before == after {
		t.Fatal("theme toggle did nothing on phone")
	}
	app.click("#theme")

	// Dialog fits the phone viewport.
	app.click("#main .page-head .btn.filled")
	app.waitSelector(".dialog")
	if box, err := app.page.Locator(".dialog").First().BoundingBox(); err != nil || box.Width > 390 {
		t.Fatalf("dialog box = %+v err=%v", box, err)
	}
	app.clickText(".dialog .btn.tonal", "Cancel")
	app.waitHidden(".dialog")

	// Every page renders without horizontal overflow at 390px.
	for _, page := range []struct{ nav, heading string }{
		{"Users", "Headscale users and the machines they own."},
		{"Access control", "Access rules"},
		{"DNS", "Headscale DNS settings"},
		{"Auth keys", "Pre-auth keys let a machine join without interactive login."},
		{"Settings", "The panel's own account and connection."},
	} {
		app.click("#nav-toggle")
		app.clickText(".sidebar a.nav-item", page.nav)
		app.waitText(page.heading)
		app.assertNoOverflow()
	}
	// Dialog on a data-heavy page also fits.
	app.visit("/users")
	app.waitSelector("#main .page-head")
	app.click("#main .page-head .btn.filled")
	app.waitSelector(".dialog")
	if box, err := app.page.Locator(".dialog").First().BoundingBox(); err != nil || box.X < 0 || box.X+box.Width > 391 {
		t.Fatalf("users dialog does not fit: %+v err=%v", box, err)
	}
	app.clickText(".dialog .btn.tonal", "Cancel")
	app.waitHidden(".dialog")
	if got := strings.TrimSpace(app.bodyText()); got == "" {
		t.Fatal("empty users page")
	}
	app.noErrors()
}

func visible(page playwright.Page, selector string) bool {
	flag, err := page.Locator(selector).First().IsVisible()
	return err == nil && flag
}
