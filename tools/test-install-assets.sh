#!/bin/sh
# Check installer archive selection without downloading or installing anything.
set -eu

root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
temp=$(mktemp -d "${TMPDIR:-/tmp}/cfx-install-assets.XXXXXXXX")
trap 'rm -rf "$temp"' 0
trap 'exit 1' HUP INT TERM
mkdir "$temp/bin"

cat >"$temp/bin/uname" <<'EOF'
#!/bin/sh
case "$1" in
  -s) printf '%s\n' "$TEST_OS" ;;
  -m) printf '%s\n' "$TEST_ARCH" ;;
  *) exit 1 ;;
esac
EOF
chmod +x "$temp/bin/uname"

check_asset() {
  os=$1 arch=$2 id=$3 expected=$4 warning=$5
  printf 'ID=%s\n' "$id" >"$temp/os-release"
  if ! output=$(PATH="$temp/bin:$PATH" TEST_OS="$os" TEST_ARCH="$arch" \
    CFX_OS_RELEASE_FILE="$temp/os-release" sh "$root/scripts/install.sh" \
    --dry-run --yes --no-color --no-shell-integration --no-file-icons \
    --prefix "$temp/prefix" 2>&1); then
    printf 'Installer failed for %s/%s/%s:\n%s\n' "$os" "$arch" "$id" "$output" >&2
    exit 1
  fi
  if ! printf '%s\n' "$output" | awk -v expected="$expected" \
    '$1 == "Package" && $2 == expected { found = 1 } END { exit !found }'; then
    printf 'Wrong package for %s/%s/%s, expected %s:\n%s\n' "$os" "$arch" "$id" "$expected" "$output" >&2
    exit 1
  fi
  if printf '%s\n' "$output" | grep -F 'No matching SDK' >/dev/null; then
    actual_warning=yes
  else
    actual_warning=no
  fi
  if [ "$actual_warning" != "$warning" ]; then
    printf 'Unexpected fallback warning for %s/%s/%s:\n%s\n' "$os" "$arch" "$id" "$output" >&2
    exit 1
  fi
}

check_asset Linux x86_64 ubuntu cfx-ubuntu-x86_64.tar.gz no
check_asset Linux aarch64 '"ubuntu"' cfx-ubuntu-arm64.tar.gz no
check_asset Linux x86_64 '"debian"' cfx-debian-x86_64.tar.gz no
check_asset Linux x86_64 "'fedora'" cfx-fedora-x86_64.tar.gz no
check_asset Linux x86_64 arch cfx-ubuntu-x86_64.tar.gz yes
check_asset Linux aarch64 debian cfx-ubuntu-arm64.tar.gz yes
check_asset Darwin arm64 '' cfx-macos-arm64.tar.gz no
printf 'Installer asset selection passed.\n'
