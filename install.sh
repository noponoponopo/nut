#!/bin/sh
set -eu

REPO="${NUT_REPO:-noponoponopo/nut}"
INSTALL_DIR="${NUT_INSTALL_DIR:-$HOME/.local/bin}"
BINARY="nut"

detect_os() {
  case "$(uname -s)" in
    Darwin) echo "darwin" ;;
    Linux)  echo "linux" ;;
    *)
      echo "Unsupported OS: $(uname -s)" >&2
      exit 1
      ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64)  echo "amd64" ;;
    arm64|aarch64) echo "arm64" ;;
    *)
      echo "Unsupported architecture: $(uname -m)" >&2
      exit 1
      ;;
  esac
}

resolve_version() {
  if [ -n "${NUT_VERSION:-}" ]; then
    echo "${NUT_VERSION#v}"
    return
  fi

  effective_url="$(curl -fsSL -o /dev/null -w '%{url_effective}' "https://github.com/${REPO}/releases/latest")"
  effective_url="${effective_url%%\?*}"
  effective_url="${effective_url%/}"
  tag="${effective_url##*/}"

  if [ -z "$tag" ] || [ "$tag" = "releases" ] || [ "$tag" = "latest" ]; then
    echo "Failed to resolve latest release tag for ${REPO}" >&2
    exit 1
  fi

  echo "${tag#v}"
}

verify_checksum() {
  archive_path="$1"
  checksums_path="$2"
  archive_name="$(basename "$archive_path")"

  expected="$(awk -v name="$archive_name" '$2 == name { print $1 }' "$checksums_path")"
  if [ -z "$expected" ]; then
    echo "Checksum entry not found for ${archive_name}" >&2
    exit 1
  fi

  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "$archive_path" | awk '{ print $1 }')"
  elif command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "$archive_path" | awk '{ print $1 }')"
  else
    echo "Warning: sha256sum/shasum not found; skipping checksum verification" >&2
    return
  fi

  if [ "$expected" != "$actual" ]; then
    echo "Checksum mismatch for ${archive_name}" >&2
    exit 1
  fi
}

main() {
  os="$(detect_os)"
  arch="$(detect_arch)"
  version="$(resolve_version)"

  archive="${BINARY}_${version}_${os}_${arch}.tar.gz"
  base_url="https://github.com/${REPO}/releases/download/v${version}"

  tmpdir="$(mktemp -d)"
  trap 'rm -rf "$tmpdir"' EXIT INT TERM

  echo "Downloading ${BINARY} v${version} (${os}/${arch})..."
  curl -fsSL "${base_url}/${archive}" -o "${tmpdir}/${archive}"
  curl -fsSL "${base_url}/checksums.txt" -o "${tmpdir}/checksums.txt"

  verify_checksum "${tmpdir}/${archive}" "${tmpdir}/checksums.txt"

  tar -xzf "${tmpdir}/${archive}" -C "$tmpdir" "$BINARY"
  mkdir -p "$INSTALL_DIR"
  install -m 755 "${tmpdir}/${BINARY}" "${INSTALL_DIR}/${BINARY}"

  echo "Installed ${BINARY} v${version} to ${INSTALL_DIR}/${BINARY}"

  case ":${PATH}:" in
    *":${INSTALL_DIR}:"*) ;;
    *)
      echo "Add ${INSTALL_DIR} to your PATH:"
      echo "  export PATH=\"${INSTALL_DIR}:\$PATH\""
      ;;
  esac
}

main "$@"
