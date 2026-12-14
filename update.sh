#!/usr/bin/env bash
# Update a host install of headscale-panel in one step: build the binary from
# this checkout (optionally git pull first), then hand it to install.sh, which
# keeps the hidden path, TLS files and admin account and restarts the service.
set -euo pipefail

die() {
	printf 'update: %s\n' "$*" >&2
	exit 1
}

usage() {
	cat <<'EOF'
usage: sudo ./update.sh [options]

  --pull            run git pull --ff-only in this checkout first
  --binary PATH     install this prebuilt binary instead of building
  --prefix DIR      update a test install under DIR
  --no-systemd      do not restart the service
  -h, --help        show this help

On a host install the hidden path, TLS paths/files, headscale config and
binary path, DNS records path, timeout and admin account are kept; only the
binary, unit file and environment file are rewritten, then the service is
restarted.
EOF
}

src_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
prefix=
pull=0
binary=
no_systemd=0
while (($#)); do
	case $1 in
	--pull) pull=1 ;;
	--binary)
		[[ $# -gt 1 && -n $2 && $2 != -* ]] || die "--binary needs a path"
		binary=$2
		shift
		;;
	--prefix)
		[[ $# -gt 1 && -n $2 && $2 != -* ]] || die "--prefix needs a directory"
		prefix=$2
		shift
		;;
	--no-systemd) no_systemd=1 ;;
	-h | --help)
		usage
		exit 0
		;;
	*) die "unknown option: $1 (try --help)" ;;
	esac
	shift
done

if [[ -z $prefix && $(id -u) -ne 0 ]]; then
	die "run as root (sudo ./update.sh), or use --prefix DIR for a test install"
fi

env_file=${prefix}/etc/headscale-panel/panel.env
bin_path=${prefix}/usr/local/bin/headscale-panel
[[ -f $env_file ]] || die "no install found at $env_file; run install.sh first"

tmp_build=
cleanup() {
	if [[ -n $tmp_build ]]; then
		rm -rf "$tmp_build"
	fi
}
trap cleanup EXIT

if ((pull)); then
	command -v git >/dev/null 2>&1 || die "git is not installed"
	git -C "$src_dir" pull --ff-only || die "git pull failed; resolve it and rerun"
fi

if [[ -z $binary ]]; then
	command -v go >/dev/null 2>&1 || die "go is not installed; pass --binary PATH or install Go"
	tmp_build=$(mktemp -d)
	binary=$tmp_build/headscale-panel
	version=$(git -C "$src_dir" describe --tags --always --dirty 2>/dev/null || echo dev)
	(cd "$src_dir" && go build -ldflags "-X headscale-panel/internal/version.Version=$version" -o "$binary" .)
fi
[[ -x $binary ]] || die "binary not executable: $binary"

install_args=(--binary "$binary")
if [[ -n $prefix ]]; then
	install_args+=(--prefix "$prefix")
fi
if ((no_systemd)); then
	install_args+=(--no-systemd)
fi

"$src_dir/install.sh" "${install_args[@]}"
printf '\nheadscale-panel updated (%s)\n' "$bin_path"
