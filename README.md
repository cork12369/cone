# cone

[![CI](https://github.com/cork12369/cone/actions/workflows/ci.yml/badge.svg)](https://github.com/cork12369/cone/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/cork12369/cone)](https://github.com/cork12369/cone/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

A fast, single-binary CLI output compactor in Go for AI agents running on Linux servers.

Wide, noisy stdout goes in the top. Dense, token-efficient signal comes out the tip.

Zero third-party dependencies (pure Go stdlib), static `CGO_ENABLED=0` binaries (~3.1 to 3.3 MB), ~3 to 5 ms local startup, and private `0600` `.raw` spill files so nothing is ever lost.

## Why cone?

Most CLI token compactors focus on local git workflows or cloud CLIs like `gh` and `kubectl`. On real Linux boxes, AI agents burn far more context reading `ls -la`, `find`, `ps aux`, `ss -tulpn`, `journalctl`, `systemctl`, `df -h`, `docker`, and `dig`, alongside `git` and `curl`.

`cone` is built for remote Linux ops:

- **Real BPE token focus.** Tabular compactors emit TSV (`\t`) instead of `" | "` padding, because modern BPE tokenizers (`o200k_base`, `cl100k_base`) charge 1 to 2 extra tokens per `" | "` boundary and can erase byte-level gains.
- **Zero-dependency static binaries.** Drop one binary onto any `linux/amd64`, `linux/arm64`, or `darwin/arm64` host, or pipe remote SSH output through `cone pipe` locally.
- **Fail-safe by default.** Allowlist routing only. Interactive/streaming flags (`-f`, `--follow`, `--help`), binary output, and mutating commands pass straight through untouched.

## What It Looks Like

**`df -h`** (257 -> 112 real `o200k_base` tokens, -56.4%):

```text
FS	SIZE	USED	AVAIL	USE%	MOUNT
/dev/mapper/ubuntu--vg-ubuntu--lv	914G	288G	588G	33%	/
/dev/nvme0n1p2	2.0G	202M	1.6G	12%	/boot
/dev/nvme0n1p1	1.1G	6.2M	1.1G	1%	/boot/efi
# omitted 6 loop/tmpfs/virtual mounts
```

**`ls -la`** (hoists repeated `owner:group` once, drops `.`/`..` and link counts, keeps non-default owners inline):

```text
# owner=app:app
-rw-r--r--	1234	Dec 17 14:20	main.go
-rw-r--r--	5678	Dec 17 14:21	router.go
-rw-r--r--	root:root	999	Dec 17 14:22	rootfile.conf
```

**`journalctl`** (hoists repeated `Dec 17 14:00:01 host unit[pid]:` prefixes and collapses duplicate spam):

```text
=== prodbox / nginx ===
GET /health 200 OK (x3)
upstream timeout on /api/v1
```

## Measured Live Server Savings

Measured on an Ubuntu Linux server using real `tiktoken` (`o200k_base`) token counts alongside raw bytes (not `bytes/4` guesses):

| Command | Raw B | `cone` B | Byte Cut | Raw tok | `cone` tok | Real Tok Cut |
|---|---:|---:|---:|---:|---:|---:|
| `dig github.com` | 510 | 49 | 90.4% | 215 | 21 | **90.2%** |
| `ps aux` | 87,570 | 33,008 | 62.3% | 35,997 | 11,691 | **67.5%** |
| `git log -n 20` | 6,170 | 2,434 | 60.6% | 2,184 | 918 | **58.0%** |
| `df -h` | 674 | 206 | 69.4% | 257 | 112 | **56.4%** |
| `find src tests` | 1,641 | 797 | 51.4% | 523 | 249 | **52.4%** |
| `ss -tulpn` | 13,200 | 4,531 | 65.7% | 3,775 | 2,610 | **30.9%** |
| `ls -la ~` | 13,493 | 7,937 | 41.2% | 5,591 | 3,984 | **28.7%** |
| `systemctl list-units` | 14,029 | 6,857 | 51.1% | 1,863 | 1,681 | **9.8%** |
| `docker ps` | 2,657 | 1,434 | 46.0% | 740 | 684 | **7.6%** |
| **Total (9 live commands)** | **139,944** | **57,253** | **59.1%** | **51,145** | **21,950** | **57.1%** |

Note how byte savings can overstate real token savings on padded tables (`docker ps`, `systemctl list-units`) because BPE merges repeated spaces into single tokens. `cone` tracks real tokenizer counts when tuning compactors so changes actually cut tokens.

## Install

### One-line install (Linux amd64/arm64 & macOS arm64)

```sh
curl -fsSL https://raw.githubusercontent.com/cork12369/cone/main/install.sh | sh
```

Installs to `~/.local/bin/cone` by default (override with `CONE_INSTALL_DIR=/usr/local/bin`).

### Manual download & checksum verification

Grab the matching binary and `SHA256SUMS.txt` from [GitHub Releases](https://github.com/cork12369/cone/releases/latest):

```sh
curl -fsSLO https://github.com/cork12369/cone/releases/latest/download/cone-linux-amd64
curl -fsSLO https://github.com/cork12369/cone/releases/latest/download/SHA256SUMS.txt
sha256sum -c --ignore-missing SHA256SUMS.txt
chmod +x cone-linux-amd64 && mv cone-linux-amd64 ~/.local/bin/cone
```

### Build from source (Go 1.22+)

```sh
git clone https://github.com/cork12369/cone.git
cd cone
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ~/.local/bin/cone ./cmd/cone
```

## Usage

### Direct wrapper mode

```sh
cone ls -la /etc/nginx
cone find /var/log -maxdepth 2
cone ps aux
cone ss -tulpn
cone df -h
cone journalctl -u nginx -n 200 --no-pager
cone systemctl status nginx --no-pager
cone docker ps
cone docker inspect my-container
cone dig github.com
cone git diff
cone git status
cone git log -n 20
cone curl -sL https://api.github.com/repos/cork12369/cone
```

### Pipe mode (great over SSH)

Compact output from remote hosts without installing anything on them:

```sh
ssh prod "journalctl -u nginx -n 200 --no-pager" | cone pipe --journalctl
ssh prod "ps aux" | cone pipe
ssh prod "docker inspect api" | cone pipe --docker-inspect
```

### Cumulative stats

```sh
cone stats
```

## Supported Pipelines

| Category | Commands / Hints | Compaction Rules |
|---|---|---|
| Filesystem | `ls`, `find`, `df`, `du` | Hoist dominant `owner:group`, group `find` dir prefixes, filter `/dev/loop`/`tmpfs`/`overlay` |
| Systemd & Logs | `journalctl`, `systemctl`, `--logs` | Hoist `host / unit` headers, strip ANSI/CR/RFC3339 timestamps, collapse duplicates to `(xN)` |
| Processes & Net | `ps`, `ss`, `dig` | Drop `[kworker]` kernel threads, simplify `users:(("proc",pid=N))`, strip `;;` DiG comments |
| Containers | `docker ps`, `docker logs`, `docker inspect` | Deduplicate IPv4/IPv6 port pairs, strip default/empty `HostConfig` & `GraphDriver` JSON |
| Git | `git diff`, `git show`, `git status`, `git log` | Omit 18 lockfiles & generated bundles, strip `(use "git ...")` hints, compact log stanzas |
| HTTP & JSON | `curl`, `wget`, `--json`, `--html` | Auto-detect GitHub/GitLab API JSON, proportional array cap with truncation sentinel, HTML to Markdown (strips `#fragment` links & nav/script/style) |

## Safety & Configuration

- **Never breaks JSON:** Truncated JSON objects include `"_cone_truncated":true`. Truncated top-level arrays append `{"_cone_truncated":true,"shown":K,"total":N}` so agents never mistake partial results for the full list. Spill pointers print to `stderr`.
- **Private raw recovery:** When raw output is >= 4 KB and >= 1 KB is saved (or compacted output exceeds `CONE_MAX_BYTES`), full raw bytes are written to a `0600` `.raw` file inside a `0700` directory and auto-pruned after 24 hours.
- **Zero-risk escape hatch:** Set `CONE_BYPASS=1` to pass everything through raw.

| Environment Variable | Default | Purpose |
|---|---|---|
| `CONE_BYPASS` | `0` | Set to `1` to bypass compaction completely |
| `CONE_MAX_BYTES` | `32768` | Tier-2 output cap before spilling and slicing |
| `CONE_SPILL_DIR` | `$XDG_RUNTIME_DIR/cone` or `/tmp/cone-<uid>` | Directory for private `0600` `.raw` recovery files |

## Roadmap

- `cone init` for automatic agent hooks (Claude Code, Codex, Hermes)
- Additional server ops pipelines: `tailscale status`, `apt`/`dpkg`, `ufw`, `nvidia-smi`, `ip a`
- Optional user-defined TOML/YAML compaction rules

## License

[MIT](LICENSE)
