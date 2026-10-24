package style

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	"github.com/andybalholm/cascadia"
	"github.com/psilva261/mycel"
	log "github.com/psilva261/mycel/logger"
	"github.com/tdewolff/parse/v2"
	"github.com/tdewolff/parse/v2/css"
)

// Sheet represents a stylesheet with rules.
//
// structs inspired by now discontinued github.com/aymerick/douceur
type Sheet struct {
	Rules []Rule
}

type Rule struct {
	Prelude       string
	Selectors     []Selector
	Declarations  []Declaration
	Rules         []Rule
	IsHover       bool
	PseudoElement string
}

type Selector struct {
	Val string
}

type Declaration struct {
	Important   bool
	Specificity cascadia.Specificity
	Prop        string
	Val         string
	// SourceProp and SourceIndex preserve where a longhand value came from
	// when a shorthand expands into multiple declarations. random() uses this
	// to keep a stable cache key per source value index.
	SourceProp  string
	SourceIndex int
}

func Preprocess(s string) (bs []byte, ct mycel.ContentType, imports []string, err error) {
	buf := bytes.NewBufferString("")
	l := css.NewLexer(parse.NewInputString(s))
	ct.MediaType = "text/css"
	ct.Params = make(map[string]string)
	at := ""
	for {
		tt, data := l.Next()
		if tt == css.ErrorToken {
			if err != io.EOF {
				err = l.Err()
			}
			break
		}
		if d := string(data); tt == css.AtKeywordToken && (d == "@charset" || d == "@import") {
			at = d
		} else if tt == css.SemicolonToken {
			at = ""
		}
		switch at {
		case "@charset":
			if tt == css.StringToken {
				ct.Params["charset"] = string(data)
			}
		case "@import":
			if tt == css.StringToken || tt == css.URLToken {
				imports = append(imports, parseUrl(string(data)))
			}
		default:
			buf.Write(data)
		}
	}
	return buf.Bytes(), ct, imports, nil
}

func parseUrl(u string) string {
	u = strings.TrimPrefix(u, "url(")
	u = strings.TrimSuffix(u, ")")
	u = strings.ReplaceAll(u, `'`, ``)
	u = strings.ReplaceAll(u, `"`, ``)
	return u
}

func Parse(str string, inline bool) (s Sheet, err error) {
	str = stripStrayRuleSemicolons(str)
	s.Rules = make([]Rule, 0, 1000)
	stack := make([]Rule, 0, 2)
	selectors := make([]Selector, 0, 1)
	bs, ct, imports, err := Preprocess(str)
	if err != nil {
		return s, fmt.Errorf("preprocess: %v", err)
	}
	for _, imp := range imports {
		log.Infof("skipping import %v", imp)
	}
	p := css.NewParser(parse.NewInputString(ct.Utf8(bs)), inline)
	if inline {
		stack = append(stack, Rule{})
		defer func() {
			s.Rules = append(s.Rules, stack[0])
		}()
	}
	for {
		gt, _, data := p.Next()
		switch gt {
		case css.ErrorGrammar:
			if err := p.Err(); err == io.EOF {
				return s, nil
			} else {
				return s, fmt.Errorf("next: %v", err)
			}
		case css.QualifiedRuleGrammar:
			sel := Selector{}
			for _, val := range p.Values() {
				sel.Val += string(val.Data)
			}
			selectors = append(selectors, sel)
		case css.AtRuleGrammar, css.BeginAtRuleGrammar, css.BeginRulesetGrammar, css.DeclarationGrammar, css.CustomPropertyGrammar:
			var d Declaration
			if gt == css.BeginRulesetGrammar || gt == css.BeginAtRuleGrammar || gt == css.AtRuleGrammar {
				// TODO: why also gt == css.AtRuleGrammar? some sites crash otherwise
				stack = append(stack, Rule{})
			}
			r := &(stack[len(stack)-1])
			if gt == css.DeclarationGrammar || gt == css.CustomPropertyGrammar {
				d.Prop = string(data)
			}
			if gt == css.BeginAtRuleGrammar {
				r.Prelude = string(data)
			}
			vals := p.Values()
			for i, val := range vals {
				if gt == css.DeclarationGrammar || gt == css.CustomPropertyGrammar {
					if string(val.Data) == "!" && len(vals) == i+2 && string(vals[i+1].Data) == "important" {
						d.Important = true
						break
					} else {
						d.Val += string(val.Data)
					}
				} else if gt == css.BeginRulesetGrammar {
					if i == 0 {
						sel := Selector{
							Val: string(val.Data),
						}
						selectors = append(selectors, sel)
					} else {
						selectors[len(selectors)-1].Val += string(val.Data)
					}
				} else if gt == css.BeginAtRuleGrammar {
					r.Prelude += string(val.Data)
				} else {
				}
			}
			if gt == css.DeclarationGrammar || gt == css.CustomPropertyGrammar {
				d.Val = strings.TrimSpace(d.Val)
				if !strings.HasPrefix(d.Val, ":") {
					r.Declarations = append(r.Declarations, d)
				}
			}
		case css.EndRulesetGrammar, css.EndAtRuleGrammar:
			var r Rule
			if len(stack) == 1 {
				r, stack = stack[len(stack)-1], stack[:len(stack)-1]
				r.Selectors = append([]Selector{}, selectors...)
				s.Rules = append(s.Rules, r)
			} else {
				p := &(stack[len(stack)-2])
				r, stack = stack[len(stack)-1], stack[:len(stack)-1]
				r.Selectors = append([]Selector{}, selectors...)
				p.Rules = append(p.Rules, r)
			}

			selectors = make([]Selector, 0, 1)
		case css.CommentGrammar:
		}
	}
}

// stripStrayRuleSemicolons removes semicolons that directly follow a closing
// brace. They are harmless in CSS but some parsers reject them.
func stripStrayRuleSemicolons(s string) string {
	var sb strings.Builder
	var quote byte
	lineComment, blockComment, escaped := false, false, false
	lastSig := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if lineComment {
			sb.WriteByte(c)
			if c == '\n' {
				lineComment = false
			}
			continue
		}
		if blockComment {
			sb.WriteByte(c)
			if c == '*' && i+1 < len(s) && s[i+1] == '/' {
				sb.WriteByte('/')
				i++
				blockComment = false
			}
			continue
		}
		if quote != 0 {
			sb.WriteByte(c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == quote {
				quote = 0
			}
			continue
		}
		if c == '/' && i+1 < len(s) {
			if s[i+1] == '/' {
				lineComment = true
				sb.WriteByte(c)
				continue
			}
			if s[i+1] == '*' {
				blockComment = true
				sb.WriteByte(c)
				continue
			}
		}
		if c == '"' || c == '\'' {
			quote = c
			sb.WriteByte(c)
			lastSig = c
			continue
		}
		if c == ';' && lastSig == '}' {
			continue
		}
		sb.WriteByte(c)
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			lastSig = c
		}
	}
	return sb.String()
}
