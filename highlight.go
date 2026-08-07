package main

import (
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

// lexerFor returns a syntax lexer chosen from the file path, or nil when the
// file type is unknown (the caller then renders plain text).
func lexerFor(path string) chroma.Lexer {
	l := lexers.Match(path)
	if l == nil {
		return nil
	}
	return chroma.Coalesce(l)
}

// tokClass maps a chroma token type to one of the small set of highlight
// classes the page styles. An empty string means "no color" (default
// foreground), which is correct for punctuation and plain identifiers.
func tokClass(t chroma.TokenType) string {
	switch t {
	case chroma.KeywordConstant, chroma.NameConstant, chroma.NameBuiltinPseudo:
		return "n"
	case chroma.NameFunction, chroma.NameFunctionMagic, chroma.NameClass, chroma.NameDecorator:
		return "fn"
	case chroma.NameBuiltin:
		return "k"
	case chroma.NameTag:
		return "tag"
	case chroma.NameAttribute:
		return "n"
	}
	switch t.Category() {
	case chroma.Comment:
		return "c"
	case chroma.Keyword:
		return "k"
	}
	switch t.SubCategory() {
	case chroma.LiteralString:
		return "s"
	case chroma.LiteralNumber:
		return "n"
	}
	return ""
}

// highlightLines tokenizes src and returns one HTML string per line, escaped
// and wrapped in class-tagged spans. want is the expected line count; the
// result is padded or trimmed to it so it always aligns with the diff rows.
// On any lexer error it falls back to plain escaped lines.
func highlightLines(src string, lexer chroma.Lexer, want int) []string {
	plain := func() []string {
		out := make([]string, want)
		lines := strings.Split(src, "\n")
		for i := range out {
			if i < len(lines) {
				out[i] = esc(lines[i])
			}
		}
		return out
	}
	if lexer == nil || want == 0 {
		return plain()
	}
	it, err := lexer.Tokenise(nil, src)
	if err != nil {
		return plain()
	}

	var lines []string
	var cur strings.Builder
	flush := func() {
		lines = append(lines, cur.String())
		cur.Reset()
	}
	for _, tok := range it.Tokens() {
		cls := tokClass(tok.Type)
		parts := strings.Split(tok.Value, "\n")
		for i, p := range parts {
			if i > 0 {
				flush()
			}
			if p == "" {
				continue
			}
			if cls == "" {
				cur.WriteString(esc(p))
			} else {
				cur.WriteString("<span class=hl-" + cls + ">" + esc(p) + "</span>")
			}
		}
	}
	flush()

	// Align to want: chroma may drop a trailing empty line or add one.
	if len(lines) < want {
		fallback := plain()
		for len(lines) < want {
			lines = append(lines, fallback[len(lines)])
		}
	}
	return lines[:want]
}
