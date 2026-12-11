package service

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIQTestSVGAndHTMLPreserveSafePresentation(t *testing.T) {
	const drawing = `<svg xmlns:xlink="http://www.w3.org/1999/xlink"><defs>
		<path id="spoke" d="M0 0 L50 50"/>
		<filter id="shadow" x="-20%" y="-20%" width="140%" height="140%" filterUnits="objectBoundingBox" primitiveUnits="userSpaceOnUse">
			<feDropShadow in="SourceGraphic" dx="2" dy="3" stdDeviation="2 3" flood-color="#333" flood-opacity="0.5" result="shadowed"/>
			<feGaussianBlur in="shadowed" stdDeviation="1" result="blurred"/>
			<feOffset in="blurred" dx="2" dy="3" result="offset"/>
			<feMerge><feMergeNode in="offset"/><feMergeNode in="SourceGraphic"/></feMerge>
			<feFlood flood-color="#008" flood-opacity="50%" result="color"/>
			<feComposite in="color" in2="SourceGraphic" operator="arithmetic" k1="0" k2="1" k3="0" k4="0"/>
			<feColorMatrix type="saturate" values="0.5"/>
			<feBlend in="SourceGraphic" in2="offset" mode="multiply"/>
		</filter></defs>
		<g class="wheel wheel_2" style="transform-origin: center; animation: spin 4s linear infinite; fill: #f04; filter: url(#shadow) drop-shadow(1px 2px 3px rgba(0, 0, 0, 0.4)) blur(1px)"
			transform-origin="50% 50%" transform-box="fill-box" paint-order="stroke fill" shape-rendering="geometricPrecision" filter="url(#shadow)">
			<use href="#spoke"/><use xlink:href="#spoke"/><use xlink:href="#ignored" href="#spoke"/>
		</g></svg>`
	const stylesheet = `<style>.wheel { animation: spin 4s linear infinite; fill: #06f } @keyframes spin { to { transform: rotate(360deg) } }</style>`
	for _, html := range []bool{false, true} {
		var got string
		var err error
		if html {
			got, err = sanitizeIQTestHTML(stylesheet + drawing)
			require.Contains(t, got, `.wheel { animation: spin 4s linear infinite; fill: #06f }`)
			require.Contains(t, got, `@keyframes spin { to { transform: rotate(360deg) } }`)
		} else {
			got, err = sanitizeIQTestSVG(drawing)
		}
		require.NoError(t, err)
		for _, keep := range []string{`class="wheel wheel_2"`, `style="transform-origin: center; animation: spin 4s linear infinite; fill: #f04; filter: url(#shadow) drop-shadow(1px 2px 3px rgba(0, 0, 0, 0.4)) blur(1px)"`,
			`transform-origin="50% 50%"`, `transform-box="fill-box"`, `paint-order="stroke fill"`, `shape-rendering="geometricPrecision"`, `filter="url(#shadow)"`,
			`x="-20%"`, `width="140%"`, `filterUnits="objectBoundingBox"`, `primitiveUnits="userSpaceOnUse"`,
			`<feDropShadow in="SourceGraphic" dx="2" dy="3" stdDeviation="2 3" flood-color="#333" flood-opacity="0.5" result="shadowed"`,
			`<feGaussianBlur in="shadowed"`, `<feOffset in="blurred"`, `<feMerge>`, `<feMergeNode in="offset"`, `<feFlood flood-color="#008" flood-opacity="50%"`,
			`<feComposite in="color" in2="SourceGraphic" operator="arithmetic" k1="0" k2="1" k3="0" k4="0"`, `<feColorMatrix type="saturate" values="0.5"`, `<feBlend in="SourceGraphic" in2="offset" mode="multiply"`} {
			require.Contains(t, got, keep)
		}
		require.Equal(t, 3, strings.Count(got, `<use href="#spoke"`))
		require.NotContains(t, got, "ignored")
	}
}

func TestIQTestSVGAndHTMLRejectUnsafeReferencesAndStyles(t *testing.T) {
	unsafe := `<svg><defs><path id="spoke" d="M0 0 L1 1"/><feImage href="https://example.invalid/a"/></defs><script>bad()</script><use href="https://example.invalid/a"/><use href="#spoke" style="fill: url(https://example.invalid/x); animation: expression(alert(1)); background-image: url(data:image/png;base64,AAAA); filter: url(#safe); stroke: javascript:alert(1); color: red"/></svg>`
	got, err := sanitizeIQTestSVG(unsafe)
	require.NoError(t, err)
	require.Contains(t, got, `<use href="#spoke" style="filter: url(#safe); color: red"`)
	for _, remove := range []string{"example.invalid", "<feImage", "<script", "expression", "javascript", "data:image", "fill:"} {
		require.NotContains(t, got, remove)
	}

	tooMany := `<svg><path id="spoke" d="M0 0 L1 1"/>` + strings.Repeat(`<use href="#spoke"/>`, iqSVGUseLimit+1) + `</svg>`
	got, err = sanitizeIQTestSVG(tooMany)
	require.NoError(t, err)
	require.Equal(t, iqSVGUseLimit, strings.Count(got, "<use "))
	got, err = sanitizeIQTestHTML(`<html><head></head><body>` + tooMany + `</body></html>`)
	require.NoError(t, err)
	require.Equal(t, iqSVGUseLimit, strings.Count(got, "<use "))

	var nested strings.Builder
	_, _ = nested.WriteString(`<svg><defs><path id="level0" d="M0 0 L1 1"/>`)
	for level := 1; level <= 15; level++ {
		_, _ = nested.WriteString(`<g id="level` + strconv.Itoa(level) + `"><use href="#level` + strconv.Itoa(level-1) + `"/><use href="#level` + strconv.Itoa(level-1) + `"/></g>`)
	}
	_, _ = nested.WriteString(`</defs><use href="#level15"/></svg>`)
	_, err = sanitizeIQTestSVG(nested.String())
	require.Error(t, err)

	htmlUnsafe, err := sanitizeIQTestHTML(`<html><head></head><body>` + unsafe + `</body></html>`)
	require.NoError(t, err)
	require.Contains(t, htmlUnsafe, `style="filter: url(#safe); color: red"`)
	for _, remove := range []string{"example.invalid", "expression", "javascript:"} {
		require.NotContains(t, htmlUnsafe, remove)
	}
}
