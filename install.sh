#!/bin/sh
# Install peak, a terminal tool for reviewing GitHub pull requests with an AI agent.
#
#   curl -fsSL https://raw.githubusercontent.com/strikeraryu/peak/main/install.sh | sh
#
# Settings (environment variables):
#   PEAK_INSTALL_DIR  where to put the binary (default: ~/.local/bin)
#   PEAK_VERSION      a release tag such as v0.1.0 (default: the latest)
set -eu

REPO="strikeraryu/peak"
DIR="${PEAK_INSTALL_DIR:-$HOME/.local/bin}"
VERSION="${PEAK_VERSION:-}"

say() { printf '%s\n' "$*"; }
fail() { printf 'peak install: %s\n' "$*" >&2; exit 1; }
have() { command -v "$1" >/dev/null 2>&1; }

fetch() { # url [output]
	if have curl; then
		if [ $# -gt 1 ]; then curl -fsSL -o "$2" "$1"; else curl -fsSL "$1"; fi
	elif have wget; then
		if [ $# -gt 1 ]; then wget -qO "$2" "$1"; else wget -qO- "$1"; fi
	else
		fail "needs curl or wget"
	fi
}

case "$(uname -s)" in
	Darwin) OS=darwin ;;
	Linux) OS=linux ;;
	*) fail "unsupported system $(uname -s) (macOS and Linux only)" ;;
esac
case "$(uname -m)" in
	x86_64 | amd64) ARCH=amd64 ;;
	arm64 | aarch64) ARCH=arm64 ;;
	*) fail "unsupported CPU $(uname -m)" ;;
esac

if [ -z "$VERSION" ]; then
	VERSION="$(fetch "https://api.github.com/repos/$REPO/releases/latest" 2>/dev/null |
		sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n 1)" || true
fi

if [ -z "$VERSION" ]; then
	# No release yet: build from source if Go is around.
	if have go; then
		say "No release found; building with go install…"
		GOBIN="$DIR" go install "github.com/$REPO/cmd/peak@latest"
		BIN="$DIR/peak"
	else
		fail "no release found, and Go isn't installed to build from source"
	fi
else
	FILE="peak_${VERSION#v}_${OS}_${ARCH}.tar.gz"
	URL="https://github.com/$REPO/releases/download/$VERSION"
	TMP="$(mktemp -d)"
	trap 'rm -rf "$TMP"' EXIT

	say "Downloading peak $VERSION for ${OS}/${ARCH}…"
	fetch "$URL/$FILE" "$TMP/$FILE" || fail "couldn't download $URL/$FILE"
	fetch "$URL/checksums.txt" "$TMP/checksums.txt" || fail "couldn't download checksums.txt"

	WANT="$(awk -v f="$FILE" '$2 == f || $2 == "*"f { print $1 }' "$TMP/checksums.txt")"
	[ -n "$WANT" ] || fail "checksums.txt has no entry for $FILE"
	if have sha256sum; then
		GOT="$(sha256sum "$TMP/$FILE" | awk '{ print $1 }')"
	elif have shasum; then
		GOT="$(shasum -a 256 "$TMP/$FILE" | awk '{ print $1 }')"
	else
		fail "needs sha256sum or shasum to check the download"
	fi
	[ "$GOT" = "$WANT" ] || fail "checksum mismatch for $FILE: not installing it"

	tar -xzf "$TMP/$FILE" -C "$TMP" peak
	mkdir -p "$DIR"
	BIN="$DIR/peak"
	# Write next to the target, then rename, so a running peak isn't broken.
	cp "$TMP/peak" "$BIN.new"
	chmod 755 "$BIN.new"
	mv -f "$BIN.new" "$BIN"
fi

say "Installed $("$BIN" --version 2>/dev/null || echo peak) to $BIN"

case ":$PATH:" in
	*":$DIR:"*) ;;
	*) say "" ; say "$DIR is not on your PATH. Add this to your shell profile:" ; say "  export PATH=\"$DIR:\$PATH\"" ;;
esac

MISSING=""
for t in git gh; do
	have "$t" || MISSING="$MISSING $t"
done
have codex || have claude || MISSING="$MISSING codex-or-claude"
if [ -n "$MISSING" ]; then
	say ""
	say "peak also needs:$MISSING"
	say "  git     https://git-scm.com"
	say "  gh      https://cli.github.com (then: gh auth login)"
	say "  codex   https://github.com/openai/codex (the default agent)"
	say "  claude  https://claude.com/claude-code (or use it with --agent claude)"
fi

say ""
say "Run peak inside a repo you're reviewing. Update later with: peak update"
