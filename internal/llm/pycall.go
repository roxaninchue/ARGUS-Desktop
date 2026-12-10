package llm

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// Python-style text calls (0.22.1). A model that gets no tools on a step (or ignores them)
// imitates the prompt's own call syntax, "find_tools(query)", and writes
//
//	find_tools("run shell command pwd")
//	run_shell(command="pwd")
//
// on a line of its own. Live 0.22.0: that line showed in the reply and nothing ran.
var rePyCall = regexp.MustCompile(`^\s*` + "`?" + `([A-Za-z_][A-Za-z0-9_.\-]*)\((.*)\)` + "`?" + `\s*;?\s*$`)

var rePyKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// pyCallLine reports the known tool a line calls Python-style and its arguments as JSON.
func pyCallLine(line string, known []string) (name, args string, ok bool) {
	g := rePyCall.FindStringSubmatch(line)
	if g == nil {
		return "", "", false
	}
	n := ResolveName(g[1], known)
	if n == "" {
		return "", "", false
	}
	a, ok := pyArgs(n, strings.TrimSpace(g[2]))
	if !ok {
		return "", "", false
	}
	return n, a, true
}

// pyArgs reads (), ("x"), ('x'), ({json}), (k="v", n=2) into a JSON object.
func pyArgs(tool, s string) (string, bool) {
	if s == "" {
		return "{}", true
	}
	if strings.HasPrefix(s, "{") {
		if obj, ok := RepairJSONObject(s); ok {
			b, _ := json.Marshal(obj)
			return string(b), true
		}
		return "", false
	}
	if v, rest, ok := pyString(s); ok && strings.TrimSpace(rest) == "" {
		pa := primaryArgFn()
		if pa == nil {
			return "", false
		}
		key := pa(tool)
		if key == "" {
			return "", false
		}
		b, _ := json.Marshal(map[string]any{key: v})
		return string(b), true
	}
	obj := map[string]any{}
	for s = strings.TrimSpace(s); s != ""; {
		eq := strings.IndexByte(s, '=')
		if eq <= 0 {
			return "", false
		}
		key := strings.TrimSpace(s[:eq])
		if !rePyKey.MatchString(key) {
			return "", false
		}
		s = strings.TrimSpace(s[eq+1:])
		var val any
		if v, rest, ok := pyString(s); ok {
			val, s = v, rest
		} else {
			end := strings.IndexByte(s, ',')
			if end < 0 {
				end = len(s)
			}
			raw := strings.TrimSpace(s[:end])
			s = s[end:]
			switch raw {
			case "True", "true":
				val = true
			case "False", "false":
				val = false
			case "None", "null":
				val = nil
			default:
				f, err := strconv.ParseFloat(raw, 64)
				if err != nil {
					return "", false
				}
				val = f
			}
		}
		obj[key] = val
		s = strings.TrimSpace(s)
		if strings.HasPrefix(s, ",") {
			s = strings.TrimSpace(s[1:])
		} else if s != "" {
			return "", false
		}
	}
	b, _ := json.Marshal(obj)
	return string(b), true
}

// pyString reads one quoted string at the start of s and returns it and what follows.
func pyString(s string) (string, string, bool) {
	if s == "" || (s[0] != '"' && s[0] != '\'') {
		return "", "", false
	}
	q := s[0]
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			default:
				b.WriteByte(s[i])
			}
			continue
		}
		if c == q {
			return b.String(), s[i+1:], true
		}
		b.WriteByte(c)
	}
	return "", "", false
}

// pyCalls takes Python-style call lines out of text.
func pyCalls(text string, known []string, add func(name, args string) bool) string {
	lines := strings.Split(text, "\n")
	out := lines[:0]
	for _, l := range lines {
		if n, a, ok := pyCallLine(l, known); ok && add(n, a) {
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}
