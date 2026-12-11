package service

import (
	"regexp"
	"strings"
)

const iqSVGStyleProperties = " fill fill-opacity fill-rule stroke stroke-width stroke-opacity stroke-linecap stroke-linejoin stroke-miterlimit stroke-dasharray stroke-dashoffset opacity transform transform-origin transform-box animation animation-name animation-duration animation-delay animation-timing-function animation-iteration-count animation-direction animation-fill-mode animation-play-state animation-composition filter mix-blend-mode paint-order shape-rendering vector-effect display visibility font font-family font-size font-style font-weight font-stretch font-variant font-kerning letter-spacing word-spacing line-height text-anchor text-align text-decoration text-transform dominant-baseline alignment-baseline color stop-color stop-opacity flood-color flood-opacity clip-path mask marker-start marker-mid marker-end "
const iqSVGStyleFunctions = " rgb rgba hsl hsla hwb lab lch oklab oklch color matrix matrix3d translate translatex translatey translatez translate3d scale scalex scaley scalez scale3d rotate rotatex rotatey rotatez rotate3d skew skewx skewy perspective cubic-bezier steps linear calc min max clamp "
const iqSVGStyleFilterFunctions = " blur brightness contrast drop-shadow grayscale hue-rotate invert opacity saturate sepia "

var iqSVGStyleValue = regexp.MustCompile(`^[A-Za-z0-9_+.,%#/'"!*() \t\r\n-]+$`)
var iqSVGStyleFunction = regexp.MustCompile(`([a-z0-9_-]+)\s*\(`)

func iqSVGInlineStyle(style string) string {
	var safe []string
	for declaration := range strings.SplitSeq(style, ";") {
		property, value, ok := strings.Cut(declaration, ":")
		if !ok {
			continue
		}
		property = strings.ToLower(strings.TrimSpace(property))
		value = strings.TrimSpace(value)
		if !strings.Contains(iqSVGStyleProperties, " "+property+" ") || !iqSVGAllowedCSSValue(property, value) {
			continue
		}
		safe = append(safe, property+": "+value)
	}
	return strings.Join(safe, "; ")
}

func iqSVGAllowedCSSValue(property, value string) bool {
	if !iqSVGStyleValue.MatchString(value) || strings.Contains(value, "/*") || strings.Contains(value, "*/") {
		return false
	}
	lower := strings.ToLower(value)
	for _, match := range iqSVGStyleFunction.FindAllStringSubmatchIndex(lower, -1) {
		name := lower[match[2]:match[3]]
		switch {
		case name == "url":
			if !iqSVGAllowedCSSFragment(property, lower[match[0]:]) {
				return false
			}
		case strings.Contains(iqSVGStyleFunctions, " "+name+" "):
		case property == "filter" && strings.Contains(iqSVGStyleFilterFunctions, " "+name+" "):
		default:
			return false
		}
	}
	return true
}

func iqSVGAllowedCSSFragment(property, value string) bool {
	switch property {
	case "fill", "stroke", "filter", "clip-path", "mask", "marker-start", "marker-mid", "marker-end":
		end := strings.IndexByte(value, ')')
		return end >= 0 && iqSVGFragment.MatchString(value[:end+1])
	default:
		return false
	}
}
