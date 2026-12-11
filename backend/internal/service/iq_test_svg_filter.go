package service

import (
	"encoding/xml"
	"regexp"
	"strconv"
	"strings"
)

var iqSVGFilterName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_.-]{0,127}$`)
var iqSVGFilterLength = regexp.MustCompile(`^[+-]?(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:[eE][+-]?[0-9]+)?(?:%|px)?$`)

func iqSVGFilterGeometryAttribute(name string) bool {
	switch name {
	case "x", "y", "width", "height", "dx", "dy":
		return true
	default:
		return false
	}
}

func iqSVGAllowedFilterAttribute(element string, attr xml.Attr) bool {
	if attr.Name.Space != "" || (element != "filter" && !strings.HasPrefix(element, "fe")) {
		return false
	}
	value := attr.Value
	switch attr.Name.Local {
	case "x", "y", "width", "height", "dx", "dy":
		return iqSVGAllowedFilterLength(attr.Name.Local, strings.TrimSpace(value))
	case "in", "in2", "result":
		return iqSVGFilterName.MatchString(value)
	case "stdDeviation":
		return iqSVGFilterNumbers(value, 0, 100, 1, 2)
	case "k1", "k2", "k3", "k4":
		return iqSVGFilterNumbers(value, -100, 100, 1, 1)
	case "values":
		return element == "feColorMatrix" && iqSVGFilterNumbers(value, -1000, 1000, 1, 20)
	case "operator":
		return strings.Contains(" over in out atop xor lighter arithmetic ", " "+value+" ")
	case "type":
		return strings.Contains(" matrix saturate hueRotate luminanceToAlpha ", " "+value+" ")
	case "mode":
		return strings.Contains(" normal multiply screen darken lighten overlay color-dodge color-burn hard-light soft-light difference exclusion hue saturation color luminosity ", " "+value+" ")
	case "filterUnits", "primitiveUnits":
		return value == "userSpaceOnUse" || value == "objectBoundingBox"
	case "flood-color":
		return !strings.Contains(strings.ToLower(value), "url") && iqSVGAllowedCSSValue("flood-color", value)
	case "flood-opacity":
		return iqSVGFilterNumbers(value, 0, 1, 1, 1) || strings.HasSuffix(value, "%") && iqSVGFilterNumbers(strings.TrimSuffix(value, "%"), 0, 100, 1, 1)
	case "color-interpolation-filters":
		return value == "auto" || value == "sRGB" || value == "linearRGB"
	default:
		return false
	}
}

func iqSVGAllowedFilterLength(name, value string) bool {
	if !iqSVGFilterLength.MatchString(value) {
		return false
	}
	limit := 4096.0
	if strings.HasSuffix(value, "%") {
		limit = 300
		value = strings.TrimSuffix(value, "%")
	}
	value = strings.TrimSuffix(value, "px")
	minimum := -limit
	if name == "width" || name == "height" {
		minimum = 0
	}
	return iqSVGFilterNumbers(value, minimum, limit, 1, 1)
}

func iqSVGFilterNumbers(value string, low, high float64, minCount, maxCount int) bool {
	if !iqSVGAnimationNumbers.MatchString(value) {
		return false
	}
	parts := strings.Fields(strings.ReplaceAll(value, ",", " "))
	if len(parts) < minCount || len(parts) > maxCount {
		return false
	}
	for _, part := range parts {
		number, err := strconv.ParseFloat(part, 64)
		if err != nil || number < low || number > high {
			return false
		}
	}
	return true
}
