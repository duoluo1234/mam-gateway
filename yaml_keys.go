package main

import (
	"encoding/json"
	"strconv"
	"strings"
)

// 本文件提供配置生成/改写共用的轻量 YAML 结构识别工具。
// 目标不是完整 YAML 解析，而是让字符串锚点改写能正确识别：
//   - 引号键："rules": / 'proxies':
//   - flow 写法：proxies: [{...}] / rule-providers: {a: {...}}
//   - 行尾注释、嵌套键（只认顶层/直属子键，避免假阳性）
// 仓库零第三方依赖，故不引入 yaml 库。

// stripYAMLComment 去掉行尾注释（引号内、flow 内的 # 不算注释；
// YAML 规定注释 # 前须有空白或位于行首）。
func stripYAMLComment(s string) string {
	inS, inD := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case inD:
			if c == '\\' {
				i++
			} else if c == '"' {
				inD = false
			}
		case inS:
			if c == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					i++
				} else {
					inS = false
				}
			}
		default:
			switch c {
			case '"':
				inD = true
			case '\'':
				inS = true
			case '#':
				if i == 0 || s[i-1] == ' ' || s[i-1] == '\t' {
					return strings.TrimRight(s[:i], " \t")
				}
			}
		}
	}
	return s
}

// parseYAMLKeyAt 解析 s 开头的一个映射键（plain / 双引号 / 单引号），
// 返回键名与冒号之后剩余部分。冒号后须为空格或行尾（flow 内允许紧跟 , } ]）。
func parseYAMLKeyAt(s string) (key, rest string, ok bool) {
	s = strings.TrimLeft(s, " \t")
	if s == "" {
		return "", "", false
	}
	if s[0] == '"' || s[0] == '\'' {
		q := s[0]
		i := 1
		for i < len(s) {
			if q == '"' && s[i] == '\\' {
				i += 2
				continue
			}
			if s[i] == q {
				if q == '\'' && i+1 < len(s) && s[i+1] == '\'' {
					i += 2
					continue
				}
				break
			}
			i++
		}
		if i >= len(s) {
			return "", "", false
		}
		raw := s[:i+1]
		after := strings.TrimLeft(s[i+1:], " \t")
		if !strings.HasPrefix(after, ":") {
			return "", "", false
		}
		rest = after[1:]
		// JSON 式 flow {"name":"x"} 冒号后直接跟引号/括号/数字也算键
		if rest != "" && rest[0] != ' ' && rest[0] != '\t' && rest[0] != ',' && rest[0] != '}' && rest[0] != ']' &&
			rest[0] != '"' && rest[0] != '\'' && rest[0] != '[' && rest[0] != '{' &&
			!(rest[0] >= '0' && rest[0] <= '9') && rest[0] != '-' {
			return "", "", false
		}
		return unquoteYAMLScalar(raw), strings.TrimLeft(rest, " \t"), true
	}
	// plain key：找到第一个「冒号+空白/行尾/flow 分隔符」，且键内不含 flow 结构符
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '[', '{':
			depth++
		case ']', '}':
			depth--
		case ':':
			if depth != 0 {
				continue
			}
			if i+1 >= len(s) || s[i+1] == ' ' || s[i+1] == '\t' || s[i+1] == ',' || s[i+1] == '}' || s[i+1] == ']' {
				k := strings.TrimSpace(s[:i])
				if k == "" || strings.ContainsAny(k, "[]{},") {
					return "", "", false
				}
				return k, strings.TrimLeft(s[i+1:], " \t"), true
			}
		}
	}
	return "", "", false
}

// unquoteYAMLScalar 把 YAML 标量（双引号/单引号/plain）还原为字符串值。
func unquoteYAMLScalar(s string) string {
	s = strings.TrimSpace(stripYAMLComment(strings.TrimSpace(s)))
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		var v string
		if json.Unmarshal([]byte(s), &v) == nil {
			return v
		}
		if v2, err := strconv.Unquote(s); err == nil {
			return v2
		}
		return s[1 : len(s)-1]
	}
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	}
	return s
}

// yamlLineIndent 返回行首空格数（tab 按 1 计，仅用于相对比较）。
func yamlLineIndent(s string) int {
	n := 0
	for n < len(s) && (s[n] == ' ' || s[n] == '\t') {
		n++
	}
	return n
}

// topLevelYAMLKey 判断一行是否为顶层映射键（列 0、非注释、非序列项），
// 返回键名与冒号后剩余（已去注释）。引号键同样识别。
func topLevelYAMLKey(line string) (key, rest string, ok bool) {
	if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' || line[0] == '-' {
		return "", "", false
	}
	code := stripYAMLComment(line)
	k, r, ok := parseYAMLKeyAt(code)
	if !ok {
		return "", "", false
	}
	return k, r, true
}

// splitYAMLFlowItems 按顶层逗号拆分 flow 集合内部文本（引号/嵌套括号内逗号不拆）。
func splitYAMLFlowItems(inner string) []string {
	var items []string
	depth := 0
	inS, inD := false, false
	start := 0
	for i := 0; i < len(inner); i++ {
		c := inner[i]
		switch {
		case inD:
			if c == '\\' {
				i++
			} else if c == '"' {
				inD = false
			}
		case inS:
			if c == '\'' {
				if i+1 < len(inner) && inner[i+1] == '\'' {
					i++
				} else {
					inS = false
				}
			}
		default:
			switch c {
			case '"':
				inD = true
			case '\'':
				inS = true
			case '[', '{':
				depth++
			case ']', '}':
				depth--
			case ',':
				if depth == 0 {
					items = append(items, strings.TrimSpace(inner[start:i]))
					start = i + 1
				}
			}
		}
	}
	if tail := strings.TrimSpace(inner[start:]); tail != "" {
		items = append(items, tail)
	}
	return items
}

// flowInner 若 s 是完整的 flow 集合（[...] 或 {...}，可带尾随空白），
// 返回括号内文本与括号类型；不完整（跨行未闭合）返回 ok=false。
func flowInner(s string) (inner string, bracket byte, ok bool) {
	s = strings.TrimSpace(s)
	if len(s) < 2 || (s[0] != '[' && s[0] != '{') {
		return "", 0, false
	}
	end := matchingFlowEnd(s, 0)
	if end < 0 {
		return "", 0, false
	}
	if strings.TrimSpace(s[end+1:]) != "" {
		return "", 0, false
	}
	return s[1:end], s[0], true
}

// matchingFlowEnd 返回 s[start] 处 flow 开括号对应的闭括号下标（引号感知），找不到返回 -1。
func matchingFlowEnd(s string, start int) int {
	depth := 0
	inS, inD := false, false
	for i := start; i < len(s); i++ {
		c := s[i]
		switch {
		case inD:
			if c == '\\' {
				i++
			} else if c == '"' {
				inD = false
			}
		case inS:
			if c == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					i++
				} else {
					inS = false
				}
			}
		default:
			switch c {
			case '"':
				inD = true
			case '\'':
				inS = true
			case '[', '{':
				depth++
			case ']', '}':
				depth--
				if depth == 0 {
					return i
				}
				if depth < 0 {
					return -1
				}
			}
		}
	}
	return -1
}

// flowMapEntries 解析 flow mapping 内部文本为有序键值对（值保留原文）。
func flowMapEntries(inner string) [][2]string {
	var out [][2]string
	for _, item := range splitYAMLFlowItems(inner) {
		if k, rest, ok := parseYAMLKeyAt(item); ok {
			out = append(out, [2]string{k, strings.TrimSpace(rest)})
		}
	}
	return out
}

// topLevelSectionRange 在行切片中定位顶层键 section 的 [start, end) 行范围
// （start 为键行，end 为下一个顶层键行或文末；注释/空行归入前一段）。
// 返回键行冒号后的剩余值（去注释）。未找到 start=-1。
func topLevelSectionRange(lines []string, wantKey string) (start, end int, rest string) {
	start = -1
	for i, ln := range lines {
		k, r, ok := topLevelYAMLKey(ln)
		if !ok {
			continue
		}
		if start >= 0 {
			return start, i, rest
		}
		if k == wantKey {
			start, rest = i, r
		}
	}
	if start >= 0 {
		return start, len(lines), rest
	}
	return -1, -1, ""
}

// sectionChildIndent 返回 section 内直属子键的缩进（第一个非空非注释缩进行），无子行返回 -1。
func sectionChildIndent(lines []string, start, end int) int {
	for i := start + 1; i < end; i++ {
		trim := strings.TrimSpace(lines[i])
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if ind := yamlLineIndent(lines[i]); ind > 0 {
			return ind
		}
		return -1
	}
	return -1
}

// directChildKeys 列出 block section 的直属子键名（仅最小缩进层，嵌套键不计，防假阳性）。
// flow section（rest 为 {...}）返回 flow map 的键。
func directChildKeys(lines []string, start, end int, rest string) []string {
	if inner, bracket, ok := flowInner(rest); ok && bracket == '{' {
		var keys []string
		for _, e := range flowMapEntries(inner) {
			keys = append(keys, e[0])
		}
		return keys
	}
	childInd := sectionChildIndent(lines, start, end)
	if childInd < 0 {
		return nil
	}
	var keys []string
	for i := start + 1; i < end; i++ {
		if yamlLineIndent(lines[i]) != childInd {
			continue
		}
		trim := strings.TrimSpace(stripYAMLComment(lines[i]))
		if trim == "" || strings.HasPrefix(trim, "#") || strings.HasPrefix(trim, "-") {
			continue
		}
		if k, _, ok := parseYAMLKeyAt(trim); ok {
			keys = append(keys, k)
		}
	}
	return keys
}

// collectSectionItemNames 收集顶层 section（proxy-groups / proxies）中每个条目的 name：
// 兼容 block（- name: / name: 非首键 / 任意缩进）、flow 条目（- {name: ...}）、
// 整段 flow（proxy-groups: [{name: ...}, ...]，可跨行）。
func collectSectionItemNames(cfgText, sectionKey string) []string {
	lines := strings.Split(strings.ReplaceAll(cfgText, "\r\n", "\n"), "\n")
	start, end, rest := topLevelSectionRange(lines, sectionKey)
	if start < 0 {
		return nil
	}
	var names []string
	seen := map[string]bool{}
	add := func(n string) {
		n = strings.TrimSpace(n)
		if n != "" && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	// 整段 flow：值从 rest 开始，可能跨多行
	flowText := rest
	if strings.HasPrefix(strings.TrimSpace(flowText), "[") {
		joined := flowText
		for i := start + 1; i < end && matchingFlowEnd(strings.TrimSpace(joined), 0) < 0; i++ {
			joined += "\n" + stripYAMLComment(lines[i])
		}
		if inner, bracket, ok := flowInner(joined); ok && bracket == '[' {
			for _, item := range splitYAMLFlowItems(inner) {
				if in2, b2, ok2 := flowInner(item); ok2 && b2 == '{' {
					for _, e := range flowMapEntries(in2) {
						if e[0] == "name" {
							add(unquoteYAMLScalar(e[1]))
						}
					}
				}
			}
			return names
		}
	}
	childInd := sectionChildIndent(lines, start, end)
	for i := start + 1; i < end; i++ {
		raw := lines[i]
		trim := strings.TrimSpace(stripYAMLComment(raw))
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		ind := yamlLineIndent(raw)
		// 条目行：- name: X / - {name: X, ...}（仅直属层，嵌套列表的 name 不算条目）
		if ind == childInd && (strings.HasPrefix(trim, "- ") || trim == "-") {
			item := strings.TrimSpace(strings.TrimPrefix(trim, "-"))
			if inner, bracket, ok := flowInner(item); ok && bracket == '{' {
				for _, e := range flowMapEntries(inner) {
					if e[0] == "name" {
						add(unquoteYAMLScalar(e[1]))
					}
				}
				continue
			}
			if k, r, ok := parseYAMLKeyAt(item); ok && k == "name" {
				add(unquoteYAMLScalar(r))
			}
			continue
		}
		// name 非首键：条目体内与子键同层（childInd+2 左右）的 name: 行。
		// 只认缩进 <= childInd+2，避免 health-check 等深层嵌套 name 假阳性。
		if childInd >= 0 && ind <= childInd+2 {
			if k, r, ok := parseYAMLKeyAt(trim); ok && k == "name" {
				add(unquoteYAMLScalar(r))
			}
		}
	}
	return names
}

// extractProviderNamesAll 列出 proxy-providers 的全部 provider 名
// （block / flow 父级 / 引号键均可），保持出现顺序。
func extractProviderNamesAll(cfgText string) []string {
	lines := strings.Split(strings.ReplaceAll(cfgText, "\r\n", "\n"), "\n")
	start, end, rest := topLevelSectionRange(lines, "proxy-providers")
	if start < 0 {
		return nil
	}
	// flow 父级可能跨行
	if strings.HasPrefix(strings.TrimSpace(rest), "{") && matchingFlowEnd(strings.TrimSpace(rest), 0) < 0 {
		joined := rest
		for i := start + 1; i < end && matchingFlowEnd(strings.TrimSpace(joined), 0) < 0; i++ {
			joined += "\n" + stripYAMLComment(lines[i])
		}
		rest = joined
	}
	return directChildKeys(lines, start, end, rest)
}

// quoteYAMLList 把字符串列表格式化为 flow 列表 ["a", "b"]（统一 %q 转义）。
func quoteYAMLList(items []string) string {
	parts := make([]string, 0, len(items))
	for _, it := range items {
		parts = append(parts, strconv.Quote(it))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// flowSectionText 收集顶层 flow 值（可能跨行）的完整文本，
// 返回拼接文本与 flow 结束后的第一行下标（段内其后注释行不被吞）。
func flowSectionText(lines []string, start, end int, rest string) (string, int) {
	joined := rest
	flowEnd := start + 1
	for i := start + 1; i < end && matchingFlowEnd(strings.TrimSpace(joined), 0) < 0; i++ {
		joined += "\n" + stripYAMLComment(lines[i])
		flowEnd = i + 1
	}
	return joined, flowEnd
}
