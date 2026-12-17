// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"bytes"
	"fmt"
	"html"
	"regexp"
	"strings"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

var (
	dataImagePattern    = regexp.MustCompile(`(?i)data\s*:\s*image/`)
	markdownImageSyntax = regexp.MustCompile(`!\[[^]]*]\([^)]+\)`)
	rawHTMLTagPattern   = regexp.MustCompile(`(?i)<\s*(script|iframe|object|embed|img|svg|picture|video|audio|source|form|input|button|style|link|meta)\b`)
	inlineHandlerAttr   = regexp.MustCompile(`(?i)\bon[a-z]+\s*=`)
	unsafeURIScheme     = regexp.MustCompile(`(?i)(javascript|vbscript|data)\s*:`)
	stripHTMLTags       = regexp.MustCompile(`<[^>]+>`)
)

// CompileResult holds the sanitized HTML output and non-blocking policy notices
// returned by [MarkdownCompiler.Compile].
type CompileResult struct {
	// NormalizedMarkdown holds the trimmed Markdown input.
	NormalizedMarkdown string

	// RenderedHTML holds the allow-list sanitized HTML produced by goldmark +
	// bluemonday.
	RenderedHTML string

	// PolicyWarnings lists any non-blocking sanitization notices (such as
	// stripped unsafe tags or script URIs).
	PolicyWarnings []string
}

// MarkdownCompiler compiles SYSTEM_ADMIN-authored Markdown server-side in pure
// Go using goldmark and filters the output through a strict bluemonday HTML
// allow-list policy plus PrincessPink's zero-violence, zero-nudity, and
// zero-arbitrary-image-upload checks (ADR-0011, ADR-0013 §4.3).
type MarkdownCompiler struct {
	md     goldmark.Markdown
	policy *bluemonday.Policy
}

// NewMarkdownCompiler constructs a concurrency-safe [MarkdownCompiler].
func NewMarkdownCompiler() *MarkdownCompiler {
	md := goldmark.New(
		// Omit goldmark/renderer/html.WithUnsafe so raw HTML blocks and inline HTML
		// are suppressed ahead of bluemonday defense-in-depth sanitization.
		goldmark.WithExtensions(extension.GFM),
	)

	policy := bluemonday.NewPolicy()
	policy.AllowElements(
		"h1", "h2", "h3", "h4", "h5", "h6",
		"p", "br", "hr", "blockquote", "pre", "code", "div", "span",
		"ul", "ol", "li", "dl", "dt", "dd",
		"strong", "b", "em", "i", "u", "s", "del", "ins", "mark",
		"abbr", "sup", "sub", "kbd", "samp", "var", "cite", "q",
		"table", "thead", "tbody", "tfoot", "tr", "th", "td", "caption", "colgroup", "col",
		"a",
	)
	policy.AllowAttrs("title").OnElements("abbr", "a")
	policy.AllowAttrs("href").OnElements("a")
	policy.AllowAttrs("colspan", "rowspan").Matching(regexp.MustCompile(`^[1-9][0-9]{0,2}$`)).OnElements("th", "td", "col")
	policy.AllowAttrs("scope").Matching(regexp.MustCompile(`^(col|row|colgroup|rowgroup)$`)).OnElements("th")
	policy.AllowRelativeURLs(true)
	policy.AllowURLSchemes("http", "https", "mailto")
	policy.RequireNoReferrerOnFullyQualifiedLinks(true)

	return &MarkdownCompiler{
		md:     md,
		policy: policy,
	}
}

// Compile compiles rawMarkdown into sanitized HTML and checks both raw and
// rendered plain text against PrincessPink's content-safety policy.
func (c *MarkdownCompiler) Compile(rawMarkdown string) (CompileResult, error) {
	if c == nil || c.md == nil || c.policy == nil {
		return CompileResult{}, fmt.Errorf("%w: markdown compiler is not initialized", ErrFailedPrecondition)
	}

	normalized := strings.TrimSpace(rawMarkdown)
	if normalized == "" {
		return CompileResult{}, fmt.Errorf("%w: content_markdown must not be empty", ErrInvalidArgument)
	}
	if len(normalized) > maxMarkdownBytes {
		return CompileResult{}, fmt.Errorf("%w: content_markdown exceeds %d bytes", ErrInvalidArgument, maxMarkdownBytes)
	}
	if containsControlChars(normalized) {
		return CompileResult{}, fmt.Errorf("%w: content_markdown contains forbidden control characters", ErrInvalidArgument)
	}

	// Reject explicit arbitrary image uploads (inline data:image URIs or Markdown
	// image syntax) per ADR-0013 §4.3 ("No Arbitrary Image Uploads").
	if dataImagePattern.MatchString(normalized) {
		return CompileResult{}, fmt.Errorf("%w: inline image uploads (data:image/) are forbidden", ErrPolicyViolation)
	}
	if markdownImageSyntax.MatchString(normalized) {
		return CompileResult{}, fmt.Errorf("%w: arbitrary Markdown image embeds are forbidden (only bundled static theme assets are permitted)", ErrPolicyViolation)
	}

	if err := ValidateContentPolicy("content_markdown", normalized); err != nil {
		return CompileResult{}, err
	}

	var warnings []string
	if rawHTMLTagPattern.MatchString(normalized) {
		warnings = append(warnings, "disallowed raw HTML tags (scripts, frames, media, or images) were stripped by the sanitizer")
	}
	if inlineHandlerAttr.MatchString(normalized) {
		warnings = append(warnings, "inline HTML event handlers were stripped by the sanitizer")
	}
	if unsafeURIScheme.MatchString(normalized) {
		warnings = append(warnings, "unsafe URI schemes (javascript:, vbscript:, data:) were stripped by the sanitizer")
	}

	var rawBuf bytes.Buffer
	if err := c.md.Convert([]byte(normalized), &rawBuf); err != nil {
		return CompileResult{}, fmt.Errorf("compile markdown: %w", err)
	}

	unsanitized := rawBuf.String()
	sanitized := strings.TrimSpace(c.policy.Sanitize(unsanitized))
	if sanitized == "" {
		return CompileResult{}, fmt.Errorf("%w: compiled HTML is empty after sanitization", ErrInvalidArgument)
	}

	if len(warnings) == 0 && strings.TrimSpace(unsanitized) != sanitized {
		warnings = append(warnings, "non-allow-listed HTML markup or attributes were normalized by the sanitizer")
	}

	// Re-check rendered plain text so obfuscated Markdown formatting cannot bypass
	// zero-violence / zero-nudity filtering.
	plainText := html.UnescapeString(stripHTMLTags.ReplaceAllString(sanitized, " "))
	if err := ValidateContentPolicy("rendered_html", plainText); err != nil {
		return CompileResult{}, err
	}

	return CompileResult{
		NormalizedMarkdown: normalized,
		RenderedHTML:       sanitized,
		PolicyWarnings:     warnings,
	}, nil
}
