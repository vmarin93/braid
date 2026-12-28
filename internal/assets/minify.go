package assets

// minifyCSS strips comments, redundant whitespace, and trailing semicolons before '}'
// while preserving quoted strings, backslash escapes, descendant combinators before
// pseudo-classes, and required spaces around arithmetic operators (+, -, *, /).
//
// Scope invariant: minifyCSS is internal to Braid's embedded styles/*.css partials,
// which are verified url()-free by TestAssembleCSS_SafeOfflineAndModular; it does
// not parse unquoted CSS url(...) tokens where "/*" is literal URL text.
func minifyCSS(src string) string {
	out := make([]byte, 0, len(src))
	pendingSpace := false
	var lastByte byte

	for i := 0; i < len(src); {
		b := src[i]
		if isCSSSpace(b) {
			for i < len(src) && isCSSSpace(src[i]) {
				i++
			}
			pendingSpace = true
			continue
		}

		if b == '/' && i+1 < len(src) && src[i+1] == '*' {
			i += 2
			for i+1 < len(src) && (src[i] != '*' || src[i+1] != '/') {
				i++
			}
			if i+1 < len(src) {
				i += 2
			} else {
				i = len(src)
			}
			pendingSpace = true
			continue
		}

		if b == '}' && len(out) > 0 && lastByte == ';' {
			out = out[:len(out)-1]
			if len(out) > 0 {
				lastByte = out[len(out)-1]
			} else {
				lastByte = 0
			}
		}

		if pendingSpace && len(out) > 0 {
			keepEmptyCustomProp := lastByte == ':' && (b == ';' || b == '}')
			if keepEmptyCustomProp || (!trimSpaceAfter(lastByte) && !trimSpaceBefore(b)) {
				out = append(out, ' ')
			}
		}
		pendingSpace = false

		if b == '"' || b == '\'' {
			quote := b
			out = append(out, b)
			lastByte = b
			i++
			for i < len(src) {
				c := src[i]
				out = append(out, c)
				lastByte = c
				i++
				if c == '\\' && i < len(src) {
					out = append(out, src[i])
					lastByte = 0
					i++
					continue
				}
				if c == quote {
					break
				}
			}
			continue
		}

		if b == '\\' && i+1 < len(src) {
			out = append(out, b, src[i+1])
			// Clear lastByte so an escaped delimiter (e.g. \; or \:) cannot trigger
			// trailing-semicolon stripping or whitespace elision on the next token.
			lastByte = 0
			i += 2
			continue
		}

		out = append(out, b)
		lastByte = b
		i++
	}

	return string(out)
}

func isCSSSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

func trimSpaceAfter(b byte) bool {
	switch b {
	case '{', '}', ';', ',', ':', '(', '>', '~':
		return true
	default:
		return false
	}
}

func trimSpaceBefore(b byte) bool {
	switch b {
	case '{', '}', ';', ',', ')', '>', '~':
		return true
	default:
		return false
	}
}
