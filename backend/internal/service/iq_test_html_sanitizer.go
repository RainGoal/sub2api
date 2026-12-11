package service

import (
	"encoding/xml"
	"errors"
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const iqHTMLSizeLimit = 256 << 10
const iqHTMLCSP = "default-src 'none'; script-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:; media-src data:; connect-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'"

var errIQHTML = errors.New("invalid or oversized HTML")
var iqHTMLCSSComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
var iqHTMLUnsafeCSS = regexp.MustCompile(`@import\b|(?:\bexpression|\bsrc|\b(?:-webkit-)?image-set|\bimage)\s*\(|(?:\bbehavior|-moz-binding|\bjavascript)\s*:`)
var iqHTMLCSSURL = regexp.MustCompile(`\burl\s*\(`)

const iqHTMLElements = " title style div span p br hr h1 h2 h3 h4 h5 h6 main section article header footer aside nav figure figcaption details summary ul ol li dl dt dd table thead tbody tfoot tr th td caption colgroup col pre code blockquote strong em b i u small sub sup mark s kbd samp var time img canvas a "
const iqHTMLVisualElements = " div span p hr h1 h2 h3 h4 h5 h6 main section article header footer aside nav figure details summary ul ol li dl dt dd table tr td th pre blockquote img canvas "
const iqHTMLAttributes = " id class style title lang dir role alt width height open colspan rowspan scope start reversed value datetime tabindex "
const iqHTMLImagePrefixes = " image/png image/jpeg image/gif image/webp image/avif image/bmp "

// Sandbox flags isolate the parent but allow frame-local navigation when scripts
// run. Only the script-free variant meets the preview's no-network requirement.
func sanitizeIQTestHTML(output string) (string, error) {
	candidate := iqHTMLCandidate(output)
	if candidate == "" || len(candidate) > iqHTMLSizeLimit {
		return "", errIQHTML
	}
	doc, err := html.ParseWithOptions(strings.NewReader(candidate), html.ParseOptionEnableScripting(false))
	if err != nil {
		return "", errIQHTML
	}
	var visual bool
	refs := iqSVGReferences{ids: make(map[string]*iqSVGReferenceNode)}
	refRoot := refs.add(nil, "", nil)
	if !iqCleanHTML(doc, 0, &visual, &refs, refRoot) || !visual || !refs.withinBudget(refRoot) {
		return "", errIQHTML
	}
	for root := doc.FirstChild; root != nil; root = root.NextSibling {
		if root.DataAtom != atom.Html {
			continue
		}
		head := root.FirstChild
		if head == nil || head.DataAtom != atom.Head {
			return "", errIQHTML
		}
		head.InsertBefore(&html.Node{Type: html.ElementNode, Data: "meta", DataAtom: atom.Meta, Attr: []html.Attribute{
			{Key: "http-equiv", Val: "Content-Security-Policy"}, {Key: "content", Val: iqHTMLCSP},
		}}, head.FirstChild)
		const doctype = "<!DOCTYPE html>"
		var artifact strings.Builder
		if err := html.Render(&artifact, root); err != nil || len(doctype)+artifact.Len() > iqHTMLSizeLimit {
			return "", errIQHTML
		}
		return doctype + artifact.String(), nil
	}
	return "", errIQHTML
}

func iqHTMLCandidate(output string) string {
	output = strings.TrimSpace(output)
	// Prefer an explicit HTML fence, including when a full document occurs earlier.
	if fenced, ok := iqHTMLFence(output, "```html"); ok {
		return fenced
	}
	document, svg := iqHTMLMarkup(output)
	if document != "" {
		return document
	}
	if strings.HasPrefix(output, "<") {
		return output
	}
	if fenced, ok := iqHTMLFence(output, "```svg"); ok {
		if _, fragment := iqHTMLMarkup(fenced); fragment != "" {
			svg = fragment
		}
	}
	if svg == "" {
		return ""
	}
	return `<!DOCTYPE html><html><head><style>body{margin:0;display:grid;place-items:center;min-height:100vh}body>svg{display:block;max-width:100%;height:auto}</style></head><body>` + svg + `</body></html>`
}

func iqHTMLFence(output, opening string) (string, bool) {
	var offset, fenceStart int
	fenceStart = -1
	for line := range strings.SplitAfterSeq(output, "\n") {
		switch marker := strings.TrimSpace(line); {
		case fenceStart >= 0 && marker == "```":
			return strings.TrimSpace(output[fenceStart:offset]), true
		case strings.EqualFold(marker, opening):
			fenceStart = offset + len(line)
		}
		offset += len(line)
	}
	return "", false
}

func iqHTMLMarkup(output string) (document, svg string) {
	z := html.NewTokenizer(strings.NewReader(output))
	start, svgStart, svgDepth, position := -1, -1, 0, 0
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			break
		}
		end := position + len(z.Raw())
		if kind == html.DoctypeToken && strings.EqualFold(z.Token().Data, "html") && start < 0 {
			start = position
		}
		if kind == html.StartTagToken || kind == html.EndTagToken {
			name, _ := z.TagName()
			switch string(name) {
			case "html":
				if kind == html.StartTagToken && start < 0 {
					start = position
				}
				if kind == html.EndTagToken && start >= 0 {
					return output[start:end], svg
				}
			case "svg":
				if svg == "" && kind == html.StartTagToken {
					if svgDepth == 0 {
						svgStart = position
					}
					svgDepth++
				} else if svg == "" && svgDepth > 0 {
					svgDepth--
					if svgDepth == 0 {
						svg = output[svgStart:end]
					}
				}
			}
		}
		position = end
	}
	return "", svg
}

func iqCleanHTML(parent *html.Node, depth int, visual *bool, refs *iqSVGReferences, refParent *iqSVGReferenceNode) bool {
	if depth > 80 {
		return false
	}
	for node := parent.FirstChild; node != nil; {
		next := node.NextSibling
		switch {
		case node.Type == html.TextNode:
			if parent.DataAtom == atom.Style && !iqHTMLSafeCSS(node.Data) {
				parent.RemoveChild(node)
			} else {
				refParent.size += len(node.Data)
			}
		case node.Type != html.ElementNode:
			parent.RemoveChild(node)
		case node.Namespace == "svg" && (node.Data == "svg" || parent.Namespace == "svg"):
			attrs, ok := iqCleanHTMLSVG(node)
			if !ok || node.Data == "use" && refs.uses >= iqSVGUseLimit {
				parent.RemoveChild(node)
			} else {
				*visual = true
				refNode := refs.add(refParent, node.Data, attrs)
				if !iqCleanHTML(node, depth+1, visual, refs, refNode) {
					return false
				}
			}
		case node.Namespace != "" || parent.Namespace == "svg" ||
			!strings.Contains(" html head body "+iqHTMLElements, " "+node.Data+" "):
			parent.RemoveChild(node)
		default:
			node.Attr = iqCleanHTMLAttrs(node)
			*visual = *visual || strings.Contains(iqHTMLVisualElements, " "+node.Data+" ")
			// ID resolution is document-wide, including across SVG roots.
			var ids []xml.Attr
			for _, attr := range node.Attr {
				if attr.Key == "id" {
					ids = append(ids, xml.Attr{Name: xml.Name{Local: attr.Key}, Value: attr.Val})
				}
			}
			refNode := refs.add(refParent, "", ids)
			if !iqCleanHTML(node, depth+1, visual, refs, refNode) {
				return false
			}
		}
		node = next
	}
	return true
}

func iqCleanHTMLAttrs(node *html.Node) []html.Attribute {
	safe := node.Attr[:0]
	for _, attr := range node.Attr {
		if attr.Namespace != "" {
			continue
		}
		if attr.Key == "style" && !iqHTMLSafeCSS(attr.Val) {
			continue
		}
		if strings.Contains(iqHTMLAttributes, " "+attr.Key+" ") ||
			strings.HasPrefix(attr.Key, "aria-") ||
			(node.Data == "img" && attr.Key == "src" && iqHTMLInlineImage(attr.Val)) {
			safe = append(safe, attr)
		}
	}
	return safe
}

// Keep layout CSS and keyframes while dropping inline CSS that can load a
// resource. The preview's CSP also applies when the artifact is downloaded.
func iqHTMLSafeCSS(value string) bool {
	css := strings.ToLower(iqHTMLCSSComment.ReplaceAllString(value, ""))
	if strings.Contains(value, "<") || strings.ContainsAny(css, "\\\x00") || iqHTMLUnsafeCSS.MatchString(css) {
		return false
	}
	for _, match := range iqHTMLCSSURL.FindAllStringIndex(css, -1) {
		target, _, closed := strings.Cut(css[match[1]:], ")")
		target = strings.TrimSpace(target)
		if len(target) >= 2 && (target[0] == '\'' || target[0] == '"') && target[len(target)-1] == target[0] {
			target = target[1 : len(target)-1]
		}
		if !closed || !iqSVGLocalHref.MatchString(target) {
			return false
		}
	}
	return true
}

func iqHTMLInlineImage(value string) bool {
	media, _, ok := strings.Cut(strings.ToLower(value), ";base64,")
	return ok && strings.HasPrefix(media, "data:") && strings.Contains(iqHTMLImagePrefixes, " "+strings.TrimPrefix(media, "data:")+" ")
}

func iqCleanHTMLSVG(node *html.Node) ([]xml.Attr, bool) {
	if node.DataAtom == atom.Style {
		node.Attr = nil
		// Foreign content can split a stylesheet into several text nodes.
		var css strings.Builder
		for node.FirstChild != nil {
			child := node.FirstChild
			if child.Type == html.TextNode {
				_, _ = css.WriteString(child.Data)
			}
			node.RemoveChild(child)
		}
		if css.Len() > 0 && iqHTMLSafeCSS(css.String()) {
			node.AppendChild(&html.Node{Type: html.TextNode, Data: css.String()})
		}
		return nil, true
	}
	// The x/net/html foreign element adjustment table leaves this tag lowercase.
	if node.Data == "fedropshadow" {
		node.Data = "feDropShadow"
	}
	if !iqSVGAllowedElement(xml.Name{Space: iqSVGNamespace, Local: node.Data}) {
		return nil, false
	}
	attrs := make([]xml.Attr, 0, len(node.Attr))
	for _, attr := range node.Attr {
		namespace := attr.Namespace
		if namespace == "xlink" {
			namespace = iqSVGXLinkNamespace
		}
		attrs = append(attrs, xml.Attr{Name: xml.Name{Space: namespace, Local: attr.Key}, Value: attr.Val})
	}
	safe, valid := iqSVGCleanAttributes(node.Data, attrs)
	if !valid {
		return nil, false
	}
	node.Attr = node.Attr[:0]
	for _, attr := range safe {
		node.Attr = append(node.Attr, html.Attribute{Key: attr.Name.Local, Val: attr.Value})
	}
	return safe, true
}
