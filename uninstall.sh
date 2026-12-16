#!/usr/bin/env bash
# Remove headscale-panel: the service, its files and its state.
#
# headscale itself, its config and its database are never touched.
set -euo pipefail

die() {
	printf 'uninstall: %s\n' "$*" >&2
	exit 1
}

usage() {
	cat <<'EOF'
usage: ./uninstall.sh [--prefix DIR] [--keep-state]

  --prefix DIR   remove a test install made with install.sh --prefix DIR
  --keep-state   keep /var/lib/headscale-panel (admin password hash)

Removes the binary, unit, environment file and TLS files. headscale and its
own configuration are left alone.
EOF
}

prefix=
keep_state=0
while (($#)); do
	case $1 in
	--prefix)
		[[ $# -gt 1 && -n $2 && $2 != -* ]] || die "--prefix needs a directory"
		prefix=$2
		shift
		;;
	--keep-state) keep_state=1 ;;
	-h | --help)
		usage
		exit 0
		;;
	*) die "unknown option: $1 (try --help)" ;;
	esac
	shift
done

if [[ -z $prefix && $(id -u) -ne 0 ]]; then
	die "run as root (sudo ./uninstall.sh) or pass --prefix DIR"
fi

binary=${prefix}/usr/local/bin/headscale-panel
etc_dir=${prefix}/etc/headscale-panel
state_dir=${prefix}/var/lib/headscale-panel
unit_file=${prefix}/etc/systemd/system/headscale-panel.service

if [[ -z $prefix ]] && command -v systemctl >/dev/null 2>&1; then
	systemctl disable --now headscale-panel.service >/dev/null 2>&1 || true
fi

rm -f "$binary" "$unit_file"
rm -rf "$etc_dir"
if [[ $keep_state -eq 0 ]]; then
	rm -rf "$state_dir"
else
	printf 'kept %s\n' "$state_dir"
fi

if [[ -z $prefix ]]; then
	if command -v systemctl >/dev/null 2>&1; then
		systemctl daemon-reload || true
	fi
	if id -u headscale-panel >/dev/null 2>&1; then
		userdel headscale-panel >/dev/null 2>&1 || true
	fi
	if command -v groupdel >/dev/null 2>&1 && getent group headscale-panel >/dev/null 2>&1; then
		groupdel headscale-panel >/dev/null 2>&1 || true
	fi
else
	# Test installs live under a caller-chosen directory: prune the empty
	# layout directories install.sh created, leaving other files untouched.
	rmdir --ignore-fail-on-non-empty \
		"$prefix/usr/local/bin" "$prefix/usr/local" "$prefix/usr" \
		"$prefix/etc/systemd/system" "$prefix/etc/systemd" "$prefix/etc" \
		"$prefix/var/lib" "$prefix/var" 2>/dev/null || true
fi

printf 'headscale-panel removed (headscale itself was not touched)\n'
