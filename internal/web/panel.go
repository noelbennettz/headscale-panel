package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"mime"
	"path"
	"strings"

	"github.com/gofiber/fiber/v3"
)

//go:embed page.html
var pageHTML string

//go:embed assets
var assetFiles embed.FS

//go:embed i18n/*.json
var dictFiles embed.FS

var languages = []string{"en", "zh-Hans", "zh-Hant"}

// Panel is the embedded single-page application: one document per language,
// its static assets, and the dictionaries they are drawn in.
type Panel struct {
	base   string
	nonce  string
	assets map[string][]byte
	types  map[string]string
	tags   map[string]string
	pages  map[string][]byte
}

// NewPanel loads the embedded assets and renders the page once per language.
func NewPanel(base, nonce string) (*Panel, error) {
	p := &Panel{
		base:   base,
		nonce:  nonce,
		assets: map[string][]byte{},
		types:  map[string]string{},
		tags:   map[string]string{},
		pages:  map[string][]byte{},
	}

	assets, err := fs.Sub(assetFiles, "assets")
	if err != nil {
		return nil, err
	}
	err = fs.WalkDir(assets, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := fs.ReadFile(assets, name)
		if err != nil {
			return err
		}
		p.assets[name] = data
		p.types[name] = mime.TypeByExtension(path.Ext(name))
		sum := sha256.Sum256(data)
		p.tags[name] = hex.EncodeToString(sum[:4])
		return nil
	})
	if err != nil {
		return nil, err
	}

	english, err := readDict("en")
	if err != nil {
		return nil, err
	}
	for _, lang := range languages {
		dict := map[string]any{}
		for key, value := range english {
			dict[key] = value
		}
		if lang != "en" {
			overrides, err := readDict(lang)
			if err != nil {
				return nil, err
			}
			for key, value := range overrides {
				dict[key] = value
			}
		}
		encoded, err := json.Marshal(dict)
		if err != nil {
			return nil, err
		}
		page, err := p.render(lang, string(encoded))
		if err != nil {
			return nil, err
		}
		p.pages[lang] = page
	}

	return p, nil
}

func readDict(lang string) (map[string]any, error) {
	raw, err := dictFiles.ReadFile("i18n/" + lang + ".json")
	if err != nil {
		return nil, fmt.Errorf("i18n/%s.json: %w", lang, err)
	}
	dict := map[string]any{}
	if err := json.Unmarshal(raw, &dict); err != nil {
		return nil, fmt.Errorf("i18n/%s.json: %w", lang, err)
	}
	return dict, nil
}

func (p *Panel) assetURL(name string) string {
	return p.base + "/static/" + name + "?v=" + p.tags[name]
}

func (p *Panel) render(lang, dict string) ([]byte, error) {
	data := struct {
		Lang     string
		Base     string
		Nonce    string
		CSS      string
		JS       string
		Icon     string
		IconDark string
		Dict     template.JS
	}{
		Lang:     lang,
		Base:     p.base,
		Nonce:    p.nonce,
		CSS:      p.assetURL("app.css"),
		JS:       p.assetURL("app.js"),
		Icon:     p.assetURL("icon.svg"),
		IconDark: p.assetURL("icon-dark.svg"),
		Dict:     template.JS(dict),
	}
	tmpl, err := template.New("page").Parse(pageHTML)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := tmpl.Execute(&out, data); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func pickLanguage(header string) string {
	lang := strings.ToLower(header)
	switch {
	case strings.Contains(lang, "zh-tw") || strings.Contains(lang, "zh-hant") || strings.Contains(lang, "hant"):
		return "zh-Hant"
	case strings.Contains(lang, "zh"):
		return "zh-Hans"
	default:
		return "en"
	}
}

// Page serves the panel document for every route inside the hidden prefix.
func (p *Panel) Page(c fiber.Ctx) error {
	if strings.HasPrefix(c.Path(), p.base+"/api/") {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "not found"})
	}
	c.Set(fiber.HeaderContentType, fiber.MIMETextHTMLCharsetUTF8)
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.Status(fiber.StatusOK).Send(p.pages[pickLanguage(c.Get(fiber.HeaderAcceptLanguage))])
}

// Static serves one embedded asset by exact name.
func (p *Panel) Static(c fiber.Ctx) error {
	name := c.Params("name")
	data, ok := p.assets[name]
	if !ok {
		c.Status(fiber.StatusNotFound)
		return c.Send(nil)
	}
	if contentType := p.types[name]; contentType != "" {
		c.Set(fiber.HeaderContentType, contentType)
	}
	c.Set(fiber.HeaderCacheControl, "public, max-age=31536000, immutable")
	return c.Send(data)
}
