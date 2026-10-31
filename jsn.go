package jsn

import (
	"errors"
	"strconv"
	"strings"
	"unicode/utf16"
)

// 极简 JSON 解析器（替代 encoding/json 以控制体积）。
// 支持 object / array / string / number / true / false / null，保留原始顺序。

type Kind int

const (
	Null Kind = iota
	Bool
	Num
	Str
	Arr
	Obj
)

type Value struct {
	K Kind
	B bool
	N float64
	S string
	A []*Value
	O map[string]*Value
}

func (v *Value) Get(key string) *Value {
	if v == nil || v.O == nil {
		return nil
	}
	return v.O[key]
}

func (v *Value) S2(def string) string {
	if v == nil || v.K != Str {
		return def
	}
	return v.S
}

func (v *Value) F(def float64) float64 {
	if v == nil || v.K != Num {
		return def
	}
	return v.N
}

func (v *Value) I(def int) int {
	if v == nil || v.K != Num {
		return def
	}
	return int(v.N)
}

func (v *Value) Len() int {
	if v == nil {
		return 0
	}
	return len(v.A)
}

func (v *Value) At(i int) *Value {
	if v == nil || i < 0 || i >= len(v.A) {
		return nil
	}
	return v.A[i]
}

// Path 按 "a.b.0.c" 取值
func (v *Value) Path(p string) *Value {
	cur := v
	for _, seg := range strings.Split(p, ".") {
		if cur == nil {
			return nil
		}
		if i, err := strconv.Atoi(seg); err == nil {
			cur = cur.At(i)
		} else {
			cur = cur.Get(seg)
		}
	}
	return cur
}

func Parse(b []byte) (*Value, error) {
	p := &parser{b: b}
	p.ws()
	v, err := p.value()
	if err != nil {
		return nil, err
	}
	return v, nil
}

func ParseStr(s string) (*Value, error) { return Parse([]byte(s)) }

type parser struct {
	b []byte
	i int
}

func (p *parser) ws() {
	for p.i < len(p.b) {
		switch p.b[p.i] {
		case ' ', '\t', '\r', '\n':
			p.i++
		default:
			return
		}
	}
}

func (p *parser) value() (*Value, error) {
	p.ws()
	if p.i >= len(p.b) {
		return nil, errors.New("eof")
	}
	switch c := p.b[p.i]; c {
	case '{':
		return p.object()
	case '[':
		return p.array()
	case '"':
		s, err := p.str()
		return &Value{K: Str, S: s}, err
	case 't':
		p.i += 4
		return &Value{K: Bool, B: true}, nil
	case 'f':
		p.i += 5
		return &Value{K: Bool, B: false}, nil
	case 'n':
		p.i += 4
		return &Value{K: Null}, nil
	default:
		return p.number()
	}
}

func (p *parser) number() (*Value, error) {
	st := p.i
	for p.i < len(p.b) {
		c := p.b[p.i]
		if (c >= '0' && c <= '9') || c == '-' || c == '+' || c == '.' || c == 'e' || c == 'E' {
			p.i++
			continue
		}
		break
	}
	f, err := strconv.ParseFloat(string(p.b[st:p.i]), 64)
	if err != nil {
		return nil, err
	}
	return &Value{K: Num, N: f}, nil
}

func (p *parser) str() (string, error) {
	p.i++ // "
	var sb strings.Builder
	for p.i < len(p.b) {
		c := p.b[p.i]
		if c == '"' {
			p.i++
			return sb.String(), nil
		}
		if c == '\\' {
			p.i++
			if p.i >= len(p.b) {
				break
			}
			switch p.b[p.i] {
			case 'n':
				sb.WriteByte('\n')
			case 't':
				sb.WriteByte('\t')
			case 'r':
				sb.WriteByte('\r')
			case 'b':
				sb.WriteByte('\b')
			case 'f':
				sb.WriteByte('\f')
			case 'u':
				if p.i+4 < len(p.b) {
					n, _ := strconv.ParseUint(string(p.b[p.i+1:p.i+5]), 16, 32)
					p.i += 4
					r := rune(n)
					// 代理对
					if utf16.IsSurrogate(r) && p.i+6 < len(p.b) && p.b[p.i+1] == '\\' && p.b[p.i+2] == 'u' {
						n2, _ := strconv.ParseUint(string(p.b[p.i+3:p.i+7]), 16, 32)
						if d := utf16.DecodeRune(r, rune(n2)); d != 0xFFFD {
							r = d
							p.i += 6
						}
					}
					sb.WriteRune(r)
				}
			default:
				sb.WriteByte(p.b[p.i])
			}
			p.i++
			continue
		}
		sb.WriteByte(c)
		p.i++
	}
	return sb.String(), errors.New("unterminated string")
}

func (p *parser) array() (*Value, error) {
	p.i++ // [
	v := &Value{K: Arr}
	for {
		p.ws()
		if p.i < len(p.b) && p.b[p.i] == ']' {
			p.i++
			return v, nil
		}
		it, err := p.value()
		if err != nil {
			return v, err
		}
		v.A = append(v.A, it)
		p.ws()
		if p.i < len(p.b) && p.b[p.i] == ',' {
			p.i++
			continue
		}
		if p.i < len(p.b) && p.b[p.i] == ']' {
			p.i++
			return v, nil
		}
		return v, errors.New("bad array")
	}
}

func (p *parser) object() (*Value, error) {
	p.i++ // {
	v := &Value{K: Obj, O: map[string]*Value{}}
	for {
		p.ws()
		if p.i < len(p.b) && p.b[p.i] == '}' {
			p.i++
			return v, nil
		}
		if p.i >= len(p.b) || p.b[p.i] != '"' {
			return v, errors.New("bad object key")
		}
		k, err := p.str()
		if err != nil {
			return v, err
		}
		p.ws()
		if p.i >= len(p.b) || p.b[p.i] != ':' {
			return v, errors.New("missing colon")
		}
		p.i++
		val, err := p.value()
		if err != nil {
			return v, err
		}
		v.O[k] = val
		p.ws()
		if p.i < len(p.b) && p.b[p.i] == ',' {
			p.i++
			continue
		}
		if p.i < len(p.b) && p.b[p.i] == '}' {
			p.i++
			return v, nil
		}
		return v, errors.New("bad object")
	}
}

// ---------- 输出 ----------

func esc(s string) string {
	var sb strings.Builder
	sb.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			sb.WriteString(`\"`)
		case '\\':
			sb.WriteString(`\\`)
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		case '\t':
			sb.WriteString(`\t`)
		default:
			if r < 0x20 {
				sb.WriteString(`\u00`)
				const h = "0123456789abcdef"
				sb.WriteByte(h[(r>>4)&15])
				sb.WriteByte(h[r&15])
			} else {
				sb.WriteRune(r)
			}
		}
	}
	sb.WriteByte('"')
	return sb.String()
}

func (v *Value) Marshal() string {
	var sb strings.Builder
	v.write(&sb)
	return sb.String()
}

func (v *Value) write(sb *strings.Builder) {
	if v == nil {
		sb.WriteString("null")
		return
	}
	switch v.K {
	case Bool:
		if v.B {
			sb.WriteString("true")
		} else {
			sb.WriteString("false")
		}
	case Num:
		sb.WriteString(strconv.FormatFloat(v.N, 'f', -1, 64))
	case Str:
		sb.WriteString(esc(v.S))
	case Arr:
		sb.WriteByte('[')
		for i, it := range v.A {
			if i > 0 {
				sb.WriteByte(',')
			}
			it.write(sb)
		}
		sb.WriteByte(']')
	case Obj:
		sb.WriteByte('{')
		first := true
		for k, it := range v.O {
			if !first {
				sb.WriteByte(',')
			}
			first = false
			sb.WriteString(esc(k))
			sb.WriteByte(':')
			it.write(sb)
		}
		sb.WriteByte('}')
	default:
		sb.WriteString("null")
	}
}

// 构造辅助
func NewObj() *Value { return &Value{K: Obj, O: map[string]*Value{}} }
func NewArr() *Value { return &Value{K: Arr} }
func MStr(s string) *Value  { return &Value{K: Str, S: s} }
func MNum(n float64) *Value { return &Value{K: Num, N: n} }
func MBool(b bool) *Value   { return &Value{K: Bool, B: b} }
func (v *Value) Set(k string, x *Value) *Value {
	if v.O == nil {
		v.O = map[string]*Value{}
	}
	v.O[k] = x
	v.K = Obj
	return v
}
func (v *Value) Push(x *Value) *Value {
	v.A = append(v.A, x)
	v.K = Arr
	return v
}
