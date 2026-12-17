package compact

import (
	"encoding/json"
	"strings"
)

// CompactDockerPs converts space-padded `docker ps` tables to compact TSV and simplifies
// redundant IPv4/IPv6 dual-stack port mappings (`0.0.0.0:80->80/tcp, [::]:80->80/tcp`).
func CompactDockerPs(input []byte) []byte {
	text := StripANSI(string(input))
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "CONTAINER ID") {
		return input
	}

	var out strings.Builder
	out.Grow(len(input))
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		cols := SplitMultiSpace(t)
		if i > 0 {
			for j, c := range cols {
				cols[j] = simplifyDockerPorts(c)
			}
		}
		out.WriteString(strings.Join(cols, "\t"))
		out.WriteByte('\n')
	}
	return []byte(out.String())
}

func simplifyDockerPorts(cell string) string {
	if !strings.Contains(cell, "->") {
		return cell
	}
	parts := strings.Split(cell, ",")
	seen := map[string]bool{}
	var kept []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		p = strings.TrimPrefix(p, "0.0.0.0:")
		p = strings.TrimPrefix(p, "[::]:")
		if p != "" && !seen[p] {
			seen[p] = true
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, ",")
}

// CompactDockerInspect strips massive empty/default boilerplate from `docker inspect` JSON
// (`GraphDriver`, zero/false HostConfig defaults, empty Maps/Arrays, verbose sha256 prefixes).
func CompactDockerInspect(input []byte) []byte {
	var raw any
	if err := json.Unmarshal(input, &raw); err != nil {
		return input
	}
	cleaned := cleanDockerInspectValue(raw, "")
	if cleaned == nil {
		return input
	}
	return capAndMarshalJSON(cleaned)
}

var dockerInspectDropKeys = map[string]bool{
	"GraphDriver":     true,
	"ResolvConfPath":  true,
	"HostnamePath":    true,
	"HostsPath":       true,
	"AppArmorProfile": true,
	"MountLabel":      true,
	"ProcessLabel":    true,
	"ExecIDs":         true,
	"AttachStdin":     true,
	"AttachStdout":    true,
	"AttachStderr":    true,
	"OpenStdin":       true,
	"StdinOnce":       true,
	"Tty":             true,
	"ArgsEscaped":     true,
	"SandboxKey":      true,
	"SandboxID":       true,
	"EndpointID":      true,
	"MacAddress":      true,
	"GlobalIPv6Address": true,
	"GlobalIPv6PrefixLen": true,
	"IPv6Gateway":     true,
	"HairpinMode":     true,
	"LinkLocalIPv6Address": true,
	"LinkLocalIPv6PrefixLen": true,
}

func cleanDockerInspectValue(v any, key string) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, child := range val {
			if dockerInspectDropKeys[k] {
				continue
			}
			// Shorten 64-char sha256 container/image IDs to 12 chars
			if (k == "Id" || k == "Image") && key == "" {
				if s, ok := child.(string); ok {
					trimmed := strings.TrimPrefix(s, "sha256:")
					if len(trimmed) == 64 {
						out[k] = trimmed[:12]
						continue
					}
				}
			}
			c := cleanDockerInspectValue(child, k)
			if isEmptyJSONValue(c) {
				continue
			}
			// Drop zero/false default fields inside HostConfig (30+ boilerplate keys)
			if key == "HostConfig" {
				if b, ok := c.(bool); ok && !b {
					continue
				}
				if f, ok := c.(float64); ok && f == 0 {
					continue
				}
			}
			out[k] = c
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case []any:
		var out []any
		for _, item := range val {
			c := cleanDockerInspectValue(item, "")
			if !isEmptyJSONValue(c) {
				out = append(out, c)
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	default:
		return v
	}
}
