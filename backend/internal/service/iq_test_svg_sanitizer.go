package service

import (
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"strings"
)

const iqSVGNamespace = "http://www.w3.org/2000/svg"
const iqSVGXLinkNamespace = "http://www.w3.org/1999/xlink"
const iqSVGSizeLimit = 128 << 10

var errIQSVG = errors.New("invalid or oversized SVG")
var iqSVGStart = regexp.MustCompile(`<svg[\t\r\n >]`)
var iqSVGFragment = regexp.MustCompile(`^url\(#[a-zA-Z_][a-zA-Z0-9_.-]*\)$`)
var iqSVGLocalHref = regexp.MustCompile(`^#[a-zA-Z_][a-zA-Z0-9_.-]*$`)
var iqSVGClassName = regexp.MustCompile(`^[a-zA-Z0-9_ -]+$`)
var iqSVGAnimationNumbers = regexp.MustCompile(`^[0-9eE+.,\- \t\r\n]+$`)
var iqSVGAnimationTiming = regexp.MustCompile(`^[a-zA-Z0-9_+().\- \t\r\n]+$`)
var iqSVGAnimationClock = regexp.MustCompile(`^[+-]?(?:[0-9]+:)?[0-5][0-9]:[0-5][0-9](?:\.[0-9]+)?$`)

const iqSVGElements = " svg g defs symbol path rect circle ellipse line polyline polygon text tspan title desc linearGradient radialGradient stop clipPath mask pattern marker animate animateTransform animateMotion mpath set use filter feDropShadow feGaussianBlur feOffset feMerge feMergeNode feFlood feComposite feColorMatrix feBlend "
const iqSVGAttributes = " id class style version viewBox preserveAspectRatio x y x1 x2 y1 y2 cx cy r rx ry fx fy fr width height d points transform transform-origin transform-box paint-order shape-rendering filter fill fill-opacity fill-rule stroke stroke-width stroke-opacity stroke-linecap stroke-linejoin stroke-miterlimit stroke-dasharray stroke-dashoffset clip-path clip-rule mask opacity color vector-effect gradientUnits gradientTransform offset stop-color stop-opacity spreadMethod patternUnits patternContentUnits patternTransform maskUnits maskContentUnits clipPathUnits marker-start marker-mid marker-end markerWidth markerHeight markerUnits refX refY orient font-family font-size font-style font-weight text-anchor dominant-baseline alignment-baseline dx dy rotate textLength lengthAdjust visibility display "
const iqSVGAnimatedAttributes = " x y x1 x2 y1 y2 cx cy r rx ry fx fy fr width height d points transform fill fill-opacity fill-rule stroke stroke-width stroke-opacity stroke-linecap stroke-linejoin stroke-miterlimit stroke-dasharray stroke-dashoffset clip-path clip-rule mask opacity color gradientTransform offset stop-color stop-opacity patternTransform marker-start marker-mid marker-end refX refY orient font-size font-style font-weight text-anchor dx dy rotate textLength visibility display "

func sanitizeIQTestSVG(output string) (string, error) {
	start := iqSVGStart.FindStringIndex(output)
	if start == nil {
		return "", errIQSVG
	}
	// Only parse a bounded candidate, including when the surrounding Markdown is larger.
	candidate := output[start[0]:]
	if len(candidate) > iqSVGSizeLimit {
		candidate = candidate[:iqSVGSizeLimit]
	}
	decoder := xml.NewDecoder(strings.NewReader(candidate))
	var clean strings.Builder
	encoder := xml.NewEncoder(&clean)
	var stack []xml.StartElement
	var refStack []*iqSVGReferenceNode
	refs := iqSVGReferences{ids: make(map[string]*iqSVGReferenceNode)}
	var skipped int
	for {
		token, err := decoder.Token()
		if err != nil {
			return "", errIQSVG
		}
		if len(stack)+skipped > 80 || clean.Len() > iqSVGSizeLimit {
			return "", errIQSVG
		}
		switch node := token.(type) {
		case xml.StartElement:
			if skipped > 0 || !iqSVGAllowedElement(node.Name) || node.Name.Local == "use" && refs.uses >= iqSVGUseLimit {
				skipped++
				continue
			}
			if len(stack) == 0 && node.Name.Local != "svg" {
				return "", errIQSVG
			}
			attrs, valid := iqSVGCleanAttributes(node.Name.Local, node.Attr)
			if !valid {
				skipped++
				continue
			}
			safe := xml.StartElement{Name: xml.Name{Local: node.Name.Local}, Attr: attrs}
			if len(stack) == 0 {
				safe.Attr = append(safe.Attr, xml.Attr{Name: xml.Name{Local: "xmlns"}, Value: iqSVGNamespace})
			}
			var parent *iqSVGReferenceNode
			if len(refStack) != 0 {
				parent = refStack[len(refStack)-1]
			}
			refStack = append(refStack, refs.add(parent, node.Name.Local, safe.Attr))
			stack = append(stack, safe)
			err = encoder.EncodeToken(safe)
		case xml.EndElement:
			if skipped > 0 {
				skipped--
				if skipped == 0 && len(stack) == 0 {
					return "", errIQSVG
				}
				continue
			}
			err = encoder.EncodeToken(stack[len(stack)-1].End())
			stack = stack[:len(stack)-1]
			closed := refStack[len(refStack)-1]
			refStack = refStack[:len(refStack)-1]
			if len(stack) == 0 && err == nil {
				if err = encoder.Flush(); err == nil && clean.Len() <= iqSVGSizeLimit && refs.withinBudget(closed) {
					return clean.String(), nil
				}
				return "", errIQSVG
			}
		case xml.CharData:
			if skipped == 0 {
				if len(refStack) > 0 {
					refStack[len(refStack)-1].size += len(node)
				}
				err = encoder.EncodeToken(node)
			}
		case xml.Directive, xml.ProcInst:
			return "", errIQSVG
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return "", errIQSVG
		}
	}
}

func iqSVGAllowedElement(name xml.Name) bool {
	return (name.Space == "" || name.Space == iqSVGNamespace) && strings.Contains(iqSVGElements, " "+name.Local+" ")
}

func iqSVGCleanAttributes(element string, attrs []xml.Attr) ([]xml.Attr, bool) {
	target, valid := iqSVGAnimationTarget(element, attrs)
	if !valid {
		return nil, false
	}
	var hasHref bool
	for _, attr := range attrs {
		hasHref = hasHref || attr.Name == (xml.Name{Local: "href"})
	}
	safe := make([]xml.Attr, 0, len(attrs))
	seen := make(map[string]bool, len(attrs))
	for _, attr := range attrs {
		if hasHref && attr.Name == (xml.Name{Space: iqSVGXLinkNamespace, Local: "href"}) {
			continue
		}
		if iqSVGSanitizeAttribute(element, target, &attr) && !seen[attr.Name.Local] {
			seen[attr.Name.Local] = true
			attr.Name.Space = ""
			safe = append(safe, attr)
		}
	}
	return safe, true
}

func iqSVGSanitizeAttribute(element, target string, attr *xml.Attr) bool {
	if attr.Name.Space == "" && attr.Name.Local == "style" {
		attr.Value = iqSVGInlineStyle(attr.Value)
		return attr.Value != ""
	}
	if (element == "filter" || strings.HasPrefix(element, "fe")) && iqSVGFilterGeometryAttribute(attr.Name.Local) {
		return iqSVGAllowedFilterAttribute(element, *attr)
	}
	return iqSVGAllowedAttribute(*attr) || iqSVGAllowedFilterAttribute(element, *attr) ||
		iqSVGAllowedAnimationAttribute(element, target, *attr)
}

func iqSVGAllowedAttribute(attr xml.Attr) bool {
	if attr.Name.Space != "" || !strings.Contains(iqSVGAttributes, " "+attr.Name.Local+" ") {
		return false
	}
	switch attr.Name.Local {
	case "class":
		return iqSVGClassName.MatchString(attr.Value)
	case "filter":
		return iqSVGFragment.MatchString(attr.Value)
	}
	value := strings.ToLower(attr.Value)
	if strings.ContainsAny(value, "\\:;{}@") || strings.Contains(value, "/*") {
		return false
	}
	if strings.Contains(value, "url") {
		switch attr.Name.Local {
		case "fill", "stroke", "clip-path", "mask", "marker-start", "marker-mid", "marker-end":
			return iqSVGFragment.MatchString(attr.Value)
		default:
			return false
		}
	}
	return true
}

func iqSVGAnimationTarget(element string, attrs []xml.Attr) (string, bool) {
	switch element {
	case "animateMotion":
		return "transform", true
	case "animate", "animateTransform", "set":
		for _, attr := range attrs {
			if attr.Name.Space == "" && attr.Name.Local == "attributeName" {
				target := attr.Value
				return target, target != "" && !strings.ContainsAny(target, " \t\r\n") &&
					strings.Contains(iqSVGAnimatedAttributes, " "+target+" ") && (element != "animateTransform" || target == "transform")
			}
		}
		return "", false
	default:
		return "", true
	}
}

func iqSVGAllowedAnimationAttribute(element, target string, attr xml.Attr) bool {
	name, value := attr.Name.Local, attr.Value
	if name == "href" && (target != "" || element == "mpath" || element == "use") {
		return (attr.Name.Space == "" || attr.Name.Space == iqSVGXLinkNamespace) && iqSVGLocalHref.MatchString(value)
	}
	if target == "" || attr.Name.Space != "" {
		return false
	}
	switch name {
	case "attributeName":
		return element != "animateMotion" && value == target
	case "values", "from", "to", "by":
		if name != "values" && strings.Contains(value, ";") {
			return false
		}
		for part := range strings.SplitSeq(value, ";") {
			if strings.TrimSpace(part) == "" || !iqSVGAllowedAttribute(xml.Attr{Name: xml.Name{Local: target}, Value: strings.TrimSpace(part)}) {
				return false
			}
		}
		return true
	case "keyTimes", "keySplines", "keyPoints", "begin", "end":
		timing := name == "begin" || name == "end"
		pattern := iqSVGAnimationNumbers
		if timing {
			pattern = iqSVGAnimationTiming
		}
		for part := range strings.SplitSeq(value, ";") {
			part = strings.TrimSpace(part)
			valid := pattern.MatchString(part) || (timing && iqSVGAnimationClock.MatchString(part))
			if !valid || (timing && strings.Contains(strings.ToLower(part), "url(")) {
				return false
			}
		}
		return true
	case "dur", "min", "max", "repeatDur":
		return iqSVGAnimationClock.MatchString(strings.TrimSpace(value)) ||
			(iqSVGAnimationTiming.MatchString(strings.TrimSpace(value)) && !strings.Contains(strings.ToLower(value), "url"))
	case "attributeType", "type", "restart", "repeatCount", "calcMode", "additive", "accumulate", "origin":
		return iqSVGAnimationTiming.MatchString(strings.TrimSpace(value)) && !strings.Contains(strings.ToLower(value), "url")
	case "path":
		return element == "animateMotion" && iqSVGAllowedAttribute(xml.Attr{Name: xml.Name{Local: "d"}, Value: value})
	default:
		return false
	}
}
