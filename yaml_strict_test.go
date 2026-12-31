package main

import (
	"fmt"
	"strings"
	"testing"
)

// 严格 YAML 子集解析器（仅测试用）：仓库零第三方依赖，无法引入 yaml.v3，
// 故自写解析器真解析生成配置，重点是重复键必报错（block/flow/引号键等价），
// 而不是 strings.Contains 式假断言。覆盖生成器产出的写法：block mapping/sequence、
// flow mapping/sequence、引号/plain 标量、注释、跨行 flow、block scalar。
// 不支持锚点/别名/多文档（生成器不产出）。

type strictYAMLLine struct {
	indent int
	text   string
}

type strictYAMLParser struct {
	lines []strictYAMLLine
	pos   int
}

func parseStrictYAML(s string) (any, error) {
	var lines []strictYAMLLine
	for _, raw := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		code := stripYAMLComment(raw)
		trim := strings.TrimSpace(code)
		if trim == "" || trim == "---" || trim == "..." {
			continue
		}
		lines = append(lines, strictYAMLLine{
			indent: yamlLineIndent(code),
			text:   strings.TrimRight(code[yamlLineIndent(code):], " \t"),
		})
	}
	if len(lines) == 0 {
		return nil, nil
	}
	p := &strictYAMLParser{lines: lines}
	v, err := p.parseNode(lines[0].indent)
	if err != nil {
		return nil, err
	}
	if p.pos < len(p.lines) {
		return nil, fmt.Errorf("trailing unparsed line %d: %q", p.pos, p.lines[p.pos].text)
	}
	return v, nil
}

func isSeqItemText(text string) bool {
	return text == "-" || strings.HasPrefix(text, "- ")
}

func (p *strictYAMLParser) parseNode(minIndent int) (any, error) {
	if p.pos >= len(p.lines) {
		return nil, nil
	}
	ln := p.lines[p.pos]
	if ln.indent < minIndent {
		return nil, nil
	}
	if isSeqItemText(ln.text) {
		return p.parseSeq(ln.indent)
	}
	if _, _, ok := parseYAMLKeyAt(ln.text); ok {
		return p.parseMap(ln.indent)
	}
	p.pos++
	return p.parseInline(ln.text)
}

func (p *strictYAMLParser) parseMap(indent int) (any, error) {
	m := map[string]any{}
	for p.pos < len(p.lines) {
		ln := p.lines[p.pos]
		if ln.indent != indent || isSeqItemText(ln.text) {
			break
		}
		key, rest, ok := parseYAMLKeyAt(ln.text)
		if !ok {
			return nil, fmt.Errorf("invalid mapping line: %q", ln.text)
		}
		if _, dup := m[key]; dup {
			return nil, fmt.Errorf("duplicate key %q", key)
		}
		p.pos++
		var val any
		var err error
		switch {
		case rest != "" && (strings.HasPrefix(rest, "|") || strings.HasPrefix(rest, ">")):
			var parts []string
			for p.pos < len(p.lines) && p.lines[p.pos].indent > indent {
				parts = append(parts, p.lines[p.pos].text)
				p.pos++
			}
			val = strings.Join(parts, "\n")
		case rest != "":
			joined := rest
			for (strings.HasPrefix(joined, "[") || strings.HasPrefix(joined, "{")) &&
				matchingFlowEnd(joined, 0) < 0 && p.pos < len(p.lines) {
				joined += "\n" + p.lines[p.pos].text
				p.pos++
			}
			val, err = p.parseInline(joined)
			if err != nil {
				return nil, fmt.Errorf("key %q: %w", key, err)
			}
		case p.pos < len(p.lines) && p.lines[p.pos].indent > indent:
			val, err = p.parseNode(p.lines[p.pos].indent)
			if err != nil {
				return nil, err
			}
		case p.pos < len(p.lines) && p.lines[p.pos].indent == indent && isSeqItemText(p.lines[p.pos].text):
			val, err = p.parseSeq(indent)
			if err != nil {
				return nil, err
			}
		default:
			val = nil
		}
		m[key] = val
	}
	return m, nil
}

func (p *strictYAMLParser) parseSeq(indent int) (any, error) {
	var items []any
	for p.pos < len(p.lines) {
		ln := p.lines[p.pos]
		if ln.indent != indent || !isSeqItemText(ln.text) {
			break
		}
		rest := strings.TrimPrefix(ln.text, "-")
		spaces := len(rest) - len(strings.TrimLeft(rest, " "))
		content := strings.TrimSpace(rest)
		contentCol := indent + 1 + spaces
		if content == "" {
			p.pos++
			if p.pos < len(p.lines) && p.lines[p.pos].indent > indent {
				v, err := p.parseNode(p.lines[p.pos].indent)
				if err != nil {
					return nil, err
				}
				items = append(items, v)
			} else {
				items = append(items, nil)
			}
			continue
		}
		if _, _, ok := parseYAMLKeyAt(content); ok && !strings.HasPrefix(content, "{") && !strings.HasPrefix(content, "[") {
			// "- key: value" 是 mapping 首键，后续键与 contentCol 对齐
			p.lines[p.pos] = strictYAMLLine{indent: contentCol, text: content}
			v, err := p.parseMap(contentCol)
			if err != nil {
				return nil, err
			}
			items = append(items, v)
			continue
		}
		p.pos++
		joined := content
		for (strings.HasPrefix(joined, "[") || strings.HasPrefix(joined, "{")) &&
			matchingFlowEnd(joined, 0) < 0 && p.pos < len(p.lines) {
			joined += "\n" + p.lines[p.pos].text
			p.pos++
		}
		v, err := p.parseInline(joined)
		if err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	return items, nil
}

func (p *strictYAMLParser) parseInline(s string) (any, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	if s[0] == '[' || s[0] == '{' {
		fp := &flowParser{s: s}
		v, err := fp.parseValue()
		if err != nil {
			return nil, err
		}
		fp.skipSpace()
		if fp.i < len(fp.s) {
			return nil, fmt.Errorf("trailing flow content %q", fp.s[fp.i:])
		}
		return v, nil
	}
	return unquoteYAMLScalar(s), nil
}

type flowParser struct {
	s string
	i int
}

func (f *flowParser) skipSpace() {
	for f.i < len(f.s) && (f.s[f.i] == ' ' || f.s[f.i] == '\t' || f.s[f.i] == '\n') {
		f.i++
	}
}

func (f *flowParser) parseValue() (any, error) {
	f.skipSpace()
	if f.i >= len(f.s) {
		return nil, fmt.Errorf("unexpected end of flow value")
	}
	switch f.s[f.i] {
	case '{':
		f.i++
		m := map[string]any{}
		f.skipSpace()
		if f.i < len(f.s) && f.s[f.i] == '}' {
			f.i++
			return m, nil
		}
		for {
			f.skipSpace()
			key, rest, ok := parseYAMLKeyAt(f.s[f.i:])
			if !ok {
				return nil, fmt.Errorf("invalid flow mapping key at %q", f.s[f.i:])
			}
			if _, dup := m[key]; dup {
				return nil, fmt.Errorf("duplicate key %q in flow mapping", key)
			}
			// parseYAMLKeyAt 返回的 rest 是冒号后文本，推进到 rest 起点
			consumed := len(f.s[f.i:]) - len(rest)
			f.i += consumed
			v, err := f.parseValue()
			if err != nil {
				return nil, err
			}
			m[key] = v
			f.skipSpace()
			if f.i < len(f.s) && f.s[f.i] == ',' {
				f.i++
				continue
			}
			if f.i < len(f.s) && f.s[f.i] == '}' {
				f.i++
				return m, nil
			}
			return nil, fmt.Errorf("expected , or } in flow mapping at %q", f.s[f.i:])
		}
	case '[':
		f.i++
		var items []any
		f.skipSpace()
		if f.i < len(f.s) && f.s[f.i] == ']' {
			f.i++
			return items, nil
		}
		for {
			v, err := f.parseValue()
			if err != nil {
				return nil, err
			}
			items = append(items, v)
			f.skipSpace()
			if f.i < len(f.s) && f.s[f.i] == ',' {
				f.i++
				continue
			}
			if f.i < len(f.s) && f.s[f.i] == ']' {
				f.i++
				return items, nil
			}
			return nil, fmt.Errorf("expected , or ] in flow sequence at %q", f.s[f.i:])
		}
	case '"', '\'':
		q := f.s[f.i]
		start := f.i
		f.i++
		for f.i < len(f.s) {
			if q == '"' && f.s[f.i] == '\\' {
				f.i += 2
				continue
			}
			if f.s[f.i] == q {
				if q == '\'' && f.i+1 < len(f.s) && f.s[f.i+1] == '\'' {
					f.i += 2
					continue
				}
				f.i++
				return unquoteYAMLScalar(f.s[start:f.i]), nil
			}
			f.i++
		}
		return nil, fmt.Errorf("unterminated quoted scalar")
	default:
		start := f.i
		for f.i < len(f.s) && f.s[f.i] != ',' && f.s[f.i] != '}' && f.s[f.i] != ']' {
			f.i++
		}
		return unquoteYAMLScalar(strings.TrimSpace(f.s[start:f.i])), nil
	}
}

// --- 断言辅助 ---

func mustParseYAML(t *testing.T, s string) map[string]any {
	t.Helper()
	v, err := parseStrictYAML(s)
	if err != nil {
		t.Fatalf("strict YAML parse failed: %v\n---\n%s", err, s)
	}
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("expected top-level mapping, got %T\n%s", v, s)
	}
	return m
}

func yamlMap(t *testing.T, v any, what string) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("%s: expected mapping, got %T (%v)", what, v, v)
	}
	return m
}

func yamlList(t *testing.T, v any, what string) []any {
	t.Helper()
	l, ok := v.([]any)
	if !ok {
		t.Fatalf("%s: expected list, got %T (%v)", what, v, v)
	}
	return l
}

func yamlStrList(t *testing.T, v any, what string) []string {
	t.Helper()
	var out []string
	for _, it := range yamlList(t, v, what) {
		s, ok := it.(string)
		if !ok {
			t.Fatalf("%s: expected string item, got %T (%v)", what, it, it)
		}
		out = append(out, s)
	}
	return out
}

// groupByName 从解析结果取 proxy-groups 中指定组。
func groupByName(t *testing.T, doc map[string]any, name string) map[string]any {
	t.Helper()
	for _, g := range yamlList(t, doc["proxy-groups"], "proxy-groups") {
		gm := yamlMap(t, g, "group")
		if gm["name"] == name {
			return gm
		}
	}
	t.Fatalf("group %q not found in %v", name, doc["proxy-groups"])
	return nil
}

func TestStrictYAMLParserDetectsDuplicateKeys(t *testing.T) {
	bad := []string{
		"type: mixed\ntype: mixed\n",
		"listeners:\n  - name: a\n    type: mixed\n    listen: \"0.0.0.0\"\n    type: mixed\n    listen: 127.0.0.1\n",
		"\"rules\": []\nrules: []\n",
		"a: {x: 1, x: 2}\n",
		"a:\n  b: 1\n  \"b\": 2\n",
		"proxy-groups:\n  - name: g\n    use: [s1]\n    use: [s2]\n",
	}
	for _, doc := range bad {
		if _, err := parseStrictYAML(doc); err == nil {
			t.Fatalf("duplicate keys must be detected:\n%s", doc)
		}
	}
	good := "mixed-port: 7890\nproxy-groups:\n  - name: \"🚀 默认代理\"\n    type: select\n    proxies: [\"DIRECT\", 'x']\n    use:\n      - sub1\nrules:\n  - \"MATCH,DIRECT\" # comment\n"
	m := mustParseYAML(t, good)
	g := groupByName(t, m, "🚀 默认代理")
	if got := yamlStrList(t, g["proxies"], "proxies"); len(got) != 2 || got[0] != "DIRECT" {
		t.Fatalf("unexpected proxies %v", got)
	}
	if got := yamlStrList(t, g["use"], "use"); len(got) != 1 || got[0] != "sub1" {
		t.Fatalf("unexpected use %v", got)
	}
}
