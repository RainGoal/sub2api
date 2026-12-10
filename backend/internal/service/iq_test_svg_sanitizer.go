package service

import (
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"strings"
)

const iqSVGNamespace = "http://www.w3.org/2000/svg"
const iqSVGSizeLimit = 128 << 10

var errIQSVG = errors.New("invalid or oversized SVG")
var iqSVGStart = regexp.MustCompile(`<svg[\t\r\n >]`)
var iqSVGFragment = regexp.MustCompile(`^url\(#[a-zA-Z_][a-zA-Z0-9_.-]*\)$`)

const iqSVGElements = " svg g defs symbol path rect circle ellipse line polyline polygon text tspan title desc linearGradient radialGradient stop clipPath mask pattern marker "
const iqSVGAttributes = " id version viewBox preserveAspectRatio x y x1 x2 y1 y2 cx cy r rx ry fx fy fr width height d points transform fill fill-opacity fill-rule stroke stroke-width stroke-opacity stroke-linecap stroke-linejoin stroke-miterlimit stroke-dasharray stroke-dashoffset clip-path clip-rule mask opacity color vector-effect gradientUnits gradientTransform offset stop-color stop-opacity spreadMethod patternUnits patternContentUnits patternTransform maskUnits maskContentUnits clipPathUnits marker-start marker-mid marker-end markerWidth markerHeight markerUnits refX refY orient font-family font-size font-style font-weight text-anchor dominant-baseline alignment-baseline dx dy rotate textLength lengthAdjust visibility display "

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
			if skipped > 0 || !iqSVGAllowedElement(node.Name) {
				skipped++
				continue
			}
			if len(stack) == 0 && node.Name.Local != "svg" {
				return "", errIQSVG
			}
			safe := xml.StartElement{Name: xml.Name{Local: node.Name.Local}}
			if len(stack) == 0 {
				safe.Attr = append(safe.Attr, xml.Attr{Name: xml.Name{Local: "xmlns"}, Value: iqSVGNamespace})
			}
			seen := make(map[string]bool, len(node.Attr))
			for _, attr := range node.Attr {
				if seen[attr.Name.Local] && attr.Name.Space == "" {
					return "", errIQSVG
				}
				if iqSVGAllowedAttribute(attr) {
					seen[attr.Name.Local] = true
					safe.Attr = append(safe.Attr, attr)
				}
			}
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
			if len(stack) == 0 && err == nil {
				if err = encoder.Flush(); err == nil && clean.Len() <= iqSVGSizeLimit {
					return clean.String(), nil
				}
				return "", errIQSVG
			}
		case xml.CharData:
			if skipped == 0 {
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

func iqSVGAllowedAttribute(attr xml.Attr) bool {
	if attr.Name.Space != "" || !strings.Contains(iqSVGAttributes, " "+attr.Name.Local+" ") {
		return false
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
