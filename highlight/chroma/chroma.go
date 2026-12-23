// Package chroma is a pure Go highlighting engine using chroma lexers.
package chroma

import (
	"context"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"

	"github.com/jim-ww/vii/highlight"
)

// Engine highlights with chroma.
type Engine struct{}

var _ highlight.Engine = Engine{}

// aliases maps language names (package lang) to chroma lexer names
// where they differ.
var aliases = map[string]string{
	"tsx":           "tsx",
	"jsx":           "javascript",
	"jsonc":         "json",
	"dockercompose": "yaml",
	"zsh":           "bash",
	"make":          "makefile",
	"gomod":         "go",
	"cpp":           "c++",
}

func lexer(lang string) chroma.Lexer {
	name := lang
	if a, ok := aliases[lang]; ok {
		name = a
	}
	l := lexers.Get(name)
	if l == nil || l == lexers.Fallback {
		return nil
	}
	return chroma.Coalesce(l)
}

func (Engine) Name() string { return "chroma" }

func (Engine) Supports(lang string) bool { return lexer(lang) != nil }

// Highlight tokenizes src. It checks for cancellation as it goes.
func (Engine) Highlight(ctx context.Context, lang string, src []byte) ([]highlight.Span, error) {
	l := lexer(lang)
	if l == nil {
		return nil, nil
	}
	it, err := l.Tokenise(nil, string(src))
	if err != nil {
		return nil, err
	}
	var spans []highlight.Span
	var off int64
	n := 0
	for tok := it(); tok != chroma.EOF; tok = it() {
		if n++; n%4096 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		end := off + int64(len(tok.Value))
		if t := token(tok.Type); t != highlight.None && end > off {
			if k := len(spans) - 1; k >= 0 && spans[k].Token == t && spans[k].End == off {
				spans[k].End = end
			} else {
				spans = append(spans, highlight.Span{Start: off, End: end, Token: t})
			}
		}
		off = end
	}
	return spans, nil
}

// token maps a chroma token type to the shared vocabulary.
func token(t chroma.TokenType) highlight.Token {
	switch {
	case t == chroma.NameFunction || t == chroma.NameFunctionMagic:
		return highlight.Function
	case t == chroma.NameBuiltin || t == chroma.NameBuiltinPseudo:
		return highlight.Builtin
	case t == chroma.NameClass || t == chroma.KeywordType:
		return highlight.Type
	case t == chroma.NameTag:
		return highlight.Tag
	case t == chroma.NameAttribute:
		return highlight.Attribute
	case t == chroma.NameNamespace:
		return highlight.Namespace
	case t == chroma.NameConstant || t == chroma.KeywordConstant:
		return highlight.Constant
	case t == chroma.NameDecorator:
		return highlight.Preproc
	case t == chroma.NameProperty:
		return highlight.Property
	case t == chroma.LiteralStringEscape:
		return highlight.Escape
	case t == chroma.LiteralStringRegex:
		return highlight.Regexp
	case t == chroma.GenericHeading || t == chroma.GenericSubheading:
		return highlight.Heading
	case t == chroma.GenericEmph:
		return highlight.Emphasis
	case t == chroma.GenericStrong:
		return highlight.Strong
	case t == chroma.GenericInserted:
		return highlight.Added
	case t == chroma.GenericDeleted:
		return highlight.Deleted
	case t == chroma.Error || t == chroma.GenericError:
		return highlight.Error
	case t.InCategory(chroma.Comment):
		if t.InSubCategory(chroma.CommentPreproc) {
			return highlight.Preproc
		}
		return highlight.Comment
	case t.InCategory(chroma.Keyword):
		return highlight.Keyword
	case t.InSubCategory(chroma.LiteralString):
		return highlight.String
	case t.InSubCategory(chroma.LiteralNumber):
		return highlight.Number
	case t.InCategory(chroma.Operator):
		return highlight.Operator
	case t.InCategory(chroma.Punctuation):
		return highlight.Punctuation
	case t.InCategory(chroma.Literal):
		return highlight.Constant
	}
	return highlight.None
}
