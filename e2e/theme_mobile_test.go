package e2e

import "testing"

func TestMobileThemeDisplay(t *testing.T) {
	app := newAppPage(t, 390, 844)
	app.login()

	for _, theme := range []string{"light", "dark"} {
		app.setTheme(theme)
		app.visit("/settings")
		app.waitText("The panel's own account and connection.")
		app.assertNoOverflow()
		if theme == "light" {
			app.expectColor("body", "background-color", lightBg)
			app.expectColor("#main input", "background-color", lightField)
			app.expectColor("#main input", "border-color", lightLine)
		} else {
			app.expectColor("body", "background-color", darkBg)
			app.expectColor("#main input", "background-color", darkField)
		}
		if app.css("#main input", "background-color") == app.css(".card", "background-color") {
			t.Fatalf("%s mobile input blends into card", theme)
		}

		// Drawer opens with correct active pill and closes.
		app.click("#nav-toggle")
		app.waitSelector("body[data-nav=\"open\"]")
		if theme == "light" {
			app.expectColor(".nav-item[aria-current=page]", "background-color", lightPrimary)
			app.expectColor(".nav-item[aria-current=page]", "color", lightBg)
		}
		app.clickText(".sidebar a.nav-item", "Auth keys")
		app.waitText("Pre-auth keys let a machine join without interactive login.")
		app.assertNoOverflow()
		if open, _ := app.eval("document.body.dataset.nav === 'open'").(bool); open {
			t.Fatalf("%s drawer stayed open", theme)
		}

		// Dialog fits and has the right surface colour.
		app.click("#main .page-head .btn.filled")
		app.waitSelector(".dialog")
		if box, err := app.page.Locator(".dialog").First().BoundingBox(); err != nil || box.Width > 390 {
			t.Fatalf("%s key dialog box = %+v err=%v", theme, box, err)
		}
		if theme == "light" {
			app.expectColor(".dialog", "background-color", lightBg)
		} else {
			app.expectColor(".dialog", "background-color", darkElevated)
		}
		app.clickText(".dialog .btn.tonal", "Cancel")
		app.waitHidden(".dialog")
		app.visit("/dns")
		app.waitText("Headscale DNS settings")
		app.assertNoOverflow()
	}
	app.noErrors()
}
