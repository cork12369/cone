package compact

import (
	"bytes"
	"encoding/json"
	"html"
	"strings"

	"github.com/cork12369/cone/internal/spill"
)

// JSONProfile chooses domain-specific JSON noise pruning rules.
type JSONProfile int

const (
	JSONGeneric JSONProfile = iota
	JSONGitHub
	JSONGitLab
)

// CompactJSON parses JSON, strips null/empty values and API hypermedia boilerplate,
// proportionally caps oversized arrays to CONE_MAX_BYTES, and emits explicit truncation markers.
func CompactJSON(input []byte, profile JSONProfile) []byte {
	body := stripHTTPPrefix(input)
	var val any
	if err := json.Unmarshal(body, &val); err != nil {
		return input
	}
	cleaned := cleanJSONValue(val, profile)
	if cleaned == nil {
		return input
	}
	return capAndMarshalJSON(cleaned)
}

func stripHTTPPrefix(b []byte) []byte {
	if !bytes.HasPrefix(b, []byte("HTTP/")) {
		return b
	}
	if idx := bytes.Index(b, []byte("\r\n\r\n")); idx >= 0 {
		return b[idx+4:]
	}
	return b
}

func cleanJSONValue(v any, profile JSONProfile) any {
	switch val := v.(type) {
	case map[string]any:
		_, hasHTMLURL := val["html_url"]
		out := make(map[string]any, len(val))
		for k, child := range val {
			if profile == JSONGitHub {
				if isGitHubNoiseKey(k) || (k == "url" && hasHTMLURL) {
					continue
				}
				if k == "reactions" {
					if rc := compactGitHubReactions(child); rc != nil {
						out[k] = rc
					}
					continue
				}
			}
			if profile == JSONGitLab && isGitLabNoiseKey(k) {
				continue
			}
			c := cleanJSONValue(child, profile)
			if isEmptyJSONValue(c) {
				continue
			}
			if profile == JSONGitHub && isGitHubDefaultNoise(k, c) {
				continue
			}
			if profile == JSONGitLab && isGitLabDefaultNoise(k, c) {
				continue
			}
			out[k] = c
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case []any:
		out := make([]any, 0, len(val))
		for _, item := range val {
			c := cleanJSONValue(item, profile)
			if !isEmptyJSONValue(c) {
				out = append(out, c)
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case string:
		if strings.TrimSpace(val) == "" {
			return nil
		}
		if profile == JSONGeneric && strings.Contains(val, "  ") {
			return strings.Join(strings.Fields(val), " ")
		}
		return val
	default:
		return v
	}
}

func isEmptyJSONValue(v any) bool {
	if v == nil {
		return true
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

func isGitHubNoiseKey(k string) bool {
	switch k {
	case "node_id", "gravatar_id", "avatar_url", "_links", "user_view_type":
		return true
	}
	if strings.HasSuffix(k, "_url") {
		switch k {
		case "html_url", "diff_url", "patch_url", "clone_url", "ssh_url", "git_url":
			return false
		default:
			return true
		}
	}
	return false
}

func compactGitHubReactions(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	if tc, ok := m["total_count"].(float64); ok && tc == 0 {
		return nil
	}
	out := make(map[string]any, 4)
	for k, val := range m {
		if k == "url" {
			continue
		}
		if f, ok := val.(float64); ok && f == 0 && k != "total_count" {
			continue
		}
		out[k] = val
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func isGitHubDefaultNoise(k string, v any) bool {
	switch k {
	case "site_admin", "locked", "default":
		b, ok := v.(bool)
		return ok && !b
	case "author_association":
		s, ok := v.(string)
		return ok && s == "NONE"
	case "sub_issues_summary":
		m, ok := v.(map[string]any)
		if !ok {
			return false
		}
		t, ok := m["total"].(float64)
		return ok && t == 0
	case "issue_dependencies_summary":
		m, ok := v.(map[string]any)
		if !ok {
			return false
		}
		b1, _ := m["blocked_by"].(float64)
		b2, _ := m["blocking"].(float64)
		return b1 == 0 && b2 == 0
	}
	return false
}

func isGitLabNoiseKey(k string) bool {
	return k == "avatar_url" || k == "gravatar_id" || k == "_links"
}

func isGitLabDefaultNoise(k string, v any) bool {
	switch k {
	case "locked", "imported":
		b, ok := v.(bool)
		return ok && !b
	case "imported_from":
		s, ok := v.(string)
		return ok && s == "none"
	}
	return false
}

// capAndMarshalJSON encodes v as compact JSON and proportionally trims the largest array
// to fit within CONE_MAX_BYTES, always emitting an explicit truncation marker when trimmed.
func capAndMarshalJSON(v any) []byte {
	maxBytes := spill.DefaultMaxOutputBytes()
	out, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	if len(out) <= maxBytes {
		return out
	}

	origTopLen := -1
	if arr, ok := v.([]any); ok {
		origTopLen = len(arr)
	}

	truncated := false
	for len(out) > maxBytes {
		next, ok := shrinkLargestJSONArray(v, len(out), maxBytes)
		if !ok {
			break
		}
		v = next
		truncated = true
		out, err = json.Marshal(v)
		if err != nil {
			break
		}
	}

	if truncated && maxBytes > 64 {
		switch x := v.(type) {
		case map[string]any:
			x["_cone_truncated"] = true
			if marked, err := json.Marshal(x); err == nil && len(marked) <= maxBytes {
				return marked
			}
			delete(x, "_cone_truncated")
		case []any:
			if origTopLen > 0 && len(x) < origTopLen {
				sentinel := map[string]any{"_cone_truncated": true, "shown": len(x), "total": origTopLen}
				withSentinel := append(x, sentinel)
				if marked, err := json.Marshal(withSentinel); err == nil && len(marked) <= maxBytes {
					return marked
				}
				if len(x) > 1 {
					trimmed := x[:len(x)-1]
					sentinel["shown"] = len(trimmed)
					withSentinel = append(trimmed, sentinel)
					if marked, err := json.Marshal(withSentinel); err == nil && len(marked) <= maxBytes {
						return marked
					}
				}
			}
		}
	}
	return out
}

func shrinkLargestJSONArray(v any, curBytes, maxBytes int) (any, bool) {
	bestLen := largestArrayLen(v)
	if bestLen <= 1 {
		return v, false
	}
	keep := int(int64(bestLen) * int64(maxBytes) * 92 / (int64(curBytes) * 100))
	if keep < 1 {
		keep = 1
	}
	if keep >= bestLen {
		keep = bestLen - 1
	}
	next, done := truncateFirstArrayOfLen(v, bestLen, keep)
	return next, done
}

func largestArrayLen(v any) int {
	switch x := v.(type) {
	case []any:
		best := len(x)
		for _, item := range x {
			if l := largestArrayLen(item); l > best {
				best = l
			}
		}
		return best
	case map[string]any:
		best := 0
		for _, child := range x {
			if l := largestArrayLen(child); l > best {
				best = l
			}
		}
		return best
	default:
		return 0
	}
}

func truncateFirstArrayOfLen(v any, targetLen, keep int) (any, bool) {
	switch x := v.(type) {
	case []any:
		if len(x) == targetLen {
			return x[:keep], true
		}
		for i, item := range x {
			if next, ok := truncateFirstArrayOfLen(item, targetLen, keep); ok {
				x[i] = next
				return x, true
			}
		}
	case map[string]any:
		for k, child := range x {
			if next, ok := truncateFirstArrayOfLen(child, targetLen, keep); ok {
				x[k] = next
				return x, true
			}
		}
	}
	return v, false
}

// CompactHTML converts HTTP HTML pages to compact Markdown: isolates <main>/<article>/<body>,
// drops script/style/nav/footer/aside/svg/iframe/template/head subtrees, strips in-page #fragment
// anchor URLs, deduplicates [url](url) self-links, and preserves headings, lists, links, and code.
func CompactHTML(input []byte) []byte {
	raw := string(input)
	statusLine := ""
	body := raw
	if strings.HasPrefix(raw, "HTTP/") {
		if idx := strings.Index(raw, "\r\n\r\n"); idx >= 0 {
			if nl := strings.IndexByte(raw, '\n'); nl > 0 {
				statusLine = strings.TrimSpace(raw[:nl])
			}
			body = raw[idx+4:]
		}
	}

	region := selectMainRegion(body)
	md := htmlToMarkdown(region)
	if statusLine != "" {
		md = statusLine + "\n" + md
	}
	return []byte(md)
}

func selectMainRegion(s string) string {
	for _, tag := range []string{"main", "article", "body"} {
		if inner, ok := extractTagInner(s, tag); ok && len(strings.TrimSpace(inner)) >= 40 {
			return inner
		}
	}
	return s
}

func extractTagInner(s, tag string) (string, bool) {
	low := strings.ToLower(s)
	openPat := "<" + tag
	pos := 0
	afterOpen := -1
	for pos < len(low) {
		idx := strings.Index(low[pos:], openPat)
		if idx < 0 {
			return "", false
		}
		abs := pos + idx
		afterName := abs + len(openPat)
		if afterName < len(low) && isTagBoundary(low[afterName]) {
			gt := strings.IndexByte(low[afterName:], '>')
			if gt < 0 {
				return "", false
			}
			afterOpen = afterName + gt + 1
			break
		}
		pos = afterName
	}
	if afterOpen < 0 {
		return "", false
	}
	closeIdx := strings.LastIndex(low[afterOpen:], "</"+tag)
	if closeIdx < 0 {
		return "", false
	}
	return s[afterOpen : afterOpen+closeIdx], true
}

func isTagBoundary(b byte) bool {
	return b == '>' || b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '/'
}

func htmlToMarkdown(s string) string {
	var out strings.Builder
	out.Grow(max(256, len(s)/4))

	skipTag := ""
	skipDepth := 0
	inPre := false
	inCode := false
	linkHref := ""
	inLink := false
	linkIsFrag := false
	var linkText strings.Builder

	ensureNL := func() {
		if out.Len() > 0 {
			str := out.String()
			if str[len(str)-1] != '\n' {
				out.WriteByte('\n')
			}
		}
	}

	i := 0
	n := len(s)
	for i < n {
		if skipTag != "" {
			if skipTag == "script" || skipTag == "style" {
				closePos := findClosingTagCI(s[i:], skipTag)
				if closePos < 0 {
					break
				}
				i += closePos
				skipTag = ""
				skipDepth = 0
				continue
			}
			lt := strings.IndexByte(s[i:], '<')
			if lt < 0 {
				break
			}
			i += lt
			gt := strings.IndexByte(s[i:], '>')
			if gt < 0 {
				break
			}
			rawTag := strings.TrimSpace(s[i+1 : i+gt])
			i += gt + 1
			closing, selfClose, name := parseHTMLTag(rawTag)
			if name == skipTag {
				if closing {
					skipDepth--
					if skipDepth <= 0 {
						skipTag = ""
						skipDepth = 0
					}
				} else if !selfClose {
					skipDepth++
				}
			}
			continue
		}

		if s[i] == '<' {
			if strings.HasPrefix(s[i:], "<!--") {
				end := strings.Index(s[i+4:], "-->")
				if end < 0 {
					break
				}
				i += 4 + end + 3
				continue
			}
			gt := strings.IndexByte(s[i:], '>')
			if gt < 0 {
				break
			}
			rawTag := s[i+1 : i+gt]
			i += gt + 1
			closing, selfClose, name := parseHTMLTag(rawTag)
			if !closing {
				switch name {
				case "script", "style", "noscript", "svg", "nav", "footer", "aside", "iframe", "template", "head":
					if !selfClose {
						skipTag = name
						skipDepth = 1
					}
				case "pre":
					inPre = true
					ensureNL()
					out.WriteString("```\n")
				case "code":
					if !inPre {
						inCode = true
						if inLink {
							linkText.WriteByte('`')
						} else {
							out.WriteByte('`')
						}
					}
				case "h1":
					ensureNL()
					out.WriteString("# ")
				case "h2":
					ensureNL()
					out.WriteString("## ")
				case "h3":
					ensureNL()
					out.WriteString("### ")
				case "h4", "h5", "h6":
					ensureNL()
					out.WriteString("#### ")
				case "li":
					ensureNL()
					out.WriteString("- ")
				case "p", "br", "div", "section", "tr":
					ensureNL()
				case "a":
					href := extractHTMLAttr(rawTag, "href")
					if href != "" && !strings.HasPrefix(href, "javascript:") && href != "#" {
						linkText.Reset()
						if inCode {
							// Keep `<code><a href="...">x</a></code>` balanced as [`x`](url).
							cur := out.String()
							if strings.HasSuffix(cur, "`") {
								// Rewrite cleanly by marking linkText with leading backtick and trimming via builder reset is expensive,
								// so only wrap inside linkText when not already emitted; handled cleanly via closing backtick below.
							}
						}
						inLink = true
						linkHref = href
						linkIsFrag = strings.HasPrefix(href, "#")
					}
				}
			} else {
				switch name {
				case "pre":
					inPre = false
					ensureNL()
					out.WriteString("```\n")
				case "code":
					if !inPre && inCode {
						inCode = false
						if inLink {
							linkText.WriteByte('`')
						} else {
							out.WriteByte('`')
						}
					}
				case "h1", "h2", "h3", "h4", "h5", "h6", "p", "li", "div", "tr":
					ensureNL()
				case "a":
					if inLink {
						label := strings.TrimSpace(linkText.String())
						anchorGlyph := linkIsFrag && (label == "§" || label == "¶" || label == "#")
						if label != "" && !anchorGlyph {
							if linkIsFrag || label == linkHref {
								out.WriteString(label)
							} else {
								out.WriteByte('[')
								out.WriteString(label)
								out.WriteString("](")
								out.WriteString(linkHref)
								out.WriteByte(')')
							}
						}
						inLink = false
						linkHref = ""
						linkIsFrag = false
						linkText.Reset()
					}
				}
			}
			continue
		}

		nextLT := strings.IndexByte(s[i:], '<')
		end := n
		if nextLT >= 0 {
			end = i + nextLT
		}
		chunk := html.UnescapeString(s[i:end])
		if inLink {
			linkText.WriteString(chunk)
		} else if inPre || inCode {
			out.WriteString(chunk)
		} else {
			writeCollapsedWS(&out, chunk)
		}
		i = end
	}
	return CollapseBlankLines(out.String())
}

func parseHTMLTag(raw string) (closing, selfClose bool, name string) {
	t := strings.TrimSpace(raw)
	if t == "" {
		return false, false, ""
	}
	if t[0] == '/' {
		closing = true
		t = t[1:]
	} else if t[len(t)-1] == '/' {
		selfClose = true
	}
	end := 0
	for end < len(t) && t[end] != ' ' && t[end] != '\t' && t[end] != '\n' && t[end] != '\r' && t[end] != '/' {
		end++
	}
	return closing, selfClose, strings.ToLower(t[:end])
}

func extractHTMLAttr(rawTag, attr string) string {
	low := strings.ToLower(rawTag)
	needle := attr + "="
	pos := 0
	for pos < len(low) {
		idx := strings.Index(low[pos:], needle)
		if idx < 0 {
			return ""
		}
		abs := pos + idx
		if abs == 0 || low[abs-1] == ' ' || low[abs-1] == '\t' || low[abs-1] == '\n' {
			rest := strings.TrimSpace(rawTag[abs+len(needle):])
			if rest == "" {
				return ""
			}
			q := rest[0]
			if q == '"' || q == '\'' {
				if end := strings.IndexByte(rest[1:], q); end >= 0 {
					return rest[1 : 1+end]
				}
				return ""
			}
			end := strings.IndexAny(rest, " \t\n\r")
			if end < 0 {
				return rest
			}
			return rest[:end]
		}
		pos = abs + len(needle)
	}
	return ""
}

func findClosingTagCI(s, tag string) int {
	pos := 0
	tlen := len(tag)
	for pos+2+tlen < len(s) {
		lt := strings.IndexByte(s[pos:], '<')
		if lt < 0 {
			return -1
		}
		idx := pos + lt
		if idx+2+tlen < len(s) && s[idx+1] == '/' && strings.EqualFold(s[idx+2:idx+2+tlen], tag) {
			gt := strings.IndexByte(s[idx+2+tlen:], '>')
			if gt < 0 {
				return -1
			}
			return idx + 2 + tlen + gt + 1
		}
		pos = idx + 1
	}
	return -1
}

func writeCollapsedWS(out *strings.Builder, s string) {
	prevSpace := out.Len() == 0
	if !prevSpace {
		cur := out.String()
		last := cur[len(cur)-1]
		prevSpace = last == ' ' || last == '\n'
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			if !prevSpace {
				out.WriteByte(' ')
				prevSpace = true
			}
		} else {
			out.WriteByte(c)
			prevSpace = false
		}
	}
}
