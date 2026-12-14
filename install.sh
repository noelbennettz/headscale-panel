#!/usr/bin/env bash
# Install headscale-panel on a host next to headscale.
#
# The installer creates a service user, writes a small environment file,
# generates a self-signed TLS certificate when none is given, installs the
# systemd unit and prints the one-time setup link. It never edits headscale's
# own configuration.
set -euo pipefail

die() {
	printf 'install: %s\n' "$*" >&2
	exit 1
}

usage() {
	cat <<'EOF'
usage: ./install.sh [options]

  --listen ADDR             TLS listen address (default: :8443)
  --headscale-bin PATH      headscale binary (default: headscale)
  --headscale-config PATH   headscale config (default: /etc/headscale/config.yaml)
  --dns-records PATH        host path of headscale's dns.extra_records_path file
  --tls-cert PATH           TLS certificate; use with --tls-key
  --tls-key PATH            TLS private key
  --hostname NAME           hostname for a generated certificate and the printed URL
  --binary PATH             prebuilt headscale-panel binary
  --prefix DIR              install under DIR without useradd/systemctl (local test)
  --no-systemd              write the unit but do not enable or start it
  --check                   check dependencies and host readiness, then exit
  --install-deps            install missing OS/Go packages with the host package manager
  -h, --help                show this help

Without --tls-cert/--tls-key a self-signed certificate for --hostname is
generated under /etc/headscale-panel/tls. Re-running the installer keeps the
existing hidden path, TLS paths, headscale config, DNS records path, timeout
and admin account. External TLS keys must be readable by headscale-panel.
The preflight runs before any file or service is changed; missing tools are
reported with a ready-to-copy package command.
EOF
}

src_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
prefix=
listen=
headscale_bin=
headscale_config=
dns_records=
tls_cert=
tls_key=
hostname=$(hostname -f 2>/dev/null || hostname 2>/dev/null || echo localhost)
binary=
no_systemd=0
check_only=0
install_deps=0

while (($#)); do
	case $1 in
	--listen)
		[[ $# -gt 1 && -n $2 && $2 != -* ]] || die "--listen needs an address"
		listen=$2
		shift
		;;
	--headscale-bin)
		[[ $# -gt 1 && -n $2 && $2 != -* ]] || die "--headscale-bin needs a path"
		headscale_bin=$2
		shift
		;;
	--headscale-config)
		[[ $# -gt 1 && -n $2 && $2 != -* ]] || die "--headscale-config needs a path"
		headscale_config=$2
		shift
		;;
	--dns-records)
		[[ $# -gt 1 && -n $2 && $2 != -* ]] || die "--dns-records needs a path"
		dns_records=$2
		shift
		;;
	--tls-cert)
		[[ $# -gt 1 && -n $2 && $2 != -* ]] || die "--tls-cert needs a path"
		tls_cert=$2
		shift
		;;
	--tls-key)
		[[ $# -gt 1 && -n $2 && $2 != -* ]] || die "--tls-key needs a path"
		tls_key=$2
		shift
		;;
	--hostname)
		[[ $# -gt 1 && -n $2 && $2 != -* ]] || die "--hostname needs a name"
		hostname=$2
		shift
		;;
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
	--check) check_only=1 ;;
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
	die "run as root (sudo ./install.sh), or use --prefix DIR for a local test install"
fi
if ((install_deps)) && [[ $(id -u) -ne 0 ]]; then
	die "--install-deps needs root (run with sudo, or install the packages yourself)"
fi
[[ -n $hostname ]] || hostname=localhost

bin_path=${prefix}/usr/local/bin/headscale-panel
etc_dir=${prefix}/etc/headscale-panel
state_dir=${prefix}/var/lib/headscale-panel
unit_file=${prefix}/etc/systemd/system/headscale-panel.service
env_file=$etc_dir/panel.env

# ── existing settings (a reinstall keeps the hidden path and the account) ─────
read_env() {
	if [[ -f $env_file ]]; then
		sed -n "s/^$1=//p" "$env_file" | head -1
	fi
}
existing_path=$(read_env HP_PATH)
existing_listen=$(read_env HP_LISTEN)
existing_dns_records=$(read_env HP_DNS_RECORDS_PATH)
existing_hs_bin=$(read_env HP_HEADSCALE_BIN)
existing_hs_config=$(read_env HP_HEADSCALE_CONFIG)
existing_timeout=$(read_env HP_HEADSCALE_TIMEOUT)
[[ -n $dns_records ]] || dns_records=$existing_dns_records
[[ -n $listen ]] || listen=$existing_listen
[[ -n $listen ]] || listen=:8443
[[ -n $headscale_bin ]] || headscale_bin=${existing_hs_bin:-headscale}
[[ -n $headscale_config ]] || headscale_config=${existing_hs_config:-/etc/headscale/config.yaml}
timeout_value=${existing_timeout:-15s}

# ── dependency preflight ─────────────────────────────────────────────────────
detect_pm() {
	local candidate
	for candidate in apt-get dnf yum pacman zypper apk; do
		if command -v "$candidate" >/dev/null 2>&1; then
			printf '%s\n' "$candidate"
			return
		fi
	done
}

pkg_for() {
	case $1 in
	openssl) printf 'openssl\n' ;;
	systemctl | journalctl) printf 'systemd\n' ;;
	useradd | usermod)
		case ${pm:-} in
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
	go)
		case ${pm:-} in
		apt-get) printf 'golang-go\n' ;;
		apk | pacman) printf 'go\n' ;;
		*) printf 'golang\n' ;;
		esac
		;;
	git) printf 'git\n' ;;
	*) printf '%s\n' "$1" ;;
	esac
}

install_hint() {
	local pkgs="$*"
	case ${pm:-} in
	apt-get) printf 'sudo apt-get update && sudo apt-get install -y %s' "$pkgs" ;;
	dnf) printf 'sudo dnf install -y %s' "$pkgs" ;;
	yum) printf 'sudo yum install -y %s' "$pkgs" ;;
	pacman) printf 'sudo pacman -S --needed --noconfirm %s' "$pkgs" ;;
	zypper) printf 'sudo zypper --non-interactive install %s' "$pkgs" ;;
	apk) printf 'sudo apk add %s' "$pkgs" ;;
	*) printf 'use your package manager to install: %s' "$pkgs" ;;
	esac
}

install_packages() {
	local -a pkgs=("$@")
	[[ -n ${pm:-} ]] ||
		die "no supported package manager found (apt-get, dnf, yum, pacman, zypper, apk); install these packages manually: ${pkgs[*]}"
	printf 'install: installing missing packages with %s: %s\n' "$pm" "${pkgs[*]}" >&2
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

# ── dependency preflight ─────────────────────────────────────────────────────
# Everything that can be checked without touching the host happens here, so a
# minimal machine fails with one clear list instead of a half-written install.
pm=$(detect_pm)
need_build=0
if [[ -n $binary ]]; then
	[[ -x $binary ]] || die "binary not executable: $binary"
elif [[ -x $src_dir/headscale-panel ]]; then
	binary=$src_dir/headscale-panel
else
	need_build=1
fi

required=(openssl install stat chgrp chmod mktemp dirname head sed awk grep id)
if [[ -z $prefix ]]; then
	required+=(systemctl journalctl useradd usermod runuser hostname)
fi
if ((need_build)); then
	required+=(go)
fi
missing=()
for cmd in "${required[@]}"; do
	command -v "$cmd" >/dev/null 2>&1 || missing+=("$cmd")
done
if ((${#missing[@]})); then
	pkgs=()
	declare -A seen_pkgs=()
	for cmd in "${missing[@]}"; do
		pkg=$(pkg_for "$cmd")
		if [[ -z ${seen_pkgs[$pkg]:-} ]]; then
			seen_pkgs[$pkg]=1
			pkgs+=("$pkg")
		fi
	done
	if ((install_deps)); then
		install_packages "${pkgs[@]}"
		missing=()
		for cmd in "${required[@]}"; do
			command -v "$cmd" >/dev/null 2>&1 || missing+=("$cmd")
		done
		if ((${#missing[@]})); then
			die "still missing after package install: ${missing[*]} (install these packages manually: ${pkgs[*]})"
		fi
	else
		printf 'install: missing required commands: %s\n' "${missing[*]}" >&2
		printf 'install: install them first:\n  %s\n' "$(install_hint "${pkgs[@]}")" >&2
		printf 'install: or rerun with: sudo ./install.sh --install-deps …\n' >&2
		if ((need_build)); then
			printf 'install: Go builds the panel from source; pass --binary PATH to skip Go.\n' >&2
		fi
		exit 1
	fi
fi

if [[ -z $prefix ]]; then
	[[ -d /run/systemd/system ]] ||
		die "systemd is not running on this host; the host install needs systemd (use --prefix DIR for a local test install)"
	hs_path=$(command -v "$headscale_bin" || true)
	if [[ -z $hs_path ]]; then
		die "headscale binary not found ($headscale_bin). Install Headscale first (https://headscale.net/stable/setup/installation/) or pass --headscale-bin PATH"
	fi
	headscale_bin=$hs_path
	[[ -f $headscale_config ]] ||
		die "headscale config not found: $headscale_config (pass --headscale-config PATH)"
	socket=$(awk -F'[:][[:space:]]*' '/^unix_socket:/{gsub(/["\047]/,"",$2); sub(/[[:space:]]*#.*/,"",$2); print $2; exit}' "$headscale_config")
	socket=${socket:-/var/run/headscale/headscale.sock}
	[[ -S $socket ]] ||
		die "headscale socket not found at $socket; start Headscale first and set unix_socket_permission: \"0770\" in $headscale_config"
	if ! "$headscale_bin" --config "$headscale_config" users list -o json >/dev/null 2>&1; then
		die "headscale CLI check failed as root; make sure Headscale is running and its config/socket are usable before installing"
	fi
fi

if [[ -n $tls_cert || -n $tls_key ]]; then
	[[ -n $tls_cert && -n $tls_key ]] || die "give both --tls-cert and --tls-key, or neither"
	[[ -r $tls_cert && -r $tls_key ]] || die "cannot read $tls_cert or $tls_key"
	openssl x509 -in "$tls_cert" -noout >/dev/null 2>&1 ||
		die "$tls_cert is not a valid PEM certificate"
	openssl pkey -in "$tls_key" -noout >/dev/null 2>&1 ||
		die "$tls_key is not a valid PEM private key"
fi

if ((check_only)); then
	if [[ -z $prefix ]]; then
		printf 'install: preflight OK (host install)\n'
	else
		printf 'install: preflight OK (prefix install under %s)\n' "$prefix"
	fi
	exit 0
fi

# ── binary ────────────────────────────────────────────────────────────────────
tmp_build=
if ((need_build)); then
	tmp_build=$(mktemp -d)
	binary=$tmp_build/headscale-panel
	(cd "$src_dir" && go build -o "$binary" .)
fi
cleanup() {
	if [[ -n $tmp_build ]]; then
		rm -rf "$tmp_build"
	fi
}
trap cleanup EXIT

secret_path=$existing_path
if [[ -z $secret_path ]]; then
	secret_path="/$(openssl rand -hex 16)"
fi

# ── service account (host install) ────────────────────────────────────────────
service_user=$(id -un)
if [[ -z $prefix ]]; then
	service_user=headscale-panel
	if ! id -u "$service_user" >/dev/null 2>&1; then
		useradd --system --home-dir "$state_dir" --no-create-home \
			--shell /usr/sbin/nologin "$service_user"
	fi
fi

install -d -m 0755 "$(dirname -- "$bin_path")"
install -m 0755 "$binary" "$bin_path"
if [[ -z $prefix ]]; then
	install -d -m 0700 -o "$service_user" -g "$service_user" "$state_dir"
else
	install -d -m 0700 "$state_dir"
fi
install -d -m 0755 "$etc_dir"

# ── TLS ──────────────────────────────────────────────────────────────────────
cert_path=$tls_cert
key_path=$tls_key
if [[ -z $cert_path && -z $key_path ]]; then
	existing_cert=$(read_env HP_TLS_CERT)
	existing_key=$(read_env HP_TLS_KEY)
	if [[ -n $existing_cert && -n $existing_key && -r $existing_cert && -r $existing_key ]]; then
		cert_path=$existing_cert
		key_path=$existing_key
	elif [[ -f $etc_dir/tls/cert.pem && -f $etc_dir/tls/key.pem ]]; then
		cert_path=$etc_dir/tls/cert.pem
		key_path=$etc_dir/tls/key.pem
	else
		command -v openssl >/dev/null 2>&1 || die "openssl is needed to generate a self-signed certificate"
		install -d -m 0750 "$etc_dir/tls"
		if [[ $hostname =~ ^[0-9.]+$ || $hostname == *:* ]]; then
			san="IP:$hostname"
		else
			san="DNS:$hostname"
		fi
		openssl req -x509 -newkey rsa:2048 -nodes -days 825 \
			-keyout "$etc_dir/tls/key.pem" -out "$etc_dir/tls/cert.pem" \
			-subj "/CN=$hostname" -addext "subjectAltName=$san" >/dev/null 2>&1 ||
			die "could not generate a self-signed certificate; pass --tls-cert and --tls-key"
		chmod 0644 "$etc_dir/tls/cert.pem"
		chmod 0640 "$etc_dir/tls/key.pem"
		cert_path=$etc_dir/tls/cert.pem
		key_path=$etc_dir/tls/key.pem
	fi
elif [[ -z $cert_path || -z $key_path ]]; then
	die "give both --tls-cert and --tls-key, or neither"
fi
[[ -r $cert_path && -r $key_path ]] || die "cannot read $cert_path or $key_path"
if [[ -z $prefix ]]; then
	chgrp "$service_user" "$etc_dir/tls" 2>/dev/null || true
	if [[ -f $etc_dir/tls/key.pem ]]; then
		chgrp "$service_user" "$etc_dir/tls/key.pem" 2>/dev/null || true
	fi
	if ! runuser -u "$service_user" -- test -r "$cert_path" || ! runuser -u "$service_user" -- test -r "$key_path"; then
		die "$service_user cannot read the TLS certificate or key ($cert_path / $key_path); make both readable by that user, e.g. chgrp $service_user … && chmod 0640 …"
	fi
fi

# ── headscale access ─────────────────────────────────────────────────────────
records_path=$dns_records
if [[ -z $prefix ]]; then
	hs_path=$(command -v "$headscale_bin" || true)
	[[ -n $hs_path ]] || die "headscale binary not found ($headscale_bin); pass --headscale-bin"
	headscale_bin=$hs_path
	[[ -f $headscale_config ]] || die "headscale config not found: $headscale_config (pass --headscale-config)"

	socket=$(awk -F'[:][[:space:]]*' '/^unix_socket:/{gsub(/["\047]/,"",$2); sub(/[[:space:]]*#.*/,"",$2); print $2; exit}' "$headscale_config")
	socket=${socket:-/var/run/headscale/headscale.sock}
	hs_group=$(stat -c %G "$headscale_config")
	if [[ -S $socket ]]; then
		hs_group=$(stat -c %G "$socket")
	fi
	usermod -aG "$hs_group" "$service_user" ||
		die "could not add $service_user to group $hs_group"

	if ! runuser -u "$service_user" -- test -r "$headscale_config"; then
		printf 'install: %s cannot read %s.\n' "$service_user" "$headscale_config" >&2
		printf '  Make it group-readable by %s, then rerun this installer:\n' "$hs_group" >&2
		printf '    sudo chgrp %s %s && sudo chmod 0640 %s\n' "$hs_group" "$headscale_config" "$headscale_config" >&2
		exit 1
	fi
	if ! runuser -u "$service_user" -- "$headscale_bin" --config "$headscale_config" users list -o json >/dev/null 2>&1; then
		printf 'install: headscale refused the CLI as %s.\n' "$service_user" >&2
		printf '  Check the socket setup, then rerun this installer:\n' >&2
		printf '  1. %s needs unix_socket_permission: "0770" so group %s can use the socket.\n' "$headscale_config" "$hs_group" >&2
		printf '  2. Restart headscale after changing its configuration.\n' >&2
		exit 1
	fi

	records_path=${dns_records:-$(awk -F'[:][[:space:]]*' '/^[[:space:]]*extra_records_path:/{gsub(/["\047]/,"",$2); sub(/[[:space:]]*#.*/,"",$2); print $2; exit}' "$headscale_config")}
	if [[ -n $records_path ]] && ! runuser -u "$service_user" -- test -w "$records_path"; then
		printf 'note: %s is not writable by %s; the DNS page will show records read-only.\n' "$records_path" "$service_user" >&2
		printf '      to edit records from the panel run:\n' >&2
		printf '        sudo chgrp %s %s && sudo chmod 0660 %s\n' "$service_user" "$records_path" "$records_path" >&2
		records_path=
	fi
fi

# ── environment file ─────────────────────────────────────────────────────────
cfg_value=$headscale_config
if [[ -n $prefix && ! -f $headscale_config ]]; then
	cfg_value=
fi
(
	umask 027
	cat >"$env_file" <<EOF
HP_LISTEN=$listen
HP_TLS_CERT=$cert_path
HP_TLS_KEY=$key_path
HP_PATH=$secret_path
HP_STATE_DIR=$state_dir
HP_HEADSCALE_BIN=$headscale_bin
HP_HEADSCALE_CONFIG=$cfg_value
HP_DNS_RECORDS_PATH=$dns_records
HP_HEADSCALE_TIMEOUT=$timeout_value
EOF
)
if [[ -z $prefix ]]; then
	chown root:"$service_user" "$env_file"
	chmod 0640 "$env_file"
else
	chmod 0600 "$env_file"
fi

# ── systemd unit ─────────────────────────────────────────────────────────────
install -d -m 0755 "$(dirname -- "$unit_file")"
cat >"$unit_file" <<EOF
[Unit]
Description=headscale panel
Documentation=https://github.com/noelbennettz/headscale-panel
After=network-online.target headscale.service
Wants=network-online.target

[Service]
Type=simple
User=$service_user
Group=$service_user
ExecStart=$bin_path
EnvironmentFile=$env_file
Restart=on-failure
RestartSec=2
ExecReload=/bin/kill -HUP \$MAINPID
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
PrivateDevices=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX
RestrictNamespaces=true
LockPersonality=true
MemoryDenyWriteExecute=true
CapabilityBoundingSet=
AmbientCapabilities=
ReadWritePaths=$state_dir
${records_path:+ReadWritePaths=-$records_path}

[Install]
WantedBy=multi-user.target
EOF
chmod 0644 "$unit_file"

# ── start and report ─────────────────────────────────────────────────────────
link=
if [[ -z $prefix && $no_systemd -eq 0 ]]; then
	command -v systemctl >/dev/null 2>&1 || die "systemctl not found; pass --no-systemd to skip starting the service"
	systemctl daemon-reload
	systemctl enable headscale-panel
	systemctl restart headscale-panel
	sleep 1.5
	link=$(journalctl -u headscale-panel --no-pager -n 40 -o cat 2>/dev/null |
		grep -oE 'https://[^ ]+/setup\?token=[^ ]+' | tail -1 || true)
	link=${link//<host>/$hostname}
	if [[ -z $link && ! -f $state_dir/admin.hash ]]; then
		printf 'service started; no setup link in the journal yet.\n' >&2
		printf 'see the log: sudo journalctl -u headscale-panel -n 20\n' >&2
	fi
elif [[ -z $prefix ]]; then
	printf 'unit written to %s\n' "$unit_file"
	printf 'enable it with: sudo systemctl enable --now headscale-panel\n'
fi

port=${listen##*:}
printf '\nheadscale-panel installed\n'
printf '  binary:      %s\n' "$bin_path"
printf '  config:      %s\n' "$env_file"
printf '  state:       %s\n' "$state_dir"
printf '  hidden path: %s\n' "$secret_path"
printf '  URL:         https://%s:%s%s/\n' "$hostname" "$port" "$secret_path"
if [[ -n $link ]]; then
	printf '  setup link:  %s\n' "$link"
	printf '  (the setup link works once and expires after an hour)\n'
fi
if [[ -n $prefix ]]; then
	printf '\ntest run (files carried under %s):\n' "$prefix"
	printf '  set -a; . %s; set +a; exec %s\n' "$env_file" "$bin_path"
fi
printf '\nremove it with: sudo ./uninstall.sh\n'
