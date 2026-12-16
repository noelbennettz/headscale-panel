package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"mime"
	"path"
	"regexp"
	"sort"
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
	base      string
	nonce     string
	apiPrefix string
	assets    map[string][]byte
	gzip      map[string][]byte
	types     map[string]string
	tags      map[string]string
	pages     map[string][]byte
	pageGzip  map[string][]byte
	preloads  []string
	tmpl      *template.Template
}

// NewPanel loads the embedded assets and renders the page once per language.
func NewPanel(base, nonce string) (*Panel, error) {
	p := &Panel{
		base:      base,
		nonce:     nonce,
		apiPrefix: base + "/api/",
		assets:    map[string][]byte{},
		gzip:      map[string][]byte{},
		types:     map[string]string{},
		tags:      map[string]string{},
		pages:     map[string][]byte{},
		pageGzip:  map[string][]byte{},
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
	// Module imports carry the target's content hash so every module URL is
	// immutable and an upgrade never reuses a cached old module.
	for name, data := range p.assets {
		if path.Ext(name) == ".js" {
			p.assets[name] = rewriteModuleImports(data, p.tags)
		}
	}
	for name, data := range p.assets {
		if gz := gzipBytes(data); gz != nil {
			p.gzip[name] = gz
		}
	}
	for name := range p.assets {
		if strings.HasSuffix(name, ".js") {
			p.preloads = append(p.preloads, p.assetURL(name))
		}
	}
	sort.Strings(p.preloads)

	tmpl, err := template.New("page").Parse(pageHTML)
	if err != nil {
		return nil, err
	}
	p.tmpl = tmpl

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
		if gz := gzipBytes(page); gz != nil {
			p.pageGzip[lang] = gz
		}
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
		Preloads []string
		Dict     template.JS
	}{
		Lang:     lang,
		Base:     p.base,
		Nonce:    p.nonce,
		CSS:      p.assetURL("app.css"),
		JS:       p.assetURL("app.js"),
		Preloads: p.preloads,
		Dict:     template.JS(dict),
	}
	var out bytes.Buffer
	if err := p.tmpl.Execute(&out, data); err != nil {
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
	if strings.HasPrefix(c.Path(), p.apiPrefix) {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "not found"})
	}
	c.Set(fiber.HeaderContentType, fiber.MIMETextHTMLCharsetUTF8)
	c.Set(fiber.HeaderCacheControl, "no-store")
	c.Set(fiber.HeaderVary, fiber.HeaderAcceptEncoding)
	lang := pickLanguage(c.Get(fiber.HeaderAcceptLanguage))
	body := p.pages[lang]
	if gz := p.pageGzip[lang]; gz != nil && acceptsGzip(c.Get(fiber.HeaderAcceptEncoding)) {
		c.Set(fiber.HeaderContentEncoding, "gzip")
		body = gz
	}
	return c.Status(fiber.StatusOK).Send(body)
}

// Static serves one embedded asset by exact name.
func (p *Panel) Static(c fiber.Ctx) error {
	name := c.Params("name")
	data, ok := p.assets[name]
	if !ok {
		c.Status(fiber.StatusNotFound)
		return c.Send(nil)
	}
	c.Set(fiber.HeaderVary, fiber.HeaderAcceptEncoding)
	if gz := p.gzip[name]; gz != nil && acceptsGzip(c.Get(fiber.HeaderAcceptEncoding)) {
		c.Set(fiber.HeaderContentEncoding, "gzip")
		data = gz
	}
	if contentType := p.types[name]; contentType != "" {
		c.Set(fiber.HeaderContentType, contentType)
	}
	c.Set(fiber.HeaderCacheControl, "public, max-age=31536000, immutable")
	return c.Send(data)
}

var jsImportRE = regexp.MustCompile(`(from\s+["']\./)([A-Za-z0-9._-]+)(["'])`)

// rewriteModuleImports appends each imported asset's content hash to the
// specifier, so the browser can cache every module as immutable without an
// upgrade serving a stale copy from the previous build.
func rewriteModuleImports(data []byte, tags map[string]string) []byte {
	return jsImportRE.ReplaceAllFunc(data, func(match []byte) []byte {
		parts := jsImportRE.FindSubmatch(match)
		tag, ok := tags[string(parts[2])]
		if !ok {
			return match
		}
		out := make([]byte, 0, len(match)+len(tag)+3)
		out = append(out, parts[1]...)
		out = append(out, parts[2]...)
		out = append(out, "?v="...)
		out = append(out, tag...)
		out = append(out, parts[3]...)
		return out
	})
}

// gzipBytes returns the compressed form when it is smaller than the input.
func gzipBytes(data []byte) []byte {
	var out bytes.Buffer
	writer, err := gzip.NewWriterLevel(&out, gzip.BestCompression)
	if err != nil {
		return nil
	}
	if _, err := writer.Write(data); err != nil {
		return nil
	}
	if err := writer.Close(); err != nil {
		return nil
	}
	if out.Len() >= len(data) {
		return nil
	}
	return out.Bytes()
}
