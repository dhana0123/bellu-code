package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	// WebFetchName is the tool name the model calls.
	WebFetchName = "webfetch"
	// WebFetchMaxBytes is the largest response body accepted.
	WebFetchMaxBytes = 5 * 1024 * 1024
	// WebFetchDefaultTimeout and WebFetchMaxTimeout are in seconds.
	WebFetchDefaultTimeout = 30
	WebFetchMaxTimeout     = 120
	// WebFetchMaxRedirects is the redirect limit.
	WebFetchMaxRedirects = 10

	webFetchUserAgent = "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; BelluCode-User/1.0"
)

// WebFetch fetches an HTTP(S) URL and returns it as text, markdown or HTML.
type WebFetch struct {
	// Client is used for requests. Redirects are followed by the tool, not the
	// client. Nil means a client without its own timeout.
	Client *http.Client
	// CheckURL, when set, is called for every redirect target before it is
	// requested, so permission rules apply to each hop. An error stops the fetch.
	CheckURL func(ctx context.Context, url string) error
}

// NewWebFetch builds the webfetch tool.
func NewWebFetch() *WebFetch { return &WebFetch{} }

func (*WebFetch) Name() string { return WebFetchName }

func (*WebFetch) Description() string {
	return "Fetch content from an HTTP or HTTPS URL and return it as text, markdown, or HTML. Markdown is the default.\n" +
		"Use a more targeted tool when one is available. This tool is read-only."
}

func (*WebFetch) InputSchema() *jsonschema.Schema {
	zero := 0.0
	max := float64(WebFetchMaxTimeout)
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"url":    {Type: "string", Description: "The HTTP or HTTPS URL to fetch content from"},
			"format": {Type: "string", Enum: []any{"text", "markdown", "html"}, Description: "The format to return the content in. Defaults to markdown."},
			"timeout": {
				Type: "number", ExclusiveMinimum: &zero, Maximum: &max,
				Description: fmt.Sprintf("Optional timeout in seconds (maximum: %d)", WebFetchMaxTimeout),
			},
		},
		Required: []string{"url"},
	}
}

type webFetchInput struct {
	URL     string   `json:"url"`
	Format  string   `json:"format,omitempty"`
	Timeout *float64 `json:"timeout,omitempty"`
}

func (*WebFetch) Target(input json.RawMessage) (Target, error) {
	var in webFetchInput
	if err := json.Unmarshal(input, &in); err != nil {
		return Target{}, err
	}
	return Target{Kind: TargetURL, Value: stripFragment(in.URL)}, nil
}

func stripFragment(u string) string {
	if i := strings.IndexByte(u, '#'); i >= 0 {
		return u[:i]
	}
	return u
}

func checkHTTPURL(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("URL must use http:// or https://")
	}
	if u.Host == "" {
		return errors.New("URL has no host")
	}
	if u.User != nil {
		return errors.New("URL must not include credentials")
	}
	return nil
}

func (w *WebFetch) Run(ctx context.Context, call Call) (Result, error) {
	var in webFetchInput
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return Result{}, err
	}
	format := in.Format
	if format == "" {
		format = "markdown"
	}
	fail := func(err error) (Result, error) {
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		return ErrorResult("Unable to fetch %s: %v", in.URL, err), nil
	}
	target := stripFragment(in.URL)
	u, err := url.Parse(target)
	if err != nil {
		return fail(err)
	}
	if err := checkHTTPURL(u); err != nil {
		return fail(err)
	}
	secs := float64(WebFetchDefaultTimeout)
	if in.Timeout != nil {
		secs = *in.Timeout
	}
	fetchCtx, cancel := context.WithTimeout(ctx, time.Duration(secs*float64(time.Second)))
	defer cancel()

	body, contentType, err := w.fetch(fetchCtx, target, format)
	if err != nil {
		if fetchCtx.Err() != nil && ctx.Err() == nil {
			err = errors.New("Request timed out")
		}
		return fail(err)
	}
	text := string(body)
	if strings.Contains(contentType, "text/html") {
		switch format {
		case "markdown":
			text = HTMLToMarkdown(text)
		case "text":
			text = HTMLToText(text)
		}
	}
	return Result{Text: text, Metadata: map[string]any{"contentType": contentType, "url": in.URL, "format": format}}, nil
}

func (w *WebFetch) fetch(ctx context.Context, target, format string) ([]byte, string, error) {
	client := http.DefaultClient
	if w.Client != nil {
		client = w.Client
	}
	// Redirects are handled here so each hop can be checked.
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	for hops := 0; ; hops++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return nil, "", err
		}
		req.Header.Set("User-Agent", webFetchUserAgent)
		req.Header.Set("Accept", webFetchAccept(format))
		req.Header.Set("Accept-Language", "en-US,en;q=0.9")
		resp, err := c.Do(req)
		if err != nil {
			return nil, "", err
		}
		switch resp.StatusCode {
		case 301, 302, 303, 307, 308:
			loc := resp.Header.Get("Location")
			resp.Body.Close()
			if loc == "" {
				return nil, "", fmt.Errorf("redirect %d without Location", resp.StatusCode)
			}
			if hops >= WebFetchMaxRedirects {
				return nil, "", fmt.Errorf("Too many redirects (more than %d)", WebFetchMaxRedirects)
			}
			base, _ := url.Parse(target)
			next, err := base.Parse(loc)
			if err != nil {
				return nil, "", err
			}
			if err := checkHTTPURL(next); err != nil {
				return nil, "", err
			}
			next.Fragment = ""
			target = next.String()
			if w.CheckURL != nil {
				if err := w.CheckURL(ctx, target); err != nil {
					return nil, "", err
				}
			}
			continue
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return nil, "", fmt.Errorf("request failed with status code %d", resp.StatusCode)
		}
		ct := resp.Header.Get("Content-Type")
		mime := strings.ToLower(strings.TrimSpace(strings.SplitN(ct, ";", 2)[0]))
		if strings.HasPrefix(mime, "image/") && mime != "image/svg+xml" {
			return nil, "", fmt.Errorf("Unsupported fetched image content type: %s", mime)
		}
		if mime != "" && !isTextualMime(mime) {
			return nil, "", fmt.Errorf("Unsupported fetched file content type: %s", mime)
		}
		if resp.ContentLength > WebFetchMaxBytes {
			return nil, "", fmt.Errorf("Response too large (exceeds %d byte limit)", WebFetchMaxBytes)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, WebFetchMaxBytes+1))
		if err != nil {
			return nil, "", err
		}
		if len(data) > WebFetchMaxBytes {
			return nil, "", fmt.Errorf("Response too large (exceeds %d byte limit)", WebFetchMaxBytes)
		}
		return data, ct, nil
	}
}

func webFetchAccept(format string) string {
	switch format {
	case "text":
		return "text/plain;q=1.0, text/markdown;q=0.9, text/html;q=0.8, */*;q=0.1"
	case "html":
		return "text/html;q=1.0, application/xhtml+xml;q=0.9, text/plain;q=0.8, text/markdown;q=0.7, */*;q=0.1"
	}
	return "text/markdown;q=1.0, text/x-markdown;q=0.9, text/plain;q=0.8, text/html;q=0.7, */*;q=0.1"
}

func isTextualMime(m string) bool {
	if strings.HasPrefix(m, "text/") {
		return true
	}
	switch m {
	case "application/json", "application/xml", "application/xhtml+xml", "application/javascript",
		"application/x-javascript", "application/yaml", "application/x-yaml", "application/toml",
		"application/x-www-form-urlencoded", "application/ld+json", "image/svg+xml":
		return true
	}
	return strings.HasSuffix(m, "+json") || strings.HasSuffix(m, "+xml")
}

var htmlSkipped = map[atom.Atom]bool{
	atom.Script: true, atom.Style: true, atom.Noscript: true, atom.Iframe: true,
	atom.Object: true, atom.Embed: true, atom.Head: true, atom.Template: true,
}

// HTMLToText returns the visible text of an HTML document.
func HTMLToText(src string) string {
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		return strings.TrimSpace(src)
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && htmlSkipped[n.DataAtom] {
			return
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return strings.TrimSpace(b.String())
}

// HTMLToMarkdown converts an HTML document to markdown. It covers headings,
// paragraphs, emphasis, links, images, lists, code, quotes and tables, and
// drops scripts, styles and embedded objects.
func HTMLToMarkdown(src string) string {
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		return strings.TrimSpace(src)
	}
	c := &mdConverter{}
	c.node(doc)
	return c.finish()
}

type mdConverter struct {
	b      strings.Builder
	prefix []string // block quote and list continuation prefixes
	list   []*mdList
	inPre  bool
}

type mdList struct {
	ordered bool
	n       int
}

func (c *mdConverter) finish() string {
	lines := strings.Split(c.b.String(), "\n")
	var out []string
	blank := 0
	for _, l := range lines {
		l = strings.TrimRight(l, " \t")
		if strings.TrimSpace(l) == "" {
			blank++
			if blank > 1 || len(out) == 0 {
				continue
			}
			out = append(out, "")
			continue
		}
		blank = 0
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func (c *mdConverter) pfx() string { return strings.Join(c.prefix, "") }

// blockBreak ends the current line and leaves one blank line.
func (c *mdConverter) blockBreak() {
	s := c.b.String()
	if s == "" {
		return
	}
	if !strings.HasSuffix(s, "\n") {
		c.b.WriteString("\n")
	}
	if !strings.HasSuffix(c.b.String(), "\n\n") {
		c.b.WriteString("\n")
	}
}

func (c *mdConverter) lineBreak() {
	s := c.b.String()
	if s != "" && !strings.HasSuffix(s, "\n") {
		c.b.WriteString("\n")
	}
}

func (c *mdConverter) text(s string) {
	if c.inPre {
		for i, l := range strings.Split(s, "\n") {
			if i > 0 {
				c.b.WriteString("\n" + c.pfx())
			}
			c.b.WriteString(l)
		}
		return
	}
	lead := s != "" && (s[0] == ' ' || s[0] == '\n' || s[0] == '\t')
	trail := s != "" && (s[len(s)-1] == ' ' || s[len(s)-1] == '\n' || s[len(s)-1] == '\t')
	s = strings.Join(strings.Fields(s), " ")
	if s != "" {
		if cur := c.b.String(); lead && cur != "" && !strings.HasSuffix(cur, "\n") && !strings.HasSuffix(cur, " ") {
			c.b.WriteString(" ")
		}
		if trail {
			defer c.b.WriteString(" ")
		}
	}
	if s == "" {
		// Whitespace between inline elements survives as one space.
		cur := c.b.String()
		if cur != "" && !strings.HasSuffix(cur, "\n") && !strings.HasSuffix(cur, " ") {
			c.b.WriteString(" ")
		}
		return
	}
	cur := c.b.String()
	if cur == "" || strings.HasSuffix(cur, "\n") {
		c.b.WriteString(c.pfx())
	}
	c.b.WriteString(s)
}

func (c *mdConverter) children(n *html.Node) {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		c.node(ch)
	}
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// inline renders the children of n on their own and returns the trimmed text.
func (c *mdConverter) inline(n *html.Node) string {
	sub := &mdConverter{}
	sub.children(n)
	return strings.TrimSpace(strings.Join(strings.Fields(sub.b.String()), " "))
}

func (c *mdConverter) node(n *html.Node) {
	switch n.Type {
	case html.TextNode:
		c.text(n.Data)
		return
	case html.ElementNode:
	default:
		c.children(n)
		return
	}
	if htmlSkipped[n.DataAtom] {
		return
	}
	switch n.DataAtom {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		level := int(n.Data[1] - '0')
		c.blockBreak()
		c.b.WriteString(c.pfx() + strings.Repeat("#", level) + " " + c.inline(n))
		c.blockBreak()
	case atom.P, atom.Div, atom.Section, atom.Article, atom.Main, atom.Header, atom.Footer,
		atom.Nav, atom.Aside, atom.Figure, atom.Figcaption, atom.Form, atom.Fieldset, atom.Details, atom.Summary:
		c.blockBreak()
		c.children(n)
		c.blockBreak()
	case atom.Br:
		c.b.WriteString("  \n")
	case atom.Hr:
		c.blockBreak()
		c.b.WriteString(c.pfx() + "---")
		c.blockBreak()
	case atom.Strong, atom.B:
		if t := c.inline(n); t != "" {
			c.text("**" + t + "**")
		}
	case atom.Em, atom.I:
		if t := c.inline(n); t != "" {
			c.text("*" + t + "*")
		}
	case atom.Del, atom.S:
		if t := c.inline(n); t != "" {
			c.text("~~" + t + "~~")
		}
	case atom.Code:
		if c.inPre {
			c.children(n)
			return
		}
		if t := c.inline(n); t != "" {
			c.text("`" + t + "`")
		}
	case atom.Pre:
		c.blockBreak()
		var sb strings.Builder
		var collect func(*html.Node)
		collect = func(x *html.Node) {
			if x.Type == html.TextNode {
				sb.WriteString(x.Data)
			}
			if x.Type == html.ElementNode && x.DataAtom == atom.Br {
				sb.WriteString("\n")
			}
			for ch := x.FirstChild; ch != nil; ch = ch.NextSibling {
				collect(ch)
			}
		}
		collect(n)
		lang := ""
		if code := firstChild(n, atom.Code); code != nil {
			for _, cl := range strings.Fields(attr(code, "class")) {
				if strings.HasPrefix(cl, "language-") {
					lang = strings.TrimPrefix(cl, "language-")
				}
			}
		}
		c.b.WriteString(c.pfx() + "```" + lang + "\n")
		c.inPre = true
		c.text(strings.TrimRight(sb.String(), "\n"))
		c.inPre = false
		c.b.WriteString("\n" + c.pfx() + "```")
		c.blockBreak()
	case atom.A:
		t := c.inline(n)
		href := attr(n, "href")
		switch {
		case t == "":
		case href == "" || strings.HasPrefix(href, "javascript:"):
			c.text(t)
		default:
			c.text("[" + t + "](" + href + ")")
		}
	case atom.Img:
		if src := attr(n, "src"); src != "" {
			c.text("![" + attr(n, "alt") + "](" + src + ")")
		}
	case atom.Ul, atom.Ol:
		c.lineBreak()
		if len(c.list) == 0 {
			c.blockBreak()
		}
		c.list = append(c.list, &mdList{ordered: n.DataAtom == atom.Ol})
		c.children(n)
		c.list = c.list[:len(c.list)-1]
		if len(c.list) == 0 {
			c.blockBreak()
		}
	case atom.Li:
		c.lineBreak()
		marker := "- "
		if l := c.currentList(); l != nil && l.ordered {
			l.n++
			marker = fmt.Sprintf("%d. ", l.n)
		}
		c.b.WriteString(c.pfx() + marker)
		c.prefix = append(c.prefix, strings.Repeat(" ", len(marker)))
		start := c.b.Len()
		c.children(n)
		c.prefix = c.prefix[:len(c.prefix)-1]
		if c.b.Len() == start {
			c.b.WriteString("")
		}
		c.lineBreak()
	case atom.Blockquote:
		c.blockBreak()
		c.prefix = append(c.prefix, "> ")
		c.children(n)
		c.prefix = c.prefix[:len(c.prefix)-1]
		c.blockBreak()
	case atom.Table:
		c.blockBreak()
		c.table(n)
		c.blockBreak()
	default:
		c.children(n)
	}
}

func (c *mdConverter) currentList() *mdList {
	if len(c.list) == 0 {
		return nil
	}
	return c.list[len(c.list)-1]
}

func firstChild(n *html.Node, a atom.Atom) *html.Node {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type == html.ElementNode && ch.DataAtom == a {
			return ch
		}
	}
	return nil
}

func collectRows(n *html.Node, rows *[]*html.Node) {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type != html.ElementNode {
			continue
		}
		if ch.DataAtom == atom.Tr {
			*rows = append(*rows, ch)
		} else if ch.DataAtom != atom.Table {
			collectRows(ch, rows)
		}
	}
}

func (c *mdConverter) table(n *html.Node) {
	var rows []*html.Node
	collectRows(n, &rows)
	var grid [][]string
	width := 0
	for _, r := range rows {
		var cells []string
		for ch := r.FirstChild; ch != nil; ch = ch.NextSibling {
			if ch.Type == html.ElementNode && (ch.DataAtom == atom.Td || ch.DataAtom == atom.Th) {
				cells = append(cells, strings.ReplaceAll(c.inline(ch), "|", `\|`))
			}
		}
		if len(cells) > width {
			width = len(cells)
		}
		grid = append(grid, cells)
	}
	if width == 0 {
		return
	}
	for i, cells := range grid {
		for len(cells) < width {
			cells = append(cells, "")
		}
		c.b.WriteString(c.pfx() + "| " + strings.Join(cells, " | ") + " |\n")
		if i == 0 {
			c.b.WriteString(c.pfx() + "|" + strings.Repeat(" --- |", width) + "\n")
		}
	}
}
