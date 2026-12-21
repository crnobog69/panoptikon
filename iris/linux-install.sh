#!/bin/sh
# Installs Iris for the current user: the program in ~/.local/bin and a systemd user service.
# With a code from Argus it connects right away: sh install.sh 20261221-1448-100.101.102.103
set -eu
cd "$(dirname "$0")"
case "$(uname -m)" in
  x86_64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) echo "Нема Iris-а за $(uname -m)." >&2; exit 1 ;;
esac
mkdir -p "$HOME/.local/bin" "$HOME/.config/systemd/user"
cp "iris-$arch" "$HOME/.local/bin/iris.new"
chmod 755 "$HOME/.local/bin/iris.new"
mv "$HOME/.local/bin/iris.new" "$HOME/.local/bin/iris"
cat > "$HOME/.config/systemd/user/iris.service" <<'UNIT'
[Unit]
Description=Iris
After=network.target

[Service]
ExecStart=%h/.local/bin/iris run
Restart=always
RestartSec=5

[Install]
WantedBy=default.target
UNIT
systemctl --user daemon-reload
systemctl --user enable iris
systemctl --user restart iris
case ":$PATH:" in *":$HOME/.local/bin:"*) ;; *) echo "Ако терминал не нађе iris: $HOME/.local/bin/iris" ;; esac
range=$(cat /proc/sys/net/ipv4/ping_group_range 2>/dev/null || echo "1 0")
set -- $range
if [ "$(id -g)" -lt "$1" ] || [ "$(id -g)" -gt "$2" ]; then
  echo "Овај систем не дозвољава пинг обичном кориснику. Једном покрени:"
  echo "  sudo setcap cap_net_raw+ep $HOME/.local/bin/iris"
fi
if [ $# -gt 0 ]; then
  "$HOME/.local/bin/iris" connect "$1"
else
  echo "Iris је инсталиран. Покрени команду са стране Додај уређај: iris connect …"
fi
