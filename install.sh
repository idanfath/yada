#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"

config=${XDG_CONFIG_HOME:-$HOME/.config}
data=${XDG_DATA_HOME:-$HOME/.local/share}
bin=$HOME/.local/bin

[[ $EUID != 0 ]] || { echo "Run this as yourself, not with sudo" >&2; exit 1; }
for tool in go gcc adb scrcpy xclip pw-loopback nmcli; do
    command -v "$tool" >/dev/null || { echo "Missing: $tool" >&2; exit 1; }
done
/usr/bin/python3 -I -c 'import gi; gi.require_version("Gtk", "3.0")' 2>/dev/null ||
    echo "GTK for Python is missing, so control has no label on screen: sudo apt install python3-gi gir1.2-gtk-3.0"

build=$(mktemp -d)
trap 'rm -rf "$build"' EXIT
CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags "-s -w" -o "$build/" ./cmd/yada ./cmd/yadad
gcc -shared -fPIC -O2 -Wall -o "$build/grab.so" shim/grab.c -ldl
sed "s/@USER@/$(id -un)/" system/yada.socket >"$build/yada.socket"
cp system/yada.service system/yada-webcam.service "$build/"

mkdir -p "$bin" "$config/yada" "$config/fish/completions" "$data/yada"
install -m 755 "$build/yada" "$bin/yada"
install -m 755 "$build/grab.so" "$data/yada/grab.so"
install -m 644 completions/yada.fish "$config/fish/completions/yada.fish"
[[ -e $config/yada/devices ]] || install -m 644 devices.example "$config/yada/devices"

units=/etc/systemd/system
if ! cmp -s "$build/yadad" /usr/local/libexec/yadad || ! cmp -s "$build/yada.socket" $units/yada.socket ||
    ! cmp -s "$build/yada.service" $units/yada.service ||
    ! cmp -s "$build/yada-webcam.service" $units/yada-webcam.service; then
    sudo -p "Password, to install the yada service: " sh -euc '
        install -D -o root -g root -m 755 "$1/yadad" /usr/local/libexec/yadad
        install -o root -g root -m 644 "$1/yada.socket" "$1/yada.service" "$1/yada-webcam.service" /etc/systemd/system/
        systemctl daemon-reload
        systemctl stop yada.service
        systemctl enable yada.socket
        systemctl restart yada.socket' sh "$build"
fi
echo "Installed $bin/yada. Your devices: $config/yada/devices"
