package e2e

import (
	"strings"
	"testing"

	"github.com/mxschmitt/playwright-go"
)

const (
	lightBg      = "rgb(255, 255, 255)"
	lightCard    = "rgb(245, 245, 245)"
	lightField   = "rgb(255, 255, 255)"
	lightLine    = "rgb(212, 212, 212)"
	lightTonal   = "rgb(229, 229, 229)"
	lightPrimary = "rgb(17, 17, 17)"
	darkBg       = "rgb(0, 0, 0)"
	darkCard     = "rgb(20, 20, 20)"
	darkElevated = "rgb(33, 33, 33)"
	darkField    = "rgb(13, 13, 13)"
	darkTonal    = "rgb(42, 42, 42)"
)

func TestLoginPageThemes(t *testing.T) {
	// Light system preference without a stored choice.
	light := loginContext(t, playwright.ColorSchemeLight)
	light.visit("/login")
	light.expectColor("body", "background-color", lightBg)
	light.expectColor(".card", "background-color", lightCard)
	light.expectColor("input#username", "background-color", lightTonal)
	light.expectColor("input#password", "border-color", lightLine)
	light.expectColor("button[type=submit]", "background-color", lightPrimary)
	light.expectColor("button[type=submit]", "color", lightBg)
	if ratio := light.contrast(light.css("body", "color"), lightBg); ratio < 12 {
		t.Fatalf("light login text contrast = %.2f", ratio)
	}

	// Dark system preference, then the panel's stored light theme overrides it
	// through the nonce'd boot script (BypassCSP is off in these contexts).
	dark := loginContext(t, playwright.ColorSchemeDark)
	dark.visit("/login")
	dark.expectColor("body", "background-color", darkBg)
	dark.expectColor(".card", "background-color", darkCard)
	dark.expectColor("input#username", "background-color", darkElevated)
	dark.expectColor("button[type=submit]", "background-color", lightBg)
	dark.expectColor("button[type=submit]", "color", darkBg)

	if _, err := dark.page.Evaluate("localStorage.setItem('theme', 'light')"); err != nil {
		t.Fatal(err)
	}
	if _, err := dark.page.Reload(playwright.PageReloadOptions{WaitUntil: playwright.WaitUntilStateDomcontentloaded}); err != nil {
		t.Fatal(err)
	}
	dark.expectColor("body", "background-color", lightBg)
	dark.expectColor(".card", "background-color", lightCard)
	dark.expectColor("input#password", "border-color", lightLine)

	// And stored dark wins over a light system preference.
	if _, err := light.page.Evaluate("localStorage.setItem('theme', 'dark')"); err != nil {
		t.Fatal(err)
	}
	if _, err := light.page.Reload(playwright.PageReloadOptions{WaitUntil: playwright.WaitUntilStateDomcontentloaded}); err != nil {
		t.Fatal(err)
	}
	light.expectColor("body", "background-color", darkBg)
	light.expectColor(".card", "background-color", darkCard)
	light.noErrors()
	dark.noErrors()
}

func loginContext(t *testing.T, scheme *playwright.ColorScheme) *appPage {
	t.Helper()
	ctx, err := browser.NewContext(playwright.BrowserNewContextOptions{
		Viewport:          &playwright.Size{Width: 1440, Height: 900},
		IgnoreHttpsErrors: playwright.Bool(true),
		ColorScheme:       scheme,
	})
	check(t, err)
	t.Cleanup(func() { _ = ctx.Close() })
	page, err := ctx.NewPage()
	check(t, err)
	app := &appPage{t: t, page: page}
	page.OnConsole(func(msg playwright.ConsoleMessage) {
		if msg.Type() != "error" {
			return
		}
		text := msg.Text()
		if strings.Contains(text, "favicon.ico") || strings.Contains(text, "status of 404") {
			return
		}
		app.recordError("console: " + text)
	})
	page.OnPageError(func(err error) { app.recordError("pageerror: " + err.Error()) })
	t.Cleanup(func() {
		app.mu.Lock()
		defer app.mu.Unlock()
		for _, entry := range app.errors {
			t.Errorf("browser error: %s", entry)
		}
	})
	return app
}
