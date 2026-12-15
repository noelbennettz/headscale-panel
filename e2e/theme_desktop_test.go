package e2e

import "testing"

func TestDesktopThemeDisplay(t *testing.T) {
	app := newAppPage(t, 1500, 950)
	app.login()

	// ── light ──
	app.setTheme("light")
	app.visit("/settings")
	app.waitText("The panel's own account and connection.")
	app.expectBrandIcon("light")
	app.expectColor("body", "background-color", lightBg)
	app.expectColor(".card", "background-color", lightCard)
	app.expectColor("#main input", "background-color", lightField)
	app.expectColor("#main input", "border-color", lightLine)
	app.expectColor("#main input", "color", "rgb(10, 10, 10)")
	if app.css("#main input", "background-color") == app.css(".card", "background-color") {
		t.Fatal("light inputs blend into cards")
	}
	for _, pair := range [][2]string{
		{app.css("body", "color"), app.css("body", "background-color")},
		{app.css(".hint", "color"), app.css(".card", "background-color")},
		{app.css(".nav-item[aria-current=page]", "color"), app.css(".nav-item[aria-current=page]", "background-color")},
	} {
		if ratio := app.contrast(pair[0], pair[1]); ratio < 4.5 {
			t.Fatalf("light contrast %.2f for %v", ratio, pair)
		}
	}
	app.expectColor(".nav-item[aria-current=page]", "background-color", lightPrimary)
	app.expectColor(".nav-item[aria-current=page]", "color", lightBg)

	app.visit("/access-control")
	app.waitText("Access rules")
	app.expectColor(".tabs .btn.active", "background-color", lightPrimary)
	app.expectColor(".tabs .btn.active", "color", lightBg)
	if got := app.css("table.data .badge", "background-color"); got != lightTonal && got != "rgb(0, 0, 0)" {
		t.Fatalf("light neutral badge background = %q", got)
	}

	app.visit("/users")
	app.waitText("Headscale users and the machines they own.")
	app.click("#main .page-head .btn.filled")
	app.waitSelector(".dialog")
	app.expectColor(".dialog", "background-color", lightBg)
	app.expectColor(".dialog", "border-top-color", lightLine)
	app.expectColor(".dialog input", "background-color", lightBg)
	// The first field is focused (black outline); the next one shows the hairline.
	if got := app.cssAt(".dialog input", 1, "border-top-color"); got != lightLine {
		t.Fatalf("light dialog input border = %q", got)
	}
	app.expectColor(".dialog .btn.tonal", "background-color", lightTonal)
	app.expectColor(".dialog .btn.filled", "background-color", lightPrimary)
	app.expectColor(".dialog .btn.filled", "color", lightBg)
	if ratio := app.contrast(app.css(".dialog .btn.tonal", "color"), app.css(".dialog .btn.tonal", "background-color")); ratio < 12 {
		t.Fatalf("light cancel contrast = %.2f", ratio)
	}
	app.clickText(".dialog .btn.tonal", "Cancel")
	app.waitHidden(".dialog")

	// Persistence: toggling stores the theme and a reload keeps it.
	app.click("#theme")
	if got, _ := app.eval("document.documentElement.dataset.theme").(string); got != "dark" {
		t.Fatalf("toggle theme = %q, want dark", got)
	}
	if got, _ := app.eval("localStorage.getItem('theme')").(string); got != "dark" {
		t.Fatalf("stored theme = %q, want dark", got)
	}

	// ── dark ──
	app.setTheme("dark")
	app.visit("/settings")
	app.waitText("The panel's own account and connection.")
	app.expectBrandIcon("dark")
	app.expectColor("body", "background-color", darkBg)
	app.expectColor(".card", "background-color", darkCard)
	app.expectColor("#main input", "background-color", darkField)
	app.expectColor("#main input", "color", "rgb(245, 245, 245)")
	if app.css("#main input", "background-color") == app.css(".card", "background-color") {
		t.Fatal("dark inputs blend into cards")
	}
	for _, pair := range [][2]string{
		{app.css("body", "color"), app.css("body", "background-color")},
		{app.css(".hint", "color"), app.css(".card", "background-color")},
		{app.css(".nav-item[aria-current=page]", "color"), app.css(".nav-item[aria-current=page]", "background-color")},
	} {
		if ratio := app.contrast(pair[0], pair[1]); ratio < 4.5 {
			t.Fatalf("dark contrast %.2f for %v", ratio, pair)
		}
	}
	app.expectColor(".nav-item[aria-current=page]", "background-color", darkTonal)
	app.expectColor(".nav-item[aria-current=page]", "color", "rgb(245, 245, 245)")

	app.visit("/users")
	app.waitText("Headscale users and the machines they own.")
	app.click("#main .page-head .btn.filled")
	app.waitSelector(".dialog")
	app.expectColor(".dialog", "background-color", darkElevated)
	app.expectColor(".dialog input", "background-color", darkField)
	app.expectColor(".dialog .btn.tonal", "background-color", darkTonal)
	if app.css(".dialog .btn.tonal", "background-color") == app.css(".dialog", "background-color") {
		t.Fatal("dark cancel button blends into dialog")
	}
	app.expectColor(".dialog .btn.filled", "background-color", lightBg)
	app.expectColor(".dialog .btn.filled", "color", darkBg)
	if ratio := app.contrast(app.css(".dialog .btn.tonal", "color"), app.css(".dialog .btn.tonal", "background-color")); ratio < 4.5 {
		t.Fatalf("dark cancel contrast = %.2f", ratio)
	}
	app.clickText(".dialog .btn.tonal", "Cancel")
	app.waitHidden(".dialog")

	app.assertNoOverflow()
	app.noErrors()
}
