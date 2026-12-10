package service

import (
	"encoding/xml"
	"errors"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const iqHTMLSizeLimit = 256 << 10
const iqHTMLCSP = "default-src 'none'; script-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:; media-src data:; connect-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'"

var errIQHTML = errors.New("invalid or oversized HTML")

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
	if !iqCleanHTML(doc, 0, &visual) || !visual {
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
	var offset, fenceStart int
	fenceStart = -1
	for line := range strings.SplitAfterSeq(output, "\n") {
		switch marker := strings.TrimSpace(line); {
		case fenceStart >= 0 && marker == "```":
			return strings.TrimSpace(output[fenceStart:offset])
		case strings.EqualFold(marker, "```html"):
			fenceStart = offset + len(line)
		}
		offset += len(line)
	}

	z := html.NewTokenizer(strings.NewReader(output))
	var start, position int
	start = -1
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
			if string(name) == "html" {
				if kind == html.StartTagToken && start < 0 {
					start = position
				}
				if kind == html.EndTagToken && start >= 0 {
					return output[start:end]
				}
			}
		}
		position = end
	}
	if strings.HasPrefix(output, "<") {
		return output
	}
	return ""
}

func iqCleanHTML(parent *html.Node, depth int, visual *bool) bool {
	if depth > 80 {
		return false
	}
	for node := parent.FirstChild; node != nil; {
		next := node.NextSibling
		switch {
		case node.Type == html.TextNode:
		case node.Type != html.ElementNode:
			parent.RemoveChild(node)
		case node.Namespace == "svg" && (node.Data == "svg" || parent.Namespace == "svg"):
			if !iqCleanHTMLSVG(node) {
				parent.RemoveChild(node)
			} else {
				*visual = true
				if !iqCleanHTML(node, depth+1, visual) {
					return false
				}
			}
		case node.Namespace != "" || parent.Namespace == "svg" ||
			!strings.Contains(" html head body "+iqHTMLElements, " "+node.Data+" "):
			parent.RemoveChild(node)
		default:
			node.Attr = iqCleanHTMLAttrs(node)
			*visual = *visual || strings.Contains(iqHTMLVisualElements, " "+node.Data+" ")
			if !iqCleanHTML(node, depth+1, visual) {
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
		if strings.Contains(iqHTMLAttributes, " "+attr.Key+" ") ||
			strings.HasPrefix(attr.Key, "aria-") ||
			(node.Data == "img" && attr.Key == "src" && iqHTMLInlineImage(attr.Val)) {
			safe = append(safe, attr)
		}
	}
	return safe
}

func iqHTMLInlineImage(value string) bool {
	media, _, ok := strings.Cut(strings.ToLower(value), ";base64,")
	return ok && strings.HasPrefix(media, "data:") && strings.Contains(iqHTMLImagePrefixes, " "+strings.TrimPrefix(media, "data:")+" ")
}

func iqCleanHTMLSVG(node *html.Node) bool {
	if !iqSVGAllowedElement(xml.Name{Space: iqSVGNamespace, Local: node.Data}) {
		return false
	}
	attrs := make([]xml.Attr, 0, len(node.Attr))
	for _, attr := range node.Attr {
		namespace := attr.Namespace
		if namespace == "xlink" {
			namespace = "http://www.w3.org/1999/xlink"
		}
		attrs = append(attrs, xml.Attr{Name: xml.Name{Space: namespace, Local: attr.Key}, Value: attr.Val})
	}
	target, valid := iqSVGAnimationTarget(node.Data, attrs)
	if !valid {
		return false
	}
	node.Attr = node.Attr[:0]
	for _, attr := range attrs {
		if iqSVGAllowedAttribute(attr) || iqSVGAllowedAnimationAttribute(node.Data, target, attr) {
			node.Attr = append(node.Attr, html.Attribute{Key: attr.Name.Local, Val: attr.Value})
		}
	}
	return true
}
