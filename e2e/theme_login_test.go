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

const (
	loginLightPanel = "rgb(244, 244, 245)"
	loginLightCard  = "rgb(255, 255, 255)"
	loginLightLine  = "rgb(212, 212, 216)"
	loginLightBtn   = "rgb(24, 24, 27)"
	loginDarkPanel  = "rgb(9, 9, 11)"
	loginDarkCard   = "rgb(17, 17, 19)"
	loginDarkField  = "rgb(11, 11, 13)"
	loginDarkBtn    = "rgb(250, 250, 250)"
)

func TestLoginPageThemes(t *testing.T) {
	// Light system preference without a stored choice.
	light := loginContext(t, playwright.ColorSchemeLight)
	light.visit("/login")
	light.expectColor("body", "background-color", loginLightPanel)
	light.expectColor(".signin-card", "background-color", loginLightCard)
	light.expectColor("input#username", "background-color", loginLightCard)
	light.expectColor("input#password", "border-color", loginLightLine)
	light.expectColor("button[type=submit]", "background-color", loginLightBtn)
	light.expectColor("button[type=submit]", "color", "rgb(250, 250, 250)")
	if n, _ := light.eval("document.querySelectorAll('.signin-card .tile, .signin-card svg').length").(float64); n != 0 {
		t.Fatalf("signin card graphics = %v, want 0", n)
	}
	check(t, light.page.Locator("input#username").Focus())
	light.page.WaitForTimeout(250) // let the 0.15s focus transition finish
	light.expectColor("input#username", "border-color", "rgb(9, 9, 11)")
	if ratio := light.contrast(light.css("body", "color"), loginLightPanel); ratio < 12 {
		t.Fatalf("light login text contrast = %.2f", ratio)
	}

	// The sign-in box sits on the right and the abstract mark on the left.
	showcase, err := light.page.Locator(".showcase").First().BoundingBox()
	check(t, err)
	card, err := light.page.Locator(".signin-card").First().BoundingBox()
	check(t, err)
	if showcase == nil || card == nil || showcase.X >= card.X || card.X+card.Width > 1440 {
		t.Fatalf("login layout: showcase=%+v card=%+v, want backdrop left and box right", showcase, card)
	}
	if !visible(light.page, ".showcase .mark svg") {
		t.Fatal("abstract showcase mark is not visible")
	}
	light.assertNoOverflow()

	// Dark system preference, then the panel's stored light theme overrides it
	// through the nonce'd boot script (BypassCSP is off in these contexts).
	dark := loginContext(t, playwright.ColorSchemeDark)
	dark.visit("/login")
	dark.expectColor("body", "background-color", loginDarkPanel)
	dark.expectColor(".signin-card", "background-color", loginDarkCard)
	dark.expectColor("input#username", "background-color", loginDarkField)
	dark.expectColor("button[type=submit]", "background-color", loginDarkBtn)
	dark.expectColor("button[type=submit]", "color", "rgb(9, 9, 11)")
	check(t, dark.page.Locator("input#username").Focus())
	dark.page.WaitForTimeout(250) // let the 0.15s focus transition finish
	dark.expectColor("input#username", "border-color", "rgb(250, 250, 250)")

	if _, err := dark.page.Evaluate("localStorage.setItem('theme', 'light')"); err != nil {
		t.Fatal(err)
	}
	if _, err := dark.page.Reload(playwright.PageReloadOptions{WaitUntil: playwright.WaitUntilStateDomcontentloaded}); err != nil {
		t.Fatal(err)
	}
	dark.expectColor("body", "background-color", loginLightPanel)
	dark.expectColor(".signin-card", "background-color", loginLightCard)
	dark.expectColor("input#password", "border-color", loginLightLine)

	// And stored dark wins over a light system preference.
	if _, err := light.page.Evaluate("localStorage.setItem('theme', 'dark')"); err != nil {
		t.Fatal(err)
	}
	if _, err := light.page.Reload(playwright.PageReloadOptions{WaitUntil: playwright.WaitUntilStateDomcontentloaded}); err != nil {
		t.Fatal(err)
	}
	light.expectColor("body", "background-color", loginDarkPanel)
	light.expectColor(".signin-card", "background-color", loginDarkCard)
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
