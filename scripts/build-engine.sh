#!/usr/bin/env bash
set -euo pipefail

source_dir=${1:?Pass the Lc0 source directory}
build_dir=${2:?Pass the Lc0 build directory}
meson setup "$build_dir" "$source_dir" --buildtype=release \
  -Db_lto=false -Ddefault_library=static -Dgtest=false \
  -Dnative_arch=false -Dpopcnt=false -Df16c=false -Dispc=false \
  -Dplain_cuda=false -Dmetal=disabled -Donnx=false \
  -Dopenblas=false -Daccelerate=false -Ddefault_search=classic -Ddefault_backend=eigen
meson compile -C "$build_dir" -j 3 lc0
