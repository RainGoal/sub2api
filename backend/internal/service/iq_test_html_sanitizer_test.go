package service

import (
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestIQTestHTMLExtraction(t *testing.T) {
	for name, input := range map[string]string{
		"fenced":   "Earlier <html><body><p>Ignore me</p></body></html>\n```html\n<p>Keep me</p>\n```\nDone.",
		"doctype":  "Intro <!DOCTYPE html><html><head><title>A title</title></head><body><p>Keep me</p></body></html> Done.",
		"document": "Intro <HTML lang=en><body><p>Keep me</p></body></HTML> Done.",
		"fragment": "<main><p>Keep me</p></main>",
	} {
		t.Run(name, func(t *testing.T) {
			got, mime, valid := iqTestValidateOutput(&domain.IQTestPrompt{RenderMode: "html"}, input)
			require.True(t, valid)
			require.Equal(t, "text/html", mime)
			require.Contains(t, got, "<p>Keep me</p>")
			for _, text := range []string{"Intro", "Earlier", "Ignore me", "Done."} {
				require.NotContains(t, got, text)
			}
			require.True(t, strings.HasPrefix(got, `<!DOCTYPE html><html`))
			require.Contains(t, got, `<head><meta http-equiv="Content-Security-Policy" content="`)
		})
	}
}

func TestIQTestHTMLFallsBackToSVG(t *testing.T) {
	const svg = `<svg viewBox="0 0 100 100"><svg><circle r="20"/></svg><script>shouldNotExecute()</script></svg>`
	for name, input := range map[string]string{
		"fenced":   "解题过程\n```svg\n" + svg + "\n```\nDone.",
		"fragment": "Intro " + svg + " Done.",
	} {
		t.Run(name, func(t *testing.T) {
			artifact, mime, valid := iqTestValidateOutput(&domain.IQTestPrompt{RenderMode: "html"}, input)
			require.True(t, valid)
			require.Equal(t, "text/html", mime)
			require.Contains(t, artifact, `<body><svg viewBox="0 0 100 100"><svg><circle r="20"></circle></svg></svg></body>`)
			require.Contains(t, artifact, "place-items:center")
			require.Contains(t, artifact, "script-src &#39;none&#39;")
			for _, removed := range []string{"解题过程", "Intro", "Done.", "<script", "shouldNotExecute"} {
				require.NotContains(t, artifact, removed)
			}
		})
	}
}

func TestIQTestHTMLSanitizesSVGStyles(t *testing.T) {
	got, err := sanitizeIQTestHTML(`<svg viewBox="0 0 100 100">
		<style><![CDATA[.wheel { filter: url('#shadow'); fill: url("#grad"); }]]></style>
		<style>.external { fill: url("https://example.invalid/grad"); }</style>
		<style>.split { fill: u<!-- split -->rl('https://example.invalid/grad'); }</style>
		<style>.active {}<script>shouldNotExecute()</script></style>
		<circle class="wheel" r="20"/>
		</svg>`)
	require.NoError(t, err)
	require.Contains(t, got, `<style>.wheel { filter: url(&#39;#shadow&#39;); fill: url(&#34;#grad&#34;); }</style>`)
	require.Contains(t, got, `<circle class="wheel" r="20">`)
	for _, removed := range []string{"example.invalid", ".external", ".split", "<script", "shouldNotExecute"} {
		require.NotContains(t, got, removed)
	}
}

func TestIQTestHTMLSanitization(t *testing.T) {
	input := `<!doctype html><html><head>
		<meta http-equiv="refresh" content="0; url=https://example.invalid/">
		<META HTTP-EQUIV="Content-Security-Policy" content="default-src *">
		<base href="https://example.invalid/"><link rel="dns-prefetch" href="//example.invalid">
		<link rel="stylesheet" href="https://example.invalid/stylesheet">
		<style>@keyframes spin { to { transform: rotate(360deg) } }</style>
		<script src="//example.invalid/external.js"></script><script>shouldNotExecute()</script>
		</head><body onload="shouldNotExecute()">
		<iframe src="https://example.invalid/"></iframe><object data="/data"></object><embed src="/embed">
		<applet code="/applet"></applet><portal src="/portal"></portal>
		<form action="/send"><button formaction="/send">Send</button></form>
		<a href="#local" ping="/send">Local label</a><a href="https://example.invalid/" target="_blank">Remote label</a>
		<img src="data:image/png;base64,iVBORw0KGgo=" srcset="//example.invalid/a 2x" onerror="shouldNotExecute()">
		<img src="/same-origin"><img src="data:text/html;base64,AAAA">
		<canvas width="200" height="100"></canvas>
		<svg viewBox="0 0 100 100"><circle cx="50" cy="50" r="20"><animate attributeName="r" values="20;25;20" keyTimes="0;0.5;1" dur="1s"/></circle>
		<a href="https://example.invalid/"><circle><set attributeName="href" to="https://example.invalid/"/></circle></a>
		<foreignObject><iframe src="https://example.invalid/"></iframe></foreignObject></svg>
		</body></html>`
	got, err := sanitizeIQTestHTML(input)
	require.NoError(t, err)
	for _, keep := range []string{"@keyframes spin", `<canvas width="200" height="100">`, `<svg viewBox="0 0 100 100">`, `values="20;25;20"`, `keyTimes="0;0.5;1"`, `src="data:image/png;base64,`, "Local label", "Remote label"} {
		require.Contains(t, got, keep)
	}
	for _, remove := range []string{"example.invalid", "shouldNotExecute", "<base", "<link", "<iframe", "<object", "<embed", "<applet", "<portal", "<script", "<form", "<foreignObject", "href=", "ping=", "srcset=", "data:text/html", "/same-origin", "default-src *", "refresh"} {
		require.NotContains(t, got, remove)
	}
	require.Equal(t, 1, strings.Count(got, "Content-Security-Policy"))
	for _, directive := range []string{"default-src 'none'", "script-src 'none'", "style-src 'unsafe-inline'", "img-src data:", "font-src data:", "media-src data:", "connect-src 'none'", "frame-src 'none'", "object-src 'none'", "base-uri 'none'", "form-action 'none'"} {
		require.Contains(t, got, strings.ReplaceAll(directive, "'", "&#39;"))
	}
}

func TestIQTestHTMLRejectsInvalidOutput(t *testing.T) {
	for _, input := range []string{"plain text", "<!-- <div>hidden</div> -->", "<script>onlyScript()</script>", "<p>" + strings.Repeat("x", iqHTMLSizeLimit) + "</p>", "<p>" + strings.Repeat("&", iqHTMLSizeLimit/2) + "</p>"} {
		artifact, mime, valid := iqTestValidateOutput(&domain.IQTestPrompt{RenderMode: "html"}, input)
		require.Empty(t, artifact)
		require.Empty(t, mime)
		require.False(t, valid)
	}
}

func TestIQTestHTMLPreservesLocalStylesAndDropsExternalStyles(t *testing.T) {
	for _, css := range []string{
		"@import 'https://example.invalid/style.css';",
		".wheel { fill: url(//example.invalid/paint); }",
		".wheel { fill: url(data:image/png;base64,AA); }",
		`.wheel { filter: url('#shadow"); }`,
		`.wheel { filter: url("#broken id"); }`,
		".wheel { width: expression(value); }",
		".wheel { background: url(javascript:ignored); }",
		".wheel { background: image-set('https://example.invalid/paint' 1x); }",
		".wheel { background: \\75rl(https://example.invalid/paint); }",
	} {
		got, err := sanitizeIQTestHTML("<style>" + css + "</style><main>Keep</main>")
		require.NoError(t, err)
		require.NotContains(t, got, css)
		require.Contains(t, got, "<main>Keep</main>")
	}

	const safe = `.wheel { animation: spin 1s linear; filter: url('#shadow'); fill: url("#grad"); clip-path: url(#clip) } @keyframes spin { to { transform: rotate(360deg) } }`
	got, err := sanitizeIQTestHTML("<style>" + safe + "</style><main style=\"background: url(https://example.invalid/paint)\">Keep</main>")
	require.NoError(t, err)
	require.Contains(t, got, safe)
	require.NotContains(t, got, "example.invalid")
}
