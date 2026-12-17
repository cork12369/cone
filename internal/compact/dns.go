package compact

import (
	"fmt"
	"strings"
)

// CompactDig strips verbose `;;` DiG comments and PSEUDOSECTION filler while preserving
// the query status and ANSWER/AUTHORITY/ADDITIONAL DNS records as compact TSV.
func CompactDig(input []byte) []byte {
	text := string(input)
	if !strings.Contains(text, "; <<>> DiG ") {
		return input
	}

	var out strings.Builder
	out.Grow(len(input) / 3)

	section := ""
	statusLine := ""

	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, ";; ->>HEADER<<-") {
			if idx := strings.Index(line, "status:"); idx >= 0 {
				rest := line[idx:]
				if end := strings.IndexByte(rest, ','); end > 0 {
					statusLine = strings.TrimSpace(rest[:end])
				} else {
					statusLine = rest
				}
			}
			continue
		}
		if strings.HasPrefix(line, ";; ANSWER SECTION:") {
			section = "ANSWER"
			if statusLine != "" {
				fmt.Fprintf(&out, "# %s\n", statusLine)
				statusLine = ""
			}
			continue
		}
		if strings.HasPrefix(line, ";; AUTHORITY SECTION:") {
			section = "AUTHORITY"
			if statusLine != "" {
				fmt.Fprintf(&out, "# %s\n", statusLine)
				statusLine = ""
			}
			out.WriteString("# AUTHORITY\n")
			continue
		}
		if strings.HasPrefix(line, ";; ") || strings.HasPrefix(line, ";") {
			if strings.HasPrefix(line, ";; ADDITIONAL SECTION:") ||
				strings.HasPrefix(line, ";; OPT PSEUDOSECTION:") ||
				strings.HasPrefix(line, ";; QUESTION SECTION:") ||
				strings.HasPrefix(line, ";; Query time:") {
				section = ""
			}
			continue
		}
		if section == "ANSWER" || section == "AUTHORITY" {
			fields := strings.Fields(line)
			if len(fields) >= 5 {
				// name ttl class type rdata...
				fmt.Fprintf(&out, "%s\t%s\t%s\t%s\n",
					fields[0], fields[1], fields[3], strings.Join(fields[4:], " "))
			} else {
				out.WriteString(line)
				out.WriteByte('\n')
			}
		}
	}

	if out.Len() == 0 {
		if statusLine != "" {
			return []byte("# " + statusLine + " (no answer records)\n")
		}
		return input
	}
	return []byte(out.String())
}
