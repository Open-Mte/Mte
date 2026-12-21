package symbols

import (
	"regexp"
	"strings"
)

var (
	scriptDecl     = regexp.MustCompile(`^\s*(?:(?:export|default|declare|abstract|async)\s+)*(?:const\s+)?(class|interface|type|enum|namespace|function|const|let|var)(?:\s*\*\s*|\s+)(` + identifier + `)`)
	scriptMember   = regexp.MustCompile(`^\s*(?:(?:public|protected|private|static|readonly|abstract|override|declare|async|get|set)\s+)*\*?\s*(#?` + identifier + `)[?!]?\s*(?:<[^>]+>\s*)?(\(|:|=|$)`)
	scriptCallable = regexp.MustCompile(`^\s*(?::[^=]*(?:=>[^=]*)?)?=\s*(?:async\s*)?(?:function\b|(?:<[^>]+>\s*)?(?:` + identifier + `|\([^)]*\))\s*(?::[^=]+)?=>)`)
)

// scriptScanner tracks named bodies so a call inside a method is never
// treated as another method. String literals and comments are already masked.
func scriptScanner() codeScanner {
	type body struct {
		name, kind string
		depth      int
		members    bool
	}
	var scopes []body
	var pending body
	depth := 0
	return func(line int, code string, add func(Symbol)) {
		for base := 0; base < len(code); {
			end := strings.IndexAny(code[base:], "{};")
			if end < 0 {
				end = len(code)
			} else {
				end += base
			}
			part := code[base:end]
			if strings.TrimSpace(part) != "" {
				var parent body
				if len(scopes) != 0 {
					parent = scopes[len(scopes)-1]
				}
				name, kind, offset := scriptSymbol(part, parent.members && parent.depth == depth)
				pending = body{}
				if name != "" {
					add(Symbol{Name: name, Kind: kind, Container: parent.name, Line: line, Column: base + offset})
					trimmed := strings.TrimSpace(part)
					members := kind == "class" || kind == "interface" || kind == "type" ||
						((kind == "constant" || kind == "variable") && strings.HasSuffix(trimmed, "=") && !strings.HasSuffix(trimmed, "==")) ||
						(kind == "property" && strings.HasSuffix(trimmed, ":"))
					pending = body{name, kind, depth + 1, members}
				}
			}
			if end == len(code) {
				return
			}
			switch code[end] {
			case '{':
				depth++
				if pending.name != "" {
					scopes = append(scopes, pending)
				}
			case '}':
				if n := len(scopes); n > 0 && scopes[n-1].depth == depth {
					scopes = scopes[:n-1]
				}
				depth = max(depth-1, 0)
			}
			pending = body{}
			base = end + 1
		}
	}
}

func scriptSymbol(part string, member bool) (name, kind string, column int) {
	if m := scriptDecl.FindStringSubmatchIndex(part); m != nil {
		kind = part[m[2]:m[3]]
		switch kind {
		case "const", "let", "var":
			switch {
			case scriptCallable.MatchString(part[m[5]:]):
				kind = "function"
			case kind == "const":
				kind = "constant"
			default:
				kind = "variable"
			}
		}
		return part[m[4]:m[5]], kind, m[4]
	}
	if member {
		if m := scriptMember.FindStringSubmatchIndex(part); m != nil {
			kind = "property"
			if part[m[4]:m[5]] == "(" || scriptCallable.MatchString(part[m[3]:]) {
				kind = "method"
			}
			return part[m[2]:m[3]], kind, m[2]
		}
	}
	return "", "", 0
}
