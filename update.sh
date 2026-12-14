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
  --install-deps    install missing OS/Go packages with the host package manager
  -h, --help        show this help

On a host install the hidden path, TLS paths/files, headscale config and
binary path, DNS records path, timeout and admin account are kept; only the
binary, unit file and environment file are rewritten, then the service is
restarted. Missing build tools are reported with a ready-to-copy package
command; with --binary no Go toolchain is needed.
EOF
}

src_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
prefix=
pull=0
binary=
no_systemd=0
install_deps=0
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
	--install-deps) install_deps=1 ;;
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
if ((install_deps)) && [[ $(id -u) -ne 0 ]]; then
	die "--install-deps needs root (run with sudo, or install the packages yourself)"
fi

env_file=${prefix}/etc/headscale-panel/panel.env
bin_path=${prefix}/usr/local/bin/headscale-panel
[[ -f $env_file ]] || die "no install found at $env_file; run install.sh first"

# ── dependency preflight (before pulling or building anything) ────────────────
pm=
for candidate in apt-get dnf yum pacman zypper apk; do
	if command -v "$candidate" >/dev/null 2>&1; then
		pm=$candidate
		break
	fi
done

update_pkg_for() {
	case $1 in
	openssl) printf 'openssl\n' ;;
	systemctl | journalctl) printf 'systemd\n' ;;
	useradd | usermod)
		case $pm in
		apt-get) printf 'passwd\n' ;;
		apk) printf 'shadow\n' ;;
		*) printf 'shadow-utils\n' ;;
		esac
		;;
	runuser) printf 'util-linux\n' ;;
	install | stat | chgrp | chmod | mktemp | dirname | head | id) printf 'coreutils\n' ;;
	hostname) printf 'hostname\n' ;;
	awk) printf 'gawk\n' ;;
	sed) printf 'sed\n' ;;
	grep) printf 'grep\n' ;;
	git) printf 'git\n' ;;
	go)
		case $pm in
		apt-get) printf 'golang-go\n' ;;
		apk | pacman) printf 'go\n' ;;
		*) printf 'golang\n' ;;
		esac
		;;
	esac
}

update_install_hint() {
	local pkgs="$*"
	case $pm in
	apt-get) printf 'sudo apt-get update && sudo apt-get install -y %s' "$pkgs" ;;
	dnf) printf 'sudo dnf install -y %s' "$pkgs" ;;
	yum) printf 'sudo yum install -y %s' "$pkgs" ;;
	pacman) printf 'sudo pacman -S --needed --noconfirm %s' "$pkgs" ;;
	zypper) printf 'sudo zypper --non-interactive install %s' "$pkgs" ;;
	apk) printf 'sudo apk add %s' "$pkgs" ;;
	*) printf 'use your package manager to install: %s' "$pkgs" ;;
	esac
}

update_install_packages() {
	local -a pkgs=("$@")
	[[ -n $pm ]] || die "no supported package manager found; install these packages manually: ${pkgs[*]}"
	printf 'update: installing missing packages with %s: %s\n' "$pm" "${pkgs[*]}" >&2
	case $pm in
	apt-get)
		apt-get update || die "apt-get update failed; install these packages manually: ${pkgs[*]}"
		env DEBIAN_FRONTEND=noninteractive apt-get install -y "${pkgs[@]}" ||
			die "could not install: ${pkgs[*]}"
		;;
	dnf | yum) "$pm" install -y "${pkgs[@]}" || die "could not install: ${pkgs[*]}" ;;
	pacman) pacman -Sy --needed --noconfirm "${pkgs[@]}" || die "could not install: ${pkgs[*]}" ;;
	zypper) zypper --non-interactive install "${pkgs[@]}" || die "could not install: ${pkgs[*]}" ;;
	apk) apk add "${pkgs[@]}" || die "could not install: ${pkgs[*]}" ;;
	esac
}

update_needed=(openssl install stat chgrp chmod mktemp dirname head sed awk grep id)
if [[ -z $prefix ]]; then
	update_needed+=(systemctl journalctl useradd usermod runuser hostname)
fi
if ((pull)); then
	update_needed+=(git)
fi
if [[ -z $binary ]]; then
	update_needed+=(go)
fi
update_missing=()
for cmd in "${update_needed[@]}"; do
	command -v "$cmd" >/dev/null 2>&1 || update_missing+=("$cmd")
done
if ((${#update_missing[@]})); then
	update_pkgs=()
	declare -A update_seen=()
	for cmd in "${update_missing[@]}"; do
		pkg=$(update_pkg_for "$cmd")
		[[ -n $pkg ]] || continue
		if [[ -z ${update_seen[$pkg]:-} ]]; then
			update_seen[$pkg]=1
			update_pkgs+=("$pkg")
		fi
	done
	if ((install_deps)) && ((${#update_pkgs[@]})); then
		update_install_packages "${update_pkgs[@]}"
		update_missing=()
		for cmd in "${update_needed[@]}"; do
			command -v "$cmd" >/dev/null 2>&1 || update_missing+=("$cmd")
		done
	fi
	if ((${#update_missing[@]})); then
		printf 'update: missing required commands: %s\n' "${update_missing[*]}" >&2
		if ((${#update_pkgs[@]})); then
			printf 'update: install them first:\n  %s\n' "$(update_install_hint "${update_pkgs[@]}")" >&2
		fi
		if printf '%s\n' "${update_missing[@]}" | grep -qx go; then
			printf 'update: use --binary PATH to update without a Go toolchain.\n' >&2
		fi
		if printf '%s\n' "${update_missing[@]}" | grep -qx git; then
			printf 'update: omit --pull to update without git.\n' >&2
		fi
		printf 'update: or rerun with: sudo ./update.sh --install-deps …\n' >&2
		exit 1
	fi
fi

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
if ((install_deps)); then
	install_args+=(--install-deps)
fi

"$src_dir/install.sh" "${install_args[@]}"
printf '\nheadscale-panel updated (%s)\n' "$bin_path"
