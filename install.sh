#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"

config=${XDG_CONFIG_HOME:-$HOME/.config}
state=${XDG_STATE_HOME:-$HOME/.local/state}
data=${XDG_DATA_HOME:-$HOME/.local/share}
bin=$HOME/.local/bin

for tool in go gcc adb scrcpy xclip pw-loopback; do
    command -v "$tool" >/dev/null || { echo "Missing: $tool" >&2; exit 1; }
done
/usr/bin/python3 -I -c 'import gi; gi.require_version("Gtk", "3.0")' 2>/dev/null ||
    echo "GTK for Python is missing, so control has no label on screen: sudo apt install python3-gi gir1.2-gtk-3.0"

mkdir -p "$bin" "$config/yada" "$config/fish/completions" "$state/yada" "$data/yada"
go build -trimpath -ldflags "-s -w" -o "$bin/yada.new" ./cmd/yada
mv "$bin/yada.new" "$bin/yada"
gcc -shared -fPIC -O2 -Wall -o "$data/yada/grab.so.new" shim/grab.c -ldl
mv "$data/yada/grab.so.new" "$data/yada/grab.so"
install -m 644 completions/yada.fish "$config/fish/completions/yada.fish"

[[ -e $config/yada/devices ]] || cp devices.example "$config/yada/devices"
echo "Installed $bin/yada. Your devices: $config/yada/devices"
