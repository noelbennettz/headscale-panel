package e2e

import (
	"strings"
	"sync"
	"testing"

	"github.com/mxschmitt/playwright-go"
)

type appPage struct {
	t      *testing.T
	page   playwright.Page
	mu     sync.Mutex
	errors []string
}

func (a *appPage) recordError(message string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.errors = append(a.errors, message)
}

func newAppPage(t *testing.T, width, height int) *appPage {
	t.Helper()
	ctx, err := browser.NewContext(playwright.BrowserNewContextOptions{
		Viewport:          &playwright.Size{Width: width, Height: height},
		IgnoreHttpsErrors: playwright.Bool(true),
		BypassCSP:         playwright.Bool(true),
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
	page.OnPageError(func(err error) {
		app.recordError("pageerror: " + err.Error())
	})
	t.Cleanup(func() {
		app.mu.Lock()
		defer app.mu.Unlock()
		for _, entry := range app.errors {
			t.Errorf("browser error: %s", entry)
		}
	})
	return app
}

func (a *appPage) noErrors() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.errors) > 0 {
		a.t.Fatalf("browser errors: %v", a.errors)
	}
}

func (a *appPage) clearErrors() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.errors = nil
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (a *appPage) visit(path string) {
	a.t.Helper()
	_, err := a.page.Goto(baseURL+secretPath+path, playwright.PageGotoOptions{WaitUntil: playwright.WaitUntilStateDomcontentloaded})
	check(a.t, err)
}

func (a *appPage) fill(selector, value string) {
	a.t.Helper()
	check(a.t, a.page.Fill(selector, value))
}

func (a *appPage) click(selector string) {
	a.t.Helper()
	check(a.t, a.page.Locator(selector).First().Click())
}

func (a *appPage) clickText(selector, text string) {
	a.t.Helper()
	check(a.t, a.page.Locator(selector, playwright.PageLocatorOptions{HasText: text}).First().Click())
}

func (a *appPage) waitFn(expression string) {
	a.t.Helper()
	_, err := a.page.WaitForFunction(expression, playwright.PageWaitForFunctionOptions{Timeout: new(float64(15000))})
	check(a.t, err)
}

func (a *appPage) waitText(text string) {
	a.t.Helper()
	a.waitFn("document.body.innerText.includes(" + jsonQuote(text) + ")")
}

func (a *appPage) waitSelector(selector string) {
	a.t.Helper()
	check(a.t, a.page.Locator(selector).First().WaitFor(playwright.LocatorWaitForOptions{
		State:   playwright.WaitForSelectorStateVisible,
		Timeout: new(float64(15000)),
	}))
}

func (a *appPage) waitHidden(selector string) {
	a.t.Helper()
	check(a.t, a.page.Locator(selector).First().WaitFor(playwright.LocatorWaitForOptions{
		State:   playwright.WaitForSelectorStateHidden,
		Timeout: new(float64(15000)),
	}))
}

func (a *appPage) text(selector string) string {
	a.t.Helper()
	value, err := a.page.Locator(selector).First().InnerText()
	check(a.t, err)
	return value
}

func (a *appPage) bodyText() string {
	return a.text("#main")
}

func (a *appPage) eval(expression string) any {
	a.t.Helper()
	value, err := a.page.Evaluate(expression)
	check(a.t, err)
	return value
}

func (a *appPage) expectText(want string) {
	a.t.Helper()
	if got := a.bodyText(); !strings.Contains(got, want) {
		a.t.Fatalf("page text does not contain %q:\n%s", want, got)
	}
}

func (a *appPage) assertNoOverflow() {
	a.t.Helper()
	if flag, _ := a.eval("document.documentElement.scrollWidth > window.innerWidth + 1").(bool); flag {
		a.t.Fatalf("horizontal overflow: %v on %s", a.eval("[document.documentElement.scrollWidth, window.innerWidth]"), a.page.URL())
	}
}

func (a *appPage) login() {
	a.t.Helper()
	a.visit("/login")
	a.waitSelector("#username")
	a.fill("#username", adminUser)
	a.fill("#password", adminPass)
	a.click("button[type=submit]")
	check(a.t, a.page.WaitForURL(baseURL+secretPath+"/"))
	a.waitSelector("#main .page-head")
}

func (a *appPage) rowMenu(rowText, item string) {
	a.t.Helper()
	row := a.page.Locator("#main tbody tr", playwright.PageLocatorOptions{HasText: rowText}).First()
	check(a.t, row.Locator(".btn.icon.ghost.sm").First().Click())
	a.waitSelector(".menu")
	a.clickText(".menu button", item)
}

func (a *appPage) inputValue(selector string) string {
	a.t.Helper()
	value, err := a.page.Locator(selector).First().InputValue()
	check(a.t, err)
	return value
}

func (a *appPage) submitDialog() {
	a.t.Helper()
	a.click(".dialog .btn.filled")
	a.waitHidden(".dialog")
}

func (a *appPage) bgColor() string {
	value, _ := a.eval("getComputedStyle(document.body).backgroundColor").(string)
	return value
}
