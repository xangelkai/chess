#!/usr/bin/env bash
set -euo pipefail

source_dir=${1:?Pass the Lc0 source directory}
build_dir=${2:?Pass the Lc0 build directory}
if [[ "${OS:-}" == Windows_NT ]]; then
  # Git Bash prepends its own link.exe. Meson needs the linker beside cl.exe.
  msvc_bin=$(dirname "$(command -v cl.exe)")
  export PATH="$msvc_bin:$PATH"
  if [[ "${VSCMD_ARG_TGT_ARCH:-}" == arm64 ]]; then
    # Exclude the unused trivial backend, which crashes the ARM64 compiler.
    patch="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/patches/lc0-msvc-arm64.patch"
    if ! git -C "$source_dir" apply --reverse --check "$patch" 2>/dev/null; then
      git -C "$source_dir" apply "$patch"
    fi
  fi
fi
meson setup "$build_dir" "$source_dir" --buildtype=release \
  -Db_lto=false -Ddefault_library=static -Dgtest=false \
  -Dnative_arch=false -Dpopcnt=false -Df16c=false -Dispc=false \
  -Dplain_cuda=false -Dmetal=disabled -Donnx=false \
  -Dopenblas=false -Daccelerate=false -Ddefault_search=classic -Ddefault_backend=eigen
meson compile -C "$build_dir" -j 3 lc0
