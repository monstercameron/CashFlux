// SPDX-License-Identifier: MIT

package stopgap

import (
	"context"
	"html"
	"net/url"
	"strconv"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// MarkdownOpts parameterises Markdown.
type MarkdownOpts struct {
	kit.Common
	Text rx.Getter[string]
	// Heading is the level a top-level heading becomes, so that the text fits the
	// outline of the page around it: 3 when unset.
	Heading int
}

// maxMarkdownDepth stops a hostile text from nesting without end. Anything deeper
// is left out.
const maxMarkdownDepth = 24

var (
	markdownParser = goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.Linkify)).Parser()

	markdownBox = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-direction: column; gap: var(--fw-space-sm); min-width: 0; font-family: var(--fw-font-body); line-height: var(--fw-leading-normal); overflow-wrap: anywhere"))
	}}
	markdownFlat = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("margin: 0")) }}
	markdownList = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; padding-inline-start: var(--fw-space-lg)"))
	}}
	markdownQuote = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; padding-inline-start: var(--fw-space-md); border-inline-start: var(--fw-line-heavy); color: var(--fw-fg-soft)"))
	}}
	markdownCode = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("font-family: var(--fw-font-code); font-size: var(--fw-text-md)"))
	}}
	markdownPre = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; padding: var(--fw-pad-inset-sm); overflow-x: auto; background: var(--fw-code-bg); color: var(--fw-code-fg); border-radius: var(--fw-radius-md); font-family: var(--fw-font-code); font-size: var(--fw-text-md)"))
	}}
	markdownTable = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("overflow-x: auto")) }}
	markdownCell  = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("padding: var(--fw-space-2xs) var(--fw-space-sm); border-bottom: var(--fw-line-subtle); text-align: start"),
			css.AttrSel(`[data-align="right"]`, css.Decls("text-align: end")),
			css.AttrSel(`[data-align="center"]`, css.Decls("text-align: center")))
	}}
)

// Markdown renders Markdown text as real elements, never as raw HTML, so text from
// an assistant, an import or a shared page cannot run anything. HTML in the text is
// shown as written. Links go only to web and mail addresses and to paths in the
// app. An image becomes a link to it, because loading one tells its server that the
// page was read. It replaces the marked and DOMPurify scripts.
//
// Stands in for monstercameron/GoWebFrameWerks#197.
func Markdown(ctx context.Context, o MarkdownOpts) h.Node {
	level := o.Heading
	if level < 1 || level > 6 {
		level = 3
	}
	source := func(t *rx.Track) string {
		if o.Text == nil {
			return ""
		}
		return o.Text(t)
	}
	items := []h.Item{markdownBox.Sheet(), h.ID(o.ElementID(ctx, "markdown")), h.Key(source, func(ctx context.Context, s string) h.Node {
		src := []byte(s)
		m := markdown{ctx: ctx, src: src, heading: level}
		return h.Fragment(m.children(markdownParser.Parse(text.NewReader(src)), 0)...)
	})}
	return h.Div(append(items, o.Attrs...)...)
}

type markdown struct {
	ctx     context.Context
	src     []byte
	heading int
}

func (m markdown) children(n ast.Node, depth int) []h.Item {
	if depth >= maxMarkdownDepth {
		return nil
	}
	var out []h.Item
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		out = append(out, m.node(c, depth+1))
	}
	return out
}

func (m markdown) node(n ast.Node, depth int) h.Node {
	with := func(style css.Sheet, extra ...h.Item) []h.Item {
		return append(append([]h.Item{style}, extra...), m.children(n, depth)...)
	}
	switch n := n.(type) {
	case *ast.Heading:
		level := min(max(m.heading+n.Level-1, 1), 6)
		tag := "h" + strconv.Itoa(level)
		return h.Elem(tag, with(ds.PlateTitle)...)
	case *ast.Paragraph:
		return h.P(with(markdownFlat.Sheet())...)
	case *ast.TextBlock:
		return h.Fragment(m.children(n, depth)...)
	case *ast.Blockquote:
		return h.Blockquote(with(markdownQuote.Sheet())...)
	case *ast.List:
		if n.IsOrdered() {
			if n.Start > 1 {
				return h.Ol(with(markdownList.Sheet(), h.Attr("start", strconv.Itoa(n.Start)))...)
			}
			return h.Ol(with(markdownList.Sheet())...)
		}
		return h.Ul(with(markdownList.Sheet())...)
	case *ast.ListItem:
		return h.Li(m.children(n, depth)...)
	case *ast.ThematicBreak:
		return h.Hr()
	case *ast.FencedCodeBlock:
		return h.Pre(markdownPre.Sheet(), h.TabIndex(0), h.Code(h.T(m.lines(n))))
	case *ast.CodeBlock:
		return h.Pre(markdownPre.Sheet(), h.TabIndex(0), h.Code(h.T(m.lines(n))))
	case *ast.HTMLBlock:
		s := m.lines(n)
		if n.HasClosure() {
			s += string(n.ClosureLine.Value(m.src))
		}
		return h.P(markdownFlat.Sheet(), h.T(s))
	case *ast.Text:
		s := string(n.Segment.Value(m.src))
		if !n.IsRaw() {
			s = unescape(s)
		}
		if n.HardLineBreak() {
			return h.Fragment(h.T(s), h.Br())
		}
		if n.SoftLineBreak() {
			s += " "
		}
		return h.T(s)
	case *ast.String:
		return h.T(string(n.Value))
	case *ast.CodeSpan:
		return h.Code(with(markdownCode.Sheet())...)
	case *ast.Emphasis:
		if n.Level >= 2 {
			return h.Strong(m.children(n, depth)...)
		}
		return h.Em(m.children(n, depth)...)
	case *extast.Strikethrough:
		if !doubleTilde(m.src, n) {
			parts := []h.Item{h.T("~")}
			parts = append(parts, m.children(n, depth)...)
			return h.Fragment(append(parts, h.T("~"))...)
		}
		return h.S(m.children(n, depth)...)
	case *ast.RawHTML:
		var s strings.Builder
		for i := range n.Segments.Len() {
			seg := n.Segments.At(i)
			s.Write(seg.Value(m.src))
		}
		return h.T(s.String())
	case *ast.AutoLink:
		dest := string(n.URL(m.src))
		if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(dest), "mailto:") {
			dest = "mailto:" + dest
		}
		return m.link(dest, string(n.Label(m.src)))
	case *ast.Link:
		return m.link(html.UnescapeString(string(n.Destination)), m.plain(n, depth))
	case *ast.Image:
		return m.link(html.UnescapeString(string(n.Destination)), m.plain(n, depth))
	case *extast.Table:
		return h.Div(markdownTable.Sheet(), h.Table(m.children(n, depth)...))
	case *extast.TableHeader:
		return h.Thead(h.Tr(m.children(n, depth)...))
	case *extast.TableRow:
		return h.Tr(m.children(n, depth)...)
	case *extast.TableCell:
		items := with(markdownCell.Sheet(), h.Data("align", n.Alignment.String()))
		if _, head := n.Parent().(*extast.TableHeader); head {
			return h.Th(append(items, h.Attr("scope", "col"))...)
		}
		return h.Td(items...)
	}
	return h.Fragment(m.children(n, depth)...)
}

// doubleTilde reports whether a goldmark Strikethrough node was opened with "~~" rather than a
// single "~". goldmark's extension parses both, turning ranges like "~$540 ... ~$300" into
// strikethrough text.
func doubleTilde(src []byte, n ast.Node) bool {
	start, ok := firstOffset(n)
	if !ok || start < 2 {
		return false
	}
	return src[start-2] == '~' && src[start-1] == '~'
}

func firstOffset(n ast.Node) (int, bool) {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if t, ok := c.(*ast.Text); ok && t.Segment.Len() > 0 {
			return t.Segment.Start, true
		}
		if start, ok := firstOffset(c); ok {
			return start, true
		}
	}
	return 0, false
}

// link is a link when the address is safe to follow, and plain text otherwise.
func (m markdown) link(dest, label string) h.Node {
	if label == "" {
		label = dest
	}
	href, external, ok := safeLink(dest)
	if !ok {
		return h.T(label)
	}
	return kit.Link(m.ctx, kit.LinkOpts{Label: kit.Lit(label), Href: href, External: external, Inherit: true})
}

// plain is the text inside a node without its formatting.
func (m markdown) plain(n ast.Node, depth int) string {
	if depth >= maxMarkdownDepth {
		return ""
	}
	var s strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		switch c := c.(type) {
		case *ast.Text:
			part := string(c.Segment.Value(m.src))
			if !c.IsRaw() {
				part = unescape(part)
			}
			s.WriteString(part)
			if c.SoftLineBreak() || c.HardLineBreak() {
				s.WriteByte(' ')
			}
		case *ast.String:
			s.Write(c.Value)
		default:
			s.WriteString(m.plain(c, depth+1))
		}
	}
	return s.String()
}

func (m markdown) lines(n ast.Node) string {
	var s strings.Builder
	for i := range n.Lines().Len() {
		line := n.Lines().At(i)
		s.Write(line.Value(m.src))
	}
	return s.String()
}

// unescape resolves the backslash escapes and character references in running text.
// The parser leaves them as written.
func unescape(s string) string {
	if !strings.ContainsAny(s, `\&`) {
		return s
	}
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && i+1 < len(s) && isPunct(s[i+1]):
			i++
			out.WriteByte(s[i])
		case s[i] == '&':
			// One reference at a time, so that an escaped "\&amp;" stays as written.
			ref := s[i:]
			if end := strings.IndexByte(ref, ';'); end > 0 {
				if got := html.UnescapeString(ref[:end+1]); got != ref[:end+1] {
					out.WriteString(got)
					i += end
					continue
				}
			}
			out.WriteByte('&')
		default:
			out.WriteByte(s[i])
		}
	}
	return out.String()
}

func isPunct(c byte) bool {
	return c >= '!' && c <= '/' || c >= ':' && c <= '@' || c >= '[' && c <= '`' || c >= '{' && c <= '~'
}

// safeLink checks an address from untrusted text. external says it leaves the app.
func safeLink(dest string) (href string, external, ok bool) {
	u, err := url.Parse(strings.TrimSpace(dest))
	if err != nil {
		return "", false, false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return u.String(), true, u.Host != ""
	case "mailto":
		return u.String(), true, u.Opaque != ""
	case "":
		// A path in the app. "//host" and "/\host" lead to another site.
		local := u.Host == "" && strings.HasPrefix(u.Path, "/") && !strings.HasPrefix(u.Path, "//") && !strings.Contains(u.Path, `\`)
		return u.String(), false, local
	}
	return "", false, false
}
