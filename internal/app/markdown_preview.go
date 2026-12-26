package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/egoist/mygo/ui/richtext"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"mte/internal/pathutil"
	"mte/internal/workspace"
)

const (
	remoteImageTimeout    = 10 * time.Second
	maxRemoteImageHops    = 5
	maxMarkdownImageDim   = 1e5
	maxHTMLNestDepth      = 4
	defaultDetailsSummary = "Details"
)

var (
	errRemoteImagesBlocked = errors.New("remote images blocked in untrusted workspace")
	errRemoteImageHost     = errors.New("remote image address not allowed")
	cgnatPrefix            = netip.MustParsePrefix("100.64.0.0/10")
	markdownHTTPClient     = newSafeRemoteImageClient()
)

type safeRemoteImageRoundTripper struct {
	direct *http.Transport
	proxy  *http.Transport
}

func (rt *safeRemoteImageRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := validateRemoteImageURL(req.URL); err != nil {
		return nil, err
	}
	if proxyURL, err := http.ProxyFromEnvironment(req); err == nil && proxyURL != nil {
		return rt.proxy.RoundTrip(req)
	}
	return rt.direct.RoundTrip(req)
}

func newSafeRemoteImageClient() *http.Client {
	dialer := &net.Dialer{Timeout: remoteImageTimeout}
	direct := &http.Transport{
		Proxy:               nil,
		DialContext:         safeRemoteImageDialContext(dialer),
		ForceAttemptHTTP2:   true,
		MaxIdleConns:        16,
		IdleConnTimeout:     30 * time.Second,
		TLSHandshakeTimeout: remoteImageTimeout,
	}
	proxy := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		DialContext:         dialer.DialContext,
		ForceAttemptHTTP2:   true,
		MaxIdleConns:        16,
		IdleConnTimeout:     30 * time.Second,
		TLSHandshakeTimeout: remoteImageTimeout,
	}
	return &http.Client{
		Timeout:   remoteImageTimeout,
		Transport: &safeRemoteImageRoundTripper{direct: direct, proxy: proxy},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRemoteImageHops {
				return errors.New("too many redirects")
			}
			return validateRemoteImageURL(req.URL)
		},
	}
}

func validateRemoteImageURL(u *url.URL) error {
	if u == nil {
		return errRemoteImageHost
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return errRemoteImageHost
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return errRemoteImageHost
	}
	if ip := net.ParseIP(host); ip != nil && isBlockedRemoteImageIP(ip) {
		return errRemoteImageHost
	}
	return nil
}

func isBlockedRemoteImageIP(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	return !addr.IsValid() ||
		addr.IsLoopback() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsInterfaceLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() ||
		addr.IsPrivate() ||
		cgnatPrefix.Contains(addr)
}

func safeRemoteImageDialContext(dialer *net.Dialer) func(ctx context.Context, network, address string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil || host == "" || port == "" {
			return nil, errRemoteImageHost
		}
		if ip := net.ParseIP(host); ip != nil {
			if isBlockedRemoteImageIP(ip) {
				return nil, errRemoteImageHost
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil || len(ips) == 0 {
			return nil, errRemoteImageHost
		}
		var allowed []net.IP
		for _, ipAddr := range ips {
			if isBlockedRemoteImageIP(ipAddr.IP) {
				return nil, errRemoteImageHost
			}
			allowed = append(allowed, ipAddr.IP)
		}
		var lastErr error
		for _, ip := range allowed {
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, errRemoteImageHost
	}
}

type markdownImageCache struct {
	ctx             context.Context
	root            string
	dir             string
	client          *http.Client
	allowRemote     bool
	onRemoteBlocked func()

	mu       sync.Mutex
	loaded   map[string]ui.ImageSource
	inflight map[string]*imageFetch
}

type imageFetch struct {
	done chan struct{}
	src  ui.ImageSource
	err  error
}

func newMarkdownImageCache(ctx context.Context, root, dir string) *markdownImageCache {
	if rel, err := filepath.Rel(root, dir); err != nil || !filepath.IsLocal(rel) {
		root = dir
	}
	return &markdownImageCache{
		ctx:         ctx,
		root:        root,
		dir:         dir,
		client:      markdownHTTPClient,
		allowRemote: true,
		loaded:      make(map[string]ui.ImageSource),
		inflight:    make(map[string]*imageFetch),
	}
}

func (c *markdownImageCache) cacheKey(dest string) (key string, kind string, localPath string, ok bool) {
	if strings.HasPrefix(dest, "data:") {
		return dest, "data", "", true
	}
	u, err := url.Parse(dest)
	if err != nil {
		return "", "", "", false
	}
	scheme := strings.ToLower(u.Scheme)
	switch {
	case (scheme == "http" || scheme == "https") && u.Host != "":
		return dest, "remote", "", true
	case scheme == "" && u.Host == "" && u.Path != "" && !filepath.IsAbs(u.Path) && isImagePath(u.Path):
		path := filepath.Join(c.dir, filepath.FromSlash(u.Path))
		return path, "local", path, true
	default:
		return "", "", "", false
	}
}

func (c *markdownImageCache) peek(dest string) ui.ImageSource {
	key, _, _, ok := c.cacheKey(dest)
	if !ok {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.loaded[key]
}

func (c *markdownImageCache) load(dest string) (ui.ImageSource, error) {
	key, kind, localPath, ok := c.cacheKey(dest)
	if !ok {
		return nil, os.ErrNotExist
	}
	if err := c.ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	if src := c.loaded[key]; src != nil {
		c.mu.Unlock()
		return src, nil
	}
	if call := c.inflight[key]; call != nil {
		c.mu.Unlock()
		select {
		case <-call.done:
			return call.src, call.err
		case <-c.ctx.Done():
			return nil, c.ctx.Err()
		}
	}
	call := &imageFetch{done: make(chan struct{})}
	c.inflight[key] = call
	c.mu.Unlock()

	var (
		src ui.ImageSource
		err error
	)
	switch kind {
	case "local":
		var img *imagePreview
		img, err = readWorkspaceImage(c.root, localPath)
		if err == nil {
			src = img.src
		}
	case "remote":
		src, err = c.fetchRemote(dest)
	case "data":
		src, err = decodeDataURIImage(dest)
	}

	c.mu.Lock()
	if err == nil && src != nil {
		c.loaded[key] = src
	}
	delete(c.inflight, key)
	call.src, call.err = src, err
	close(call.done)
	c.mu.Unlock()
	return src, err
}

func (c *markdownImageCache) fetchRemote(dest string) (ui.ImageSource, error) {
	if !c.allowRemote {
		if c.onRemoteBlocked != nil {
			c.onRemoteBlocked()
		}
		return nil, errRemoteImagesBlocked
	}
	req, err := http.NewRequestWithContext(c.ctx, http.MethodGet, dest, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "image/svg+xml,image/*;q=0.8,*/*;q=0.5")
	req.Header.Set("User-Agent", "MTE")
	client := c.client
	if client == nil {
		client = markdownHTTPClient
	}
	if client == markdownHTTPClient {
		if err := validateRemoteImageURL(req.URL); err != nil {
			return nil, err
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, os.ErrNotExist
	}
	if resp.ContentLength > maxRemoteImageBytes {
		return nil, os.ErrNotExist
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxRemoteImageBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > maxRemoteImageBytes {
		return nil, os.ErrNotExist
	}
	u, _ := url.Parse(dest)
	path := ""
	if u != nil {
		path = u.Path
	}
	return decodeMarkdownImage(path, resp.Header.Get("Content-Type"), data)
}

func decodeDataURIImage(uri string) (ui.ImageSource, error) {
	rest, ok := strings.CutPrefix(uri, "data:")
	if !ok {
		return nil, os.ErrNotExist
	}
	meta, payload, ok := strings.Cut(rest, ",")
	if !ok {
		return nil, os.ErrNotExist
	}
	lowerMeta := strings.ToLower(meta)
	if !strings.HasPrefix(lowerMeta, "image/") {
		return nil, os.ErrNotExist
	}
	// Reject oversized inline payloads before allocating decoded buffers.
	if len(payload) > maxDataURIImageBytes*3 {
		return nil, os.ErrNotExist
	}
	var (
		data []byte
		err  error
	)
	if strings.HasSuffix(lowerMeta, ";base64") {
		data, err = base64.StdEncoding.DecodeString(payload)
	} else {
		var unescaped string
		unescaped, err = url.PathUnescape(payload)
		data = []byte(unescaped)
	}
	if err != nil || len(data) == 0 || len(data) > maxDataURIImageBytes {
		return nil, os.ErrNotExist
	}
	contentType, _, _ := strings.Cut(meta, ";")
	return decodeMarkdownImage("", contentType, data)
}

func decodeMarkdownImage(path, contentType string, data []byte) (ui.ImageSource, error) {
	if isSVG(path) || strings.Contains(strings.ToLower(contentType), "svg") || looksLikeSVG(data) {
		img, err := decodeImagePreview("image.svg", data)
		if err != nil {
			return nil, err
		}
		return img.src, nil
	}
	img, err := decodeImagePreview("image.bin", data)
	if err != nil {
		return nil, err
	}
	return img.src, nil
}

func looksLikeSVG(data []byte) bool {
	s := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	s = bytes.TrimSpace(s)
	if len(s) == 0 || s[0] != '<' {
		return false
	}
	sample := s
	if len(sample) > 512 {
		sample = sample[:512]
	}
	lower := bytes.ToLower(sample)
	return bytes.HasPrefix(lower, []byte("<svg")) ||
		((bytes.HasPrefix(lower, []byte("<?xml")) || bytes.HasPrefix(lower, []byte("<!doctype")) || bytes.HasPrefix(lower, []byte("<!--"))) &&
			bytes.Contains(lower, []byte("<svg")))
}

func (a *app) openMarkdownLink(c *ui.Context, d *document, md **markdown.ViewElement, dest string) {
	dest = strings.TrimSpace(dest)
	if dest == "" {
		return
	}
	if strings.HasPrefix(dest, "#") {
		if md != nil && *md != nil {
			(*md).ScrollToAnchor(dest)
		}
		return
	}
	if ui.SafeToOpen(dest) {
		c.OpenURL(dest)
		return
	}
	target, anchor, ok := resolveMarkdownFileLink(a.root.Peek(), filepath.Dir(d.path), dest)
	if !ok {
		return
	}
	if pathutil.Same(target, d.path) {
		if anchor != "" && md != nil && *md != nil {
			(*md).ScrollToAnchor(anchor)
		}
		return
	}
	a.showFile(target, fileOpen{render: isMarkdown(target)})
}

func resolveMarkdownFileLink(root, dir, dest string) (target, anchor string, ok bool) {
	u, err := url.Parse(dest)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Path == "" || filepath.IsAbs(u.Path) {
		return "", "", false
	}
	if rel, err := filepath.Rel(root, dir); err != nil || !filepath.IsLocal(rel) {
		root = dir
	}
	path := filepath.Clean(filepath.Join(dir, filepath.FromSlash(u.Path)))
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", "", false
	}
	if err := workspace.CheckEntry(root, workspace.Entry{Path: rel}); err != nil {
		return "", "", false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", "", false
	}
	return path, u.Fragment, true
}

func toggleMarkdownTask(d *document, line int, checked bool) {
	if d == nil || d.edit == nil || line < 1 || line > d.edit.Buffer.LineCount() {
		return
	}
	text := d.edit.Buffer.Line(line - 1)
	col := taskMarkerColumn(text)
	if col < 0 {
		return
	}
	start := d.edit.Buffer.Offset(editor.Pos{Line: line - 1, Col: col})
	mark := "[ ]"
	if checked {
		mark = "[x]"
	}
	if d.edit.Buffer.Slice(start, start+3) == mark {
		return
	}
	d.edit.Buffer.Edit(editor.Edit{Start: start, End: start + 3, Text: mark})
}

func taskMarkerColumn(line string) int {
	i := 0
	for i < len(line) {
		switch line[i] {
		case ' ', '\t', '>':
			i++
		default:
			goto marker
		}
	}
marker:
	if i >= len(line) {
		return -1
	}
	switch line[i] {
	case '-', '*', '+':
		i++
	default:
		start := i
		for i < len(line) && line[i] >= '0' && line[i] <= '9' {
			i++
		}
		if i == start || i >= len(line) || (line[i] != '.' && line[i] != ')') {
			return -1
		}
		i++
	}
	spaces := 0
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
		spaces++
	}
	if spaces == 0 || i+3 > len(line) || line[i] != '[' || line[i+2] != ']' {
		return -1
	}
	switch line[i+1] {
	case ' ', 'x', 'X':
		return i
	default:
		return -1
	}
}

type markdownImageItem struct {
	src      string
	darkSrc  string
	lightSrc string
	alt      string
	title    string
	href     string
	width    float32
	height   float32
}

type markdownImageRow struct {
	items []markdownImageItem
}

func markdownImageParagraph(d *parser.Document, block int) ([]markdownImageRow, bool) {
	if d.Block(block).Kind != parser.Paragraph {
		return nil, false
	}
	in := d.Inlines(block)
	var (
		rows    []markdownImageRow
		cur     []markdownImageItem
		total   int
		hasLink bool
	)
	flush := func() {
		if len(cur) > 0 {
			rows = append(rows, markdownImageRow{items: cur})
			cur = nil
		}
	}
	for k := 0; k < len(in); k = in[k].Next {
		n := &in[k]
		switch n.Kind {
		case parser.Image:
			cur = append(cur, markdownImageItem{
				src:   n.Dest,
				alt:   parser.PlainText(in[k+1 : n.Next]),
				title: n.Title,
			})
			total++
		case parser.Link:
			img, ok := linkSingleImage(in, k+1, n.Next)
			if !ok {
				return nil, false
			}
			img.href = n.Dest
			if img.title == "" {
				img.title = n.Title
			}
			cur = append(cur, img)
			total++
			hasLink = true
		case parser.SoftBreak:
		case parser.LineBreak:
			flush()
		case parser.Text:
			if strings.TrimSpace(n.Text) != "" {
				return nil, false
			}
		default:
			return nil, false
		}
	}
	flush()
	if total == 0 || (total == 1 && !hasLink) {
		return nil, false
	}
	return rows, true
}

func linkSingleImage(in []parser.Inline, from, to int) (markdownImageItem, bool) {
	var (
		item  markdownImageItem
		found bool
	)
	for k := from; k < to; k = in[k].Next {
		n := &in[k]
		switch n.Kind {
		case parser.Image:
			if found {
				return markdownImageItem{}, false
			}
			item = markdownImageItem{
				src:   n.Dest,
				alt:   parser.PlainText(in[k+1 : n.Next]),
				title: n.Title,
			}
			found = true
		case parser.SoftBreak, parser.LineBreak:
		case parser.Text:
			if strings.TrimSpace(n.Text) != "" {
				return markdownImageItem{}, false
			}
		default:
			return markdownImageItem{}, false
		}
	}
	return item, found
}

type markdownHTMLRenderer struct {
	app    *app
	cache  *markdownImageCache
	inner  *markdown.Options
	onLink func(string)
	depth  int
}

func (r *markdownHTMLRenderer) nestedOptions() *markdown.Options {
	nested := &markdown.Options{
		Theme:          r.inner.Theme,
		Extensions:     r.inner.Extensions,
		LoadImage:      r.inner.LoadImage,
		OnLink:         r.inner.OnLink,
		ShareSelection: true,
	}
	if r.depth+1 >= maxHTMLNestDepth {
		return nested
	}
	child := &markdownHTMLRenderer{
		app:    r.app,
		cache:  r.cache,
		inner:  nested,
		onLink: r.onLink,
		depth:  r.depth + 1,
	}
	nested.HTML = child.renderFragment
	nested.Block = child.renderBlock
	return nested
}

func (r *markdownHTMLRenderer) renderBlock(d *parser.Document, i int) bool {
	b := d.Block(i)
	if b.Kind == parser.Frontmatter {
		r.renderFrontmatter(b.Info(), strings.TrimRight(d.Lines(i), "\n"))
		return true
	}
	if insideDetailsSpan(d, i) {
		return true
	}
	if _, summary, body, initiallyOpen, ok := detailsSpan(d, i); ok {
		r.renderDetailsBlock(summary, body, initiallyOpen)
		return true
	}
	rows, ok := markdownImageParagraph(d, i)
	if !ok {
		return false
	}
	r.renderImageRows(rows, richtext.AlignStart)
	return true
}

func (r *markdownHTMLRenderer) renderFrontmatter(lang, content string) {
	open := ui.NewSignal(false)
	nested := r.nestedOptions()
	code := fencedMarkdownCode(lang, content)
	ui.Column().Style(s.Width(s.Fill), s.Padding(6, 10), s.Radius(6), s.BorderWidth(1), r.app.border(tpLine),
		r.app.bg(tpElevatedBG)).Children(func() {
		ui.Collapsible("Front Matter", open, func() {
			if strings.TrimSpace(content) == "" {
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Padding(8, 0, 2, 0)).Children(func() {
				markdown.View(code, nested).Style(s.Width(s.Fill))
			})
		})
	})
}

func fencedMarkdownCode(lang, content string) string {
	longest, run := 0, 0
	for i := range len(content) {
		if content[i] == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", max(3, longest+1))
	return fence + strings.TrimSpace(lang) + "\n" + content + "\n" + fence
}

func detailsSpan(d *parser.Document, start int) (end int, summary, body string, initiallyOpen, ok bool) {
	b := d.Block(start)
	if b.Kind != parser.HTMLBlock {
		return 0, "", "", false, false
	}
	openText := d.Lines(start)
	openCount := countHTMLTag(openText, "details", false)
	closeCount := countHTMLTag(openText, "details", true)
	if openCount == 0 || openCount <= closeCount {
		return 0, "", "", false, false
	}
	parentNext := d.Block(b.Parent).Next
	depth := openCount - closeCount
	end = -1
	for j := b.Next; j < parentNext; j = d.Block(j).Next {
		if d.Block(j).Kind != parser.HTMLBlock {
			continue
		}
		txt := d.Lines(j)
		depth += countHTMLTag(txt, "details", false)
		depth -= countHTMLTag(txt, "details", true)
		if depth <= 0 {
			end = j
			break
		}
	}
	if end < 0 {
		return 0, "", "", false, false
	}
	src := d.Source()[b.Start:d.Block(end).End]
	summary, body, initiallyOpen, ok = splitDetailsMarkup(src)
	if !ok {
		return 0, "", "", false, false
	}
	return end, summary, body, initiallyOpen, true
}

func insideDetailsSpan(d *parser.Document, target int) bool {
	parent := d.Block(target).Parent
	for j := parent + 1; j < target; j = d.Block(j).Next {
		if end, _, _, _, ok := detailsSpan(d, j); ok && target <= end {
			return true
		}
	}
	return false
}

func countHTMLTag(s, tag string, closing bool) int {
	lower := strings.ToLower(s)
	needle := "<" + tag
	if closing {
		needle = "</" + tag
	}
	count := 0
	for off := 0; off < len(lower); {
		idx := strings.Index(lower[off:], needle)
		if idx < 0 {
			break
		}
		pos := off + idx + len(needle)
		if pos < len(lower) {
			ch := lower[pos]
			if ch == '>' || ch == '/' || ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
				count++
			}
		}
		off = pos
	}
	return count
}

func splitDetailsMarkup(raw string) (summary, body string, initiallyOpen, ok bool) {
	lower := strings.ToLower(raw)
	openStart := strings.Index(lower, "<details")
	if openStart < 0 {
		return "", "", false, false
	}
	openEndRel := strings.IndexByte(raw[openStart:], '>')
	if openEndRel < 0 {
		return "", "", false, false
	}
	openTag := raw[openStart : openStart+openEndRel+1]
	closeStart := strings.LastIndex(lower, "</details")
	if closeStart < openStart+openEndRel+1 {
		return "", "", false, false
	}
	// Check whether <details> has an open attribute.
	if nodes, err := xhtml.ParseFragment(strings.NewReader(openTag+"</details>"), &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Body, Data: "body"}); err == nil && len(nodes) > 0 {
		_, initiallyOpen = htmlAttrVal(nodes[0], "open")
	}
	inner := raw[openStart+openEndRel+1 : closeStart]
	summary = defaultDetailsSummary
	innerLower := strings.ToLower(inner)
	if sStart := strings.Index(innerLower, "<summary"); sStart >= 0 {
		if sTagEnd := strings.IndexByte(inner[sStart:], '>'); sTagEnd >= 0 {
			if sClose := strings.Index(innerLower[sStart+sTagEnd+1:], "</summary>"); sClose >= 0 {
				rawSummary := inner[sStart+sTagEnd+1 : sStart+sTagEnd+1+sClose]
				if nodes, err := xhtml.ParseFragment(strings.NewReader(rawSummary), &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Body, Data: "body"}); err == nil {
					var b strings.Builder
					for _, n := range nodes {
						b.WriteString(nodePlainText(n))
					}
					if txt := strings.TrimSpace(b.String()); txt != "" {
						summary = txt
					}
				}
				inner = inner[:sStart] + inner[sStart+sTagEnd+1+sClose+len("</summary>"):]
			}
		}
	}
	return summary, strings.TrimSpace(inner), initiallyOpen, true
}

func (r *markdownHTMLRenderer) renderFragment(fragment string) {
	body := &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Body, Data: "body"}
	nodes, err := xhtml.ParseFragment(strings.NewReader(fragment), body)
	if err != nil {
		r.renderFallback(fragment, richtext.AlignStart)
		return
	}
	r.renderNodes(nodes, richtext.AlignStart)
}

func (r *markdownHTMLRenderer) renderNodes(nodes []*xhtml.Node, align richtext.Alignment) {
	var inlineBuf []*xhtml.Node
	flushInline := func() {
		if len(inlineBuf) == 0 {
			return
		}
		if rows, ok := extractHTMLImageRows(inlineBuf); ok {
			r.renderImageRows(rows, align)
		} else if htmlSrc := renderHTMLNodes(inlineBuf); strings.TrimSpace(htmlSrc) != "" {
			r.renderFallback(htmlSrc, align)
		}
		inlineBuf = inlineBuf[:0]
	}
	for _, n := range nodes {
		if n.Type == xhtml.CommentNode {
			continue
		}
		if n.Type == xhtml.ElementNode {
			switch n.DataAtom {
			case atom.Script, atom.Style, atom.Head, atom.Title, atom.Template, atom.Noscript:
				continue
			}
			if isHTMLBlockElement(n.DataAtom) {
				flushInline()
				r.renderBlockNode(n, align)
				continue
			}
		}
		if n.Type == xhtml.TextNode && strings.TrimSpace(n.Data) == "" && len(inlineBuf) == 0 {
			continue
		}
		inlineBuf = append(inlineBuf, n)
	}
	flushInline()
}

func (r *markdownHTMLRenderer) renderBlockNode(n *xhtml.Node, inherited richtext.Alignment) {
	align := nodeAlignment(n, inherited)
	switch n.DataAtom {
	case atom.Details:
		r.renderDetails(n)
		return
	case atom.Table:
		if mdTable, ok := htmlTableToMarkdown(n); ok {
			block := markdown.View(mdTable, r.nestedOptions())
			applyBlockAlignment(block.Element, align)
			return
		}
	case atom.Hr:
		ui.Box().Style(s.Width(s.Fill), s.Height(1), r.app.bg(tpLine))
		return
	}
	if rows, ok := extractHTMLImageRows(childNodes(n)); ok {
		r.renderImageRows(rows, align)
		return
	}
	if hasChildBlockElement(n) {
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			r.renderNodes(childNodes(n), align)
		})
		return
	}
	r.renderFallback(renderHTMLNode(n), align)
}

func (r *markdownHTMLRenderer) renderDetails(n *xhtml.Node) {
	_, initiallyOpen := htmlAttrVal(n, "open")
	summary := defaultDetailsSummary
	var bodyNodes []*xhtml.Node
	foundSummary := false
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if !foundSummary && c.Type == xhtml.ElementNode && c.DataAtom == atom.Summary {
			if txt := strings.TrimSpace(nodePlainText(c)); txt != "" {
				summary = txt
			}
			foundSummary = true
			continue
		}
		bodyNodes = append(bodyNodes, c)
	}
	r.renderDetailsBlock(summary, strings.TrimSpace(renderDetailsBody(bodyNodes)), initiallyOpen)
}

func (r *markdownHTMLRenderer) renderDetailsBlock(summary, bodySrc string, initiallyOpen bool) {
	open := ui.NewSignal(initiallyOpen)
	nested := r.nestedOptions()
	ui.Column().Style(s.Width(s.Fill), s.Padding(6, 10), s.Radius(6), s.BorderWidth(1), r.app.border(tpLine),
		r.app.bg(tpElevatedBG)).Children(func() {
		ui.Collapsible(summary, open, func() {
			if bodySrc == "" {
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Padding(8, 0, 2, 0)).Children(func() {
				markdown.View(bodySrc, nested).Style(s.Width(s.Fill))
			})
		})
	})
}

func (r *markdownHTMLRenderer) renderFallback(fragment string, align richtext.Alignment) {
	text := richtext.ParseHTML(fragment)
	if text.Len() == 0 {
		return
	}
	if align == richtext.AlignStart {
		align = text.ParagraphStyleAt(0).Align
	}
	block := markdown.View(text.Markdown(), r.nestedOptions())
	applyBlockAlignment(block.Element, align)
	if img := text.AttributesAt(0).Attachment; text.Len() == 1 && img != nil && img.Width > 0 {
		block.Style(s.Width(img.Width), s.MaxWidth(s.Percent(100)))
	}
}

func applyBlockAlignment(el ui.Element, align richtext.Alignment) {
	switch align {
	case richtext.AlignCenter:
		el.Style(s.AlignSelf(s.Center), s.TextAlign(s.Center))
	case richtext.AlignEnd:
		el.Style(s.AlignSelf(s.End), s.TextAlign(s.End))
	}
}

func (r *markdownHTMLRenderer) renderImageRows(rows []markdownImageRow, align richtext.Alignment) {
	justify := s.Start
	switch align {
	case richtext.AlignCenter:
		justify = s.Center
	case richtext.AlignEnd:
		justify = s.End
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		for _, row := range rows {
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6), s.Align(s.Center), s.Justify(justify)).Children(func() {
				for _, item := range row.items {
					r.renderImageItem(item)
				}
			})
		}
	})
}

func pickImageSrc(dark bool, item markdownImageItem) string {
	if dark && item.darkSrc != "" {
		return item.darkSrc
	}
	if !dark && item.lightSrc != "" {
		return item.lightSrc
	}
	return item.src
}

func (r *markdownHTMLRenderer) renderImageItem(item markdownImageItem) {
	c := ui.Current()
	hasSchemeSources := item.darkSrc != "" || item.lightSrc != ""
	initialURL := item.src
	if hasSchemeSources {
		dark := ui.Untrack(func() bool { return c.Theme().Dark })
		initialURL = pickImageSrc(dark, item)
	}
	src := ui.NewSignal[ui.ImageSource](r.cache.peek(initialURL))
	var loadGen uint64
	alive := true
	ui.OnCleanup(func() { alive = false })
	startLoad := func(dest string) {
		if dest == "" {
			src.Set(nil)
			return
		}
		if cached := r.cache.peek(dest); cached != nil {
			src.Set(cached)
			return
		}
		loadGen++
		gen := loadGen
		go func() {
			loaded, err := r.cache.load(dest)
			if err != nil || loaded == nil {
				return
			}
			c.Post(func() {
				if alive && gen == loadGen {
					src.Set(loaded)
				}
			})
		}()
	}
	if src.Peek() == nil && initialURL != "" {
		startLoad(initialURL)
	}
	if hasSchemeSources {
		ui.Watch(func() string {
			if r.app != nil {
				_ = r.app.pref(colorTheme)
			}
			return pickImageSrc(c.Theme().Dark, item)
		}, func(next, prev string) {
			if next != prev {
				startLoad(next)
			}
		})
	}

	renderContent := func() {
		ui.Show(func() bool { return src.Get() != nil }, func() {
			shown := func() ui.ImageSource {
				if v := src.Get(); v != nil {
					return v
				}
				return src.Peek()
			}
			img := ui.Image(shown).Fit(ui.Contain).Label(item.alt)
			img.Style(s.MaxWidth(s.Percent(100)), s.Radius(3), s.Dynamic(func() s.Attr {
				w, h := imageSourceSize(shown())
				switch {
				case item.width > 0 && item.height > 0:
					return s.Of(s.Width(item.width), s.Height(s.Auto), s.AspectRatio(item.width/item.height))
				case item.width > 0 && w > 0 && h > 0:
					return s.Of(s.Width(item.width), s.Height(s.Auto), s.AspectRatio(w/h))
				case item.width > 0:
					return s.Width(item.width)
				case item.height > 0 && w > 0 && h > 0:
					return s.Of(s.Width(item.height*(w/h)), s.Height(s.Auto), s.AspectRatio(w/h))
				case item.height > 0:
					return s.Height(item.height)
				case w > 0 && h > 0:
					return s.Of(s.Height(s.Auto), s.AspectRatio(w/h))
				default:
					return s.Of()
				}
			}))
			if item.href == "" && item.title != "" {
				img.Tooltip(item.title)
			}
		}, func() {
			label := item.alt
			if label == "" {
				label = "image"
			}
			pill := ui.Row().Role(ui.RoleImage).Label(item.alt).Style(
				s.Padding(3, 8), s.Radius(4), r.app.bg(tpElevatedBG),
				s.BorderWidth(1), r.app.border(tpLine),
			)
			pill.Children(func() {
				ui.Text(label).Style(s.TextColor(muted), s.FontSize(12.5))
			})
		})
	}

	if item.href != "" && r.onLink != nil {
		tip := item.title
		if tip == "" {
			tip = item.href
		}
		wrap := ui.Box().Style(s.Cursor(s.CursorPointer), s.MaxWidth(s.Percent(100))).
			Tooltip(tip).
			OnClick(func() { r.onLink(item.href) })
		wrap.Children(renderContent)
		return
	}
	renderContent()
}

func imageSourceSize(src ui.ImageSource) (float32, float32) {
	switch img := src.(type) {
	case *ui.Bitmap:
		w, h := img.Size()
		return float32(w), float32(h)
	case *ui.SVG:
		return img.Size()
	default:
		return 0, 0
	}
}

func extractHTMLImageRows(nodes []*xhtml.Node) ([]markdownImageRow, bool) {
	var (
		rows  []markdownImageRow
		cur   []markdownImageItem
		total int
	)
	flush := func() {
		if len(cur) > 0 {
			rows = append(rows, markdownImageRow{items: cur})
			cur = nil
		}
	}
	for _, n := range nodes {
		switch n.Type {
		case xhtml.CommentNode:
			continue
		case xhtml.TextNode:
			if strings.TrimSpace(n.Data) != "" {
				return nil, false
			}
		case xhtml.ElementNode:
			switch n.DataAtom {
			case atom.Br:
				flush()
			case atom.Img:
				item, ok := htmlImgItem(n)
				if !ok {
					return nil, false
				}
				cur = append(cur, item)
				total++
			case atom.Picture:
				item, ok := htmlPictureItem(n)
				if !ok {
					return nil, false
				}
				cur = append(cur, item)
				total++
			case atom.A:
				item, ok := htmlLinkedImageItem(n)
				if !ok {
					return nil, false
				}
				cur = append(cur, item)
				total++
			default:
				return nil, false
			}
		default:
			return nil, false
		}
	}
	flush()
	if total == 0 {
		return nil, false
	}
	return rows, true
}

func htmlImgItem(n *xhtml.Node) (markdownImageItem, bool) {
	src, _ := htmlAttrVal(n, "src")
	alt, _ := htmlAttrVal(n, "alt")
	title, _ := htmlAttrVal(n, "title")
	wStr, _ := htmlAttrVal(n, "width")
	hStr, _ := htmlAttrVal(n, "height")
	if src == "" && alt == "" {
		return markdownImageItem{}, false
	}
	return markdownImageItem{
		src:    strings.TrimSpace(src),
		alt:    alt,
		title:  title,
		width:  parseHTMLDimension(wStr),
		height: parseHTMLDimension(hStr),
	}, true
}

func htmlPictureItem(n *xhtml.Node) (markdownImageItem, bool) {
	var (
		item              markdownImageItem
		foundImg          bool
		darkSrc, lightSrc string
	)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch c.Type {
		case xhtml.CommentNode:
			continue
		case xhtml.TextNode:
			if strings.TrimSpace(c.Data) != "" {
				return markdownImageItem{}, false
			}
		case xhtml.ElementNode:
			switch c.DataAtom {
			case atom.Source:
				media, _ := htmlAttrVal(c, "media")
				srcset, _ := htmlAttrVal(c, "srcset")
				candidate := firstSrcsetURL(srcset)
				if candidate == "" {
					continue
				}
				lowerMedia := strings.ToLower(media)
				if strings.Contains(lowerMedia, "prefers-color-scheme") {
					if strings.Contains(lowerMedia, "dark") && darkSrc == "" {
						darkSrc = candidate
					} else if strings.Contains(lowerMedia, "light") && lightSrc == "" {
						lightSrc = candidate
					}
				}
			case atom.Img:
				if foundImg {
					return markdownImageItem{}, false
				}
				var ok bool
				item, ok = htmlImgItem(c)
				if !ok {
					return markdownImageItem{}, false
				}
				foundImg = true
			default:
				return markdownImageItem{}, false
			}
		default:
			return markdownImageItem{}, false
		}
	}
	if !foundImg {
		return markdownImageItem{}, false
	}
	item.darkSrc, item.lightSrc = darkSrc, lightSrc
	return item, true
}

func htmlLinkedImageItem(aNode *xhtml.Node) (markdownImageItem, bool) {
	href, _ := htmlAttrVal(aNode, "href")
	linkTitle, _ := htmlAttrVal(aNode, "title")
	var (
		item  markdownImageItem
		found bool
	)
	for c := aNode.FirstChild; c != nil; c = c.NextSibling {
		switch c.Type {
		case xhtml.CommentNode:
			continue
		case xhtml.TextNode:
			if strings.TrimSpace(c.Data) != "" {
				return markdownImageItem{}, false
			}
		case xhtml.ElementNode:
			if found {
				return markdownImageItem{}, false
			}
			var ok bool
			switch c.DataAtom {
			case atom.Img:
				item, ok = htmlImgItem(c)
			case atom.Picture:
				item, ok = htmlPictureItem(c)
			default:
				return markdownImageItem{}, false
			}
			if !ok {
				return markdownImageItem{}, false
			}
			found = true
		default:
			return markdownImageItem{}, false
		}
	}
	if !found {
		return markdownImageItem{}, false
	}
	item.href = safeHTMLHref(href)
	if item.title == "" {
		item.title = linkTitle
	}
	return item, true
}

func firstSrcsetURL(srcset string) string {
	first, _, _ := strings.Cut(srcset, ",")
	fields := strings.Fields(first)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func safeHTMLHref(href string) string {
	href = strings.TrimSpace(href)
	if href == "" {
		return ""
	}
	clean := strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return unicode.ToLower(r)
	}, href)
	for _, bad := range []string{"javascript:", "vbscript:", "data:"} {
		if strings.HasPrefix(clean, bad) {
			return ""
		}
	}
	return href
}

func parseHTMLDimension(raw string) float32 {
	raw = strings.TrimSpace(strings.ToLower(raw))
	raw = strings.TrimSuffix(raw, "px")
	if raw == "" || strings.HasSuffix(raw, "%") {
		return 0
	}
	v, err := strconv.ParseFloat(raw, 32)
	if err != nil || !(v > 0) || v > maxMarkdownImageDim {
		return 0
	}
	return float32(v)
}

func htmlTableToMarkdown(table *xhtml.Node) (string, bool) {
	type cell struct {
		text  string
		align richtext.Alignment
	}
	var rows [][]cell
	var collect func(*xhtml.Node)
	collect = func(n *xhtml.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != xhtml.ElementNode {
				continue
			}
			switch c.DataAtom {
			case atom.Thead, atom.Tbody, atom.Tfoot:
				collect(c)
			case atom.Tr:
				var row []cell
				for td := c.FirstChild; td != nil; td = td.NextSibling {
					if td.Type == xhtml.ElementNode && (td.DataAtom == atom.Td || td.DataAtom == atom.Th) {
						inner := renderHTMLNodes(childNodes(td))
						md := strings.TrimSpace(richtext.ParseHTML(inner).Markdown())
						md = strings.ReplaceAll(md, "\n", "<br>")
						md = strings.ReplaceAll(md, "|", `\|`)
						row = append(row, cell{text: md, align: nodeAlignment(td, richtext.AlignStart)})
					}
				}
				if len(row) > 0 {
					rows = append(rows, row)
				}
			}
		}
	}
	collect(table)
	if len(rows) == 0 {
		return "", false
	}
	cols := 0
	for _, row := range rows {
		cols = max(cols, len(row))
	}
	if cols == 0 {
		return "", false
	}
	var b strings.Builder
	writeRow := func(row []cell) {
		b.WriteString("|")
		for i := range cols {
			b.WriteByte(' ')
			if i < len(row) {
				b.WriteString(row[i].text)
			}
			b.WriteString(" |")
		}
		b.WriteByte('\n')
	}
	writeRow(rows[0])
	b.WriteString("|")
	for i := range cols {
		align := richtext.AlignStart
		if i < len(rows[0]) {
			align = rows[0][i].align
		}
		switch align {
		case richtext.AlignCenter:
			b.WriteString(" :---: |")
		case richtext.AlignEnd:
			b.WriteString(" ---: |")
		default:
			b.WriteString(" --- |")
		}
	}
	b.WriteByte('\n')
	for _, row := range rows[1:] {
		writeRow(row)
	}
	return b.String(), true
}

func isHTMLBlockElement(a atom.Atom) bool {
	switch a {
	case atom.P, atom.Div, atom.Center, atom.Section, atom.Article, atom.Header, atom.Footer,
		atom.Main, atom.Aside, atom.Nav, atom.Figure, atom.Figcaption, atom.Details,
		atom.Table, atom.Blockquote, atom.Pre, atom.Ul, atom.Ol, atom.Hr,
		atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		return true
	}
	return false
}

func hasChildBlockElement(n *xhtml.Node) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == xhtml.ElementNode && isHTMLBlockElement(c.DataAtom) {
			return true
		}
	}
	return false
}

func nodeAlignment(n *xhtml.Node, inherited richtext.Alignment) richtext.Alignment {
	if n.DataAtom == atom.Center {
		return richtext.AlignCenter
	}
	if raw, ok := htmlAttrVal(n, "align"); ok {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "center":
			return richtext.AlignCenter
		case "right":
			return richtext.AlignEnd
		case "left":
			return richtext.AlignStart
		}
	}
	if st, ok := htmlAttrVal(n, "style"); ok {
		for decl := range strings.SplitSeq(st, ";") {
			name, val, found := strings.Cut(decl, ":")
			if !found || strings.TrimSpace(strings.ToLower(name)) != "text-align" {
				continue
			}
			val = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(strings.ToLower(val)), "!important"))
			switch val {
			case "center":
				return richtext.AlignCenter
			case "right", "end":
				return richtext.AlignEnd
			case "left", "start", "justify":
				return richtext.AlignStart
			}
		}
	}
	return inherited
}

func htmlAttrVal(n *xhtml.Node, key string) (string, bool) {
	for _, attr := range n.Attr {
		if strings.EqualFold(attr.Key, key) {
			return attr.Val, true
		}
	}
	return "", false
}

func childNodes(n *xhtml.Node) []*xhtml.Node {
	var out []*xhtml.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		out = append(out, c)
	}
	return out
}

func renderHTMLNode(n *xhtml.Node) string {
	var b bytes.Buffer
	_ = xhtml.Render(&b, n)
	return b.String()
}

func renderHTMLNodes(nodes []*xhtml.Node) string {
	var b bytes.Buffer
	for _, n := range nodes {
		_ = xhtml.Render(&b, n)
	}
	return b.String()
}

func nodePlainText(n *xhtml.Node) string {
	var b strings.Builder
	var walk func(*xhtml.Node)
	walk = func(cur *xhtml.Node) {
		if cur.Type == xhtml.TextNode {
			b.WriteString(cur.Data)
			return
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

func renderDetailsBody(nodes []*xhtml.Node) string {
	var b bytes.Buffer
	for _, n := range nodes {
		if n.Type == xhtml.TextNode {
			b.WriteString(n.Data)
			continue
		}
		_ = xhtml.Render(&b, n)
	}
	return b.String()
}
