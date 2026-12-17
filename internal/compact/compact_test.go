package compact_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cork12369/cone/internal/compact"
	"github.com/cork12369/cone/internal/router"
	"github.com/cork12369/cone/internal/spill"
)

func TestCompactLsHoistsOwnerAndDropsDots(t *testing.T) {
	raw := `total 32
drwxrwxr-x 4 twilly456 twilly456 4096 Dec 17 14:22 .
drwxr-xr-x 8 root      root      4096 Dec 10 09:00 ..
-rw-r--r-- 1 twilly456 twilly456 1234 Dec 17 14:20 main.go
-rw-r--r-- 1 twilly456 twilly456 5678 Dec 17 14:21 router.go
-rw-r--r-- 1 root      root       999 Dec 17 14:22 rootfile.conf
`
	out := string(compact.CompactLs([]byte(raw)))
	if !strings.Contains(out, "# owner=twilly456:twilly456") {
		t.Fatalf("expected hoisted owner header, got:\n%s", out)
	}
	if strings.Contains(out, "\t.\n") || strings.Contains(out, "\t..\n") {
		t.Fatalf("expected . and .. omitted, got:\n%s", out)
	}
	if !strings.Contains(out, "-rw-r--r--\t1234\tDec 17 14:20\tmain.go\n") {
		t.Fatalf("expected compact TSV row, got:\n%s", out)
	}
	if !strings.Contains(out, "root:root\t999") {
		t.Fatalf("expected non-dominant owner kept inline, got:\n%s", out)
	}
}

func TestCompactFindGroupsPrefixes(t *testing.T) {
	raw := `./internal/compact/ls.go
./internal/compact/find.go
./internal/compact/git.go
./internal/compact/docker.go
./cmd/cone/main.go
`
	out := string(compact.CompactFind([]byte(raw)))
	if !strings.Contains(out, "internal/compact/\n  ls.go\n  find.go\n") {
		t.Fatalf("expected grouped dir block, got:\n%s", out)
	}
	if len(out) >= len(raw) {
		t.Fatalf("expected shorter output (%d >= %d)", len(out), len(raw))
	}
}

func TestCompactGitDiffStatusLog(t *testing.T) {
	diff := `diff --git a/main.go b/main.go
--- a/main.go
+++ b/main.go
@@ -1 +1 @@
-a
+b
diff --git a/uv.lock b/uv.lock
--- a/uv.lock
+++ b/uv.lock
@@ -1,3 +1,3 @@
+dep1
+dep2
`
	out := string(compact.CompactGitDiff([]byte(diff)))
	if !strings.Contains(out, "[cone: omitted lockfile diff uv.lock") || !strings.Contains(out, "+b") {
		t.Fatalf("unexpected diff output:\n%s", out)
	}

	status := `On branch main
Changes not staged for commit:
  (use "git add <file>..." to update what will be committed)
  (use "git restore <file>..." to discard changes in working directory)
	modified:   cmd/cone/main.go
`
	stOut := string(compact.CompactGitStatus([]byte(status)))
	if strings.Contains(stOut, `(use "git`) || !strings.Contains(stOut, "cmd/cone/main.go") {
		t.Fatalf("unexpected status output:\n%s", stOut)
	}

	glog := `commit 771dbd12a52b63599654906e808fae7dfe9868ca
Author: cork12369 <106550747+cork12369@users.noreply.github.com>
Date:   2026-12-17 14:53:07 +0000

    perf: optimize hot paths
`
	logOut := string(compact.CompactGitLog([]byte(glog)))
	if logOut != "771dbd1\t2026-12-17\tcork12369\tperf: optimize hot paths\n" {
		t.Fatalf("unexpected git log output: %q", logOut)
	}
}

func TestCompactJournalctlAndSystemctl(t *testing.T) {
	j := `Dec 17 14:00:01 prodbox nginx[901]: GET /health 200 OK
Dec 17 14:00:02 prodbox nginx[901]: GET /health 200 OK
Dec 17 14:00:03 prodbox nginx[901]: GET /health 200 OK
Dec 17 14:00:04 prodbox nginx[901]: upstream timeout on /api/v1
`
	out := string(compact.CompactJournalctl([]byte(j)))
	if !strings.Contains(out, "=== prodbox / nginx ===") || !strings.Contains(out, "GET /health 200 OK (x3)") {
		t.Fatalf("unexpected journalctl output:\n%s", out)
	}

	sc := `● nginx.service - A high performance web server
     Loaded: loaded (/lib/systemd/system/nginx.service; enabled; preset: enabled)
     Active: active (running) since Thu 2026-12-17 10:00:00 UTC
       Docs: man:nginx(8)
`
	scOut := string(compact.CompactSystemctl([]byte(sc)))
	if strings.Contains(scOut, "Docs:") || strings.Contains(scOut, "preset: enabled") {
		t.Fatalf("unexpected systemctl output:\n%s", scOut)
	}
}

func TestCompactPsSsDfDigDocker(t *testing.T) {
	psRaw := `USER       PID %CPU %MEM    VSZ   RSS TTY      STAT START   TIME COMMAND
root         1  0.0  0.1 168940 13200 ?        Ss   Dec10   0:12 /sbin/init
root         2  0.0  0.0      0     0 ?        S    Dec10   0:00 [kthreadd]
root         3  0.0  0.0      0     0 ?        I<   Dec10   0:00 [kworker/0:0H]
www       1042  1.2  0.8 512000 64000 ?        Sl   12:00   0:45 /usr/sbin/nginx -g daemon off;
`
	psOut := string(compact.CompactPs([]byte(psRaw)))
	if strings.Contains(psOut, "[kworker") || !strings.Contains(psOut, "# omitted 2 kernel threads") || !strings.Contains(psOut, "/usr/sbin/nginx") {
		t.Fatalf("unexpected ps output:\n%s", psOut)
	}

	ssRaw := `Netid State  Recv-Q Send-Q Local Address:Port Peer Address:Port Process
tcp   LISTEN 0      4096   0.0.0.0:22         0.0.0.0:*         users:(("sshd",pid=812,fd=3))
`
	ssOut := string(compact.CompactSs([]byte(ssRaw)))
	if !strings.Contains(ssOut, "tcp\tLISTEN\t0.0.0.0:22\t0.0.0.0:*\tsshd(812)") {
		t.Fatalf("unexpected ss output:\n%s", ssOut)
	}

	dfRaw := `Filesystem      Size  Used Avail Use% Mounted on
tmpfs           1.6G  2.1M  1.6G   1% /run
/dev/loop0      128M  128M     0 100% /snap/core22/100
/dev/nvme0n1p2  468G  180G  265G  41% /
`
	dfOut := string(compact.CompactDf([]byte(dfRaw)))
	if strings.Contains(dfOut, "/dev/loop0") || strings.Contains(dfOut, "tmpfs	") || !strings.Contains(dfOut, "/dev/nvme0n1p2	468G") || !strings.Contains(dfOut, "# omitted 2") {
		t.Fatalf("unexpected df output:\n%s", dfOut)
	}

	digRaw := `; <<>> DiG 9.18.28 <<>> example.com
;; ->>HEADER<<- opcode: QUERY, status: NOERROR, id: 12345
;; OPT PSEUDOSECTION:
; EDNS: version: 0, flags:; udp: 65494
;; QUESTION SECTION:
;example.com.			IN	A

;; ANSWER SECTION:
example.com.		300	IN	A	93.184.216.34

;; Query time: 12 msec
`
	digOut := string(compact.CompactDig([]byte(digRaw)))
	if !strings.Contains(digOut, "# status: NOERROR") || !strings.Contains(digOut, "example.com.\t300\tA\t93.184.216.34") {
		t.Fatalf("unexpected dig output:\n%s", digOut)
	}

	dps := `CONTAINER ID   IMAGE        COMMAND   CREATED      STATUS        PORTS                                        NAMES
abc123456789   nginx:1.27   "nginx"   2 days ago   Up 2 days     0.0.0.0:80->80/tcp, [::]:80->80/tcp          web
`
	dpsOut := string(compact.CompactDockerPs([]byte(dps)))
	if strings.Contains(dpsOut, "[::]:80") || !strings.Contains(dpsOut, "80->80/tcp\tweb") {
		t.Fatalf("unexpected docker ps output:\n%s", dpsOut)
	}
}

func TestJSONTruncationSentinelAndGitHubRouting(t *testing.T) {
	if p := router.Select("curl", []string{"-sL", "https://api.github.com/repos/a/b"}, []byte(`{"id":1}`)); p != router.PipelineJSONGitHub {
		t.Fatalf("expected GitHub JSON profile, got %s", p)
	}

	t.Setenv("CONE_MAX_BYTES", "256")
	items := make([]map[string]any, 20)
	for i := range items {
		items[i] = map[string]any{"id": i, "title": "Some issue title padding text here"}
	}
	raw, _ := json.Marshal(items)
	out := compact.CompactJSON(raw, compact.JSONGeneric)
	if len(out) > 256 {
		t.Fatalf("expected capped <= 256 bytes, got %d", len(out))
	}
	var parsed []map[string]any
	if err := json.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	last := parsed[len(parsed)-1]
	if last["_cone_truncated"] != true || int(last["total"].(float64)) != 20 {
		t.Fatalf("expected explicit truncation sentinel, got %#v", last)
	}
}

func TestHTMLCompactorAndSpillPermissions(t *testing.T) {
	rawHTML := `<html><head><title>Test</title></head><body><nav>Menu</nav><main>
<h1><a href="#top">Guide</a></h1>
<p>See <a href="https://example.com">https://example.com</a> and <a href="/docs">Docs</a>.</p>
<script>var x = 1 < 2;</script>
</main></body></html>`
	md := string(compact.CompactHTML([]byte(rawHTML)))
	if strings.Contains(md, "Menu") || strings.Contains(md, "var x") || strings.Contains(md, "(#top)") {
		t.Fatalf("unexpected html output:\n%s", md)
	}
	if !strings.Contains(md, "[Docs](/docs)") || !strings.Contains(md, "See https://example.com ") {
		t.Fatalf("expected clean links, got:\n%s", md)
	}

	dir := t.TempDir()
	cfg := spill.DefaultConfig()
	cfg.Dir = filepath.Join(dir, "spill")
	cfg.MinRawBytes = 100
	cfg.MinSavedBytes = 20
	raw := []byte(strings.Repeat("line\n", 50))
	cmp := []byte("short\n")
	out, err := spill.MaybeSpill(raw, cmp, "ls", cfg)
	if err != nil {
		t.Fatalf("spill error: %v", err)
	}
	info, err := os.Stat(out.SpillPath)
	if err != nil {
		t.Fatalf("stat spill file: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 perms, got %o", info.Mode().Perm())
	}
}
