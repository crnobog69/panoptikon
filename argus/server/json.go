package server

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// node is a JSON value that remembers the order of its keys and where it stood in the file,
// so config.json keeps its order when Argus writes it and errors can name the line.
type node struct {
	kind byte // '{' '[' '"' '0' 'b' 'n'
	line int
	str  string // text of a string or a number
	b    bool
	keys []string
	kids []*node
}

type lineError struct {
	Line int    `json:"line"`
	Msg  string `json:"msg"`
}

func (e *lineError) Error() string {
	if e.Line == 0 {
		return e.Msg
	}
	return fmt.Sprintf("Ред %d: %s", e.Line, e.Msg)
}

func (n *node) fail(f string, a ...any) error { return &lineError{n.line, fmt.Sprintf(f, a...)} }

func (n *node) get(key string) *node {
	if n == nil || n.kind != '{' {
		return nil
	}
	for i, k := range n.keys {
		if k == key {
			return n.kids[i]
		}
	}
	return nil
}

func (n *node) set(key string, v *node) {
	for i, k := range n.keys {
		if k == key {
			n.kids[i] = v
			return
		}
	}
	n.keys, n.kids = append(n.keys, key), append(n.kids, v)
}

func (n *node) drop(key string) {
	for i, k := range n.keys {
		if k == key {
			n.keys, n.kids = append(n.keys[:i:i], n.keys[i+1:]...), append(n.kids[:i:i], n.kids[i+1:]...)
			return
		}
	}
}

func text(s string) *node { return &node{kind: '"', str: s} }
func object(kv ...any) *node {
	o := &node{kind: '{'}
	for i := 0; i < len(kv); i += 2 {
		o.set(kv[i].(string), kv[i+1].(*node))
	}
	return o
}

type parser struct {
	s    string
	i    int
	line int
	deep int
}

func parseJSON(s string) (*node, error) {
	p := &parser{s: strings.TrimPrefix(s, "\ufeff"), line: 1}
	n, err := p.value()
	if err != nil {
		return nil, err
	}
	p.space()
	if p.i < len(p.s) {
		return nil, p.fail("вишак текста после краја")
	}
	return n, nil
}

func (p *parser) fail(f string, a ...any) error { return &lineError{p.line, fmt.Sprintf(f, a...)} }

func (p *parser) space() {
	for p.i < len(p.s) {
		switch p.s[p.i] {
		case '\n':
			p.line++
		case ' ', '\t', '\r':
		default:
			return
		}
		p.i++
	}
}

func (p *parser) value() (*node, error) {
	p.space()
	if p.i >= len(p.s) {
		return nil, p.fail("текст се прекида пре краја")
	}
	if p.deep++; p.deep > 32 {
		return nil, p.fail("превише угнежђених заграда")
	}
	defer func() { p.deep-- }()
	n := &node{line: p.line}
	switch c := p.s[p.i]; {
	case c == '{' || c == '[':
		n.kind = c
		end := byte('}')
		if c == '[' {
			end = ']'
		}
		p.i++
		for first := true; ; first = false {
			p.space()
			if p.i < len(p.s) && p.s[p.i] == end {
				p.i++
				return n, nil
			}
			if !first {
				if p.i >= len(p.s) || p.s[p.i] != ',' {
					return nil, p.fail("недостаје зарез или %c", end)
				}
				p.i++
				p.space()
				if p.i < len(p.s) && p.s[p.i] == end {
					return nil, p.fail("вишак зареза испред %c", end)
				}
			}
			if c == '{' {
				if p.i >= len(p.s) || p.s[p.i] != '"' {
					return nil, p.fail("назив поља мора бити под наводницима")
				}
				key, err := p.quoted()
				if err != nil {
					return nil, err
				}
				if n.get(key) != nil {
					return nil, p.fail("поље %s је уписано два пута", key)
				}
				p.space()
				if p.i >= len(p.s) || p.s[p.i] != ':' {
					return nil, p.fail("недостаје : после %s", key)
				}
				p.i++
				v, err := p.value()
				if err != nil {
					return nil, err
				}
				n.keys, n.kids = append(n.keys, key), append(n.kids, v)
				continue
			}
			v, err := p.value()
			if err != nil {
				return nil, err
			}
			n.kids = append(n.kids, v)
		}
	case c == '"':
		s, err := p.quoted()
		n.kind, n.str = '"', s
		return n, err
	case strings.HasPrefix(p.s[p.i:], "true"):
		n.kind, n.b, p.i = 'b', true, p.i+4
	case strings.HasPrefix(p.s[p.i:], "false"):
		n.kind, p.i = 'b', p.i+5
	case strings.HasPrefix(p.s[p.i:], "null"):
		n.kind, p.i = 'n', p.i+4
	case c == '-' || c >= '0' && c <= '9':
		j := p.i
		for j < len(p.s) && strings.IndexByte("+-0123456789.eE", p.s[j]) >= 0 {
			j++
		}
		n.kind, n.str = '0', p.s[p.i:j]
		if !json.Valid([]byte(n.str)) {
			return nil, p.fail("%s није исправан број", n.str)
		}
		p.i = j
	default:
		r, _ := utf8.DecodeRuneInString(p.s[p.i:])
		return nil, p.fail("неочекиван знак %q", r)
	}
	return n, nil
}

func (p *parser) quoted() (string, error) {
	for j := p.i + 1; j < len(p.s); j++ {
		switch p.s[j] {
		case '\\':
			j++
		case '\n':
			return "", p.fail("недостаје наводник на крају реда")
		case '"':
			var s string
			if json.Unmarshal([]byte(p.s[p.i:j+1]), &s) != nil {
				return "", p.fail("неисправан текст под наводницима")
			}
			p.i = j + 1
			return s, nil
		}
	}
	return "", p.fail("недостаје наводник на крају")
}

func quote(s string) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

func (n *node) inline() string {
	switch n.kind {
	case '"':
		return quote(n.str)
	case '0':
		return n.str
	case 'b':
		return strconv.FormatBool(n.b)
	case '[', '{':
		parts := make([]string, len(n.kids))
		for i, k := range n.kids {
			if parts[i] = k.inline(); n.kind == '{' {
				parts[i] = quote(n.keys[i]) + ": " + parts[i]
			}
		}
		if s := strings.Join(parts, ", "); n.kind == '[' {
			return "[" + s + "]"
		} else if s != "" {
			return "{ " + s + " }"
		}
		return "{}"
	}
	return "null"
}

// print writes sections on lines of their own and small records on one line.
func (n *node) print(depth int) string {
	flat := true
	for _, k := range n.kids {
		if k.kind == '{' || (k.kind == '[' && depth < 1) {
			flat = false
		}
	}
	if one := n.inline(); len(n.kids) == 0 || (flat && depth > 1 && utf8.RuneCountInString(one) <= 120) || (n.kind == '[' && flat) {
		return one
	}
	pad := strings.Repeat("  ", depth+1)
	var b strings.Builder
	b.WriteByte(n.kind)
	for i, k := range n.kids {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString("\n" + pad)
		if n.kind == '{' {
			b.WriteString(quote(n.keys[i]) + ": ")
		}
		b.WriteString(k.print(depth + 1))
	}
	b.WriteString("\n" + strings.Repeat("  ", depth))
	if n.kind == '{' {
		b.WriteByte('}')
	} else {
		b.WriteByte(']')
	}
	return b.String()
}
