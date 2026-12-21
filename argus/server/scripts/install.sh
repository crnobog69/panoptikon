#!/bin/sh
# Downloads Iris from Argus, installs it for this user and connects it. {{…}} is filled in by Argus.
set -eu
main() {
  dir=$(mktemp -d)
  trap 'rm -rf "$dir"' EXIT
  echo "Преузимам Iris…"
  if command -v curl >/dev/null; then
    curl -fsS -o "$dir/iris.tar.gz" "http://{{server}}/iris/iris-linux.tar.gz"
  else
    wget -qO "$dir/iris.tar.gz" "http://{{server}}/iris/iris-linux.tar.gz"
  fi
  if ! echo "{{sha256}}  $dir/iris.tar.gz" | sha256sum -c >/dev/null 2>&1; then
    echo "Преузета датотека није исправна. Покушај поново." >&2
    exit 1
  fi
  tar -xzf "$dir/iris.tar.gz" -C "$dir"
  sh "$dir/install.sh" "{{code}}"
}
main # at the very end, so a download cut in half does nothing
