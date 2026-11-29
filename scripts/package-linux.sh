#!/usr/bin/env bash
set -euo pipefail

if [[ $# -lt 3 || $# -gt 4 ]]; then
  echo "usage: $0 linux-{amd64,arm64,ppc64le} VERSION ARTIFACTS_DIR [minimal]" >&2
  exit 2
fi

platform=$1
version=$2
artifacts=$3
variant=${4:-full}
dist="dist/$platform"
arch=${platform#linux-}

if [[ "$variant" != full && "$variant" != minimal ]]; then
  echo "unsupported build variant: $variant" >&2
  exit 2
fi

# The AppImage and Flatpak name an architecture by its uname -m and nfpm by
# its rpm name; "amd64" is rpm's name for a 32-bit-only architecture.
case "$platform" in
  linux-amd64) appimage_arch=x86_64 rpm_arch=x86_64 ;;
  linux-arm64) appimage_arch=aarch64 rpm_arch=aarch64 ;;
  linux-ppc64le) appimage_arch=ppc64le rpm_arch=ppc64le ;;
  *) echo "unsupported Linux platform: $platform" >&2; exit 2 ;;
esac

# The names the RPM distributions give the libraries MyGo's .deb names.
rpm_depends=(
  gtk3
  webkit2gtk4.1
  libayatana-appindicator-gtk3
)

if [[ -z "${APPIMAGETOOL:-}" || ! -x "$APPIMAGETOOL" ]]; then
  echo "APPIMAGETOOL must point to an executable appimagetool" >&2
  exit 2
fi
if ! command -v nfpm >/dev/null || ! command -v dpkg-deb >/dev/null; then
  echo "nfpm and dpkg-deb are required" >&2
  exit 2
fi

mkdir -p "$artifacts"
deb=$(find "$dist" -maxdepth 1 -type f -name '*.deb' -print -quit)
archive=$(find "$dist" -maxdepth 1 -type f -name '*.tar.gz' -print -quit)
if [[ -z "$deb" || -z "$archive" || ! -f "$dist/echo-music.desktop" || ! -f "$dist/echo-music.png" ]]; then
  echo "MyGo Linux build is missing its .deb, archive, desktop entry, or icon: $dist" >&2
  exit 1
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# MyGo packs the .deb with gzip. xz makes it about a fifth smaller, and every
# dpkg reads it.
deb_root="$tmp/deb-root"
dpkg-deb --raw-extract "$deb" "$deb_root"
# Korean, Chinese and Japanese text needs a font, and a fresh install may have
# none. Noto CJK covers all three, and a recommendation keeps it out of the
# installs that pass --no-install-recommends.
control="$deb_root/DEBIAN/control"
grep -qi '^Recommends:' "$control" || printf 'Recommends: fonts-noto-cjk\n' >>"$control"
dpkg-deb --root-owner-group -Zxz -Sextreme --build "$deb_root" "$artifacts/$(basename "$deb")"
cp "$archive" "$artifacts/"

# Build an RPM with the same installed file layout as MyGo's Debian package.
rpm_root="$tmp/rpm-root"
mkdir -p "$rpm_root"
dpkg-deb --extract "$artifacts/$(basename "$deb")" "$rpm_root"
# The dependency list is expanded by the shell, so the heredoc is unquoted and
# the rpm architecture is passed under its own name.
rpm_depends_yaml=$(printf '  - %s\n' "${rpm_depends[@]}")
cat > "$tmp/nfpm.yaml" <<EOF
name: echomusic
# An .rpm built with arch "amd64" goes to the i686 dependencies, which take
# the 32-bit libraries; rpm knows the one x86-64 name as "x86_64".
arch: $rpm_arch
platform: linux
version: $version
maintainer: Echo Music contributors
description: YouTube Music desktop client
license: GPL-3.0-only
homepage: https://github.com/EchoMusicApp/Desktop
depends:
$rpm_depends_yaml
recommends:
  - google-noto-sans-cjk-fonts
rpm:
  compression: xz
contents:
  - src: $rpm_root/
    dst: /
    type: tree
    expand: true
EOF
ARCH="$rpm_arch" VERSION="$version" RPM_ROOT="$rpm_root" \
  nfpm package --config "$tmp/nfpm.yaml" --packager rpm \
    --target "$artifacts/Echo Music-$version-linux-$arch.rpm"

# The architecture and the /opt layout show neither in the file name, and a
# wrong architecture still names its 32-bit dependencies, so check the built
# package itself.
rpm_file="$artifacts/Echo Music-$version-linux-$arch.rpm"
if ! rpm -qp --qf '%{ARCH}\n' "$rpm_file" | grep -qx "$rpm_arch"; then
  echo "$rpm_file is not built for $rpm_arch" >&2
  exit 1
fi
if ! rpm -qp --list "$rpm_file" | grep -q '^/opt/echo-music/echo-music$'; then
  echo "$rpm_file does not install the app in /opt/echo-music" >&2
  exit 1
fi
rpm2cpio "$rpm_file" | cpio -i --to-stdout --quiet ./opt/echo-music/echo-music \
  >"$tmp/app-from-rpm" 2>/dev/null || true
# od splits the header of more than four bytes across lines, so compare the
# four that make an ELF file.
if [ "$(head -c 4 "$tmp/app-from-rpm" | od -An -tx1 | tr -d ' \n')" != 7f454c46 ]; then
  echo "$rpm_file holds no ELF executable as its app" >&2
  exit 1
fi

# Keep the executable and its resources together under usr/bin so MyGo can
# resolve bundled resources beside its executable inside the AppImage.
appdir="$tmp/Echo Music.AppDir"
mkdir -p "$appdir/usr/bin"
tar -xzf "$archive" -C "$appdir/usr/bin"
# MyGo writes its file list with a temporary file's mode, 0600, and
# appimagetool refuses a file that not every user can read.
chmod -R a+rX "$appdir/usr/bin"
cp "$dist/echo-music.desktop" "$appdir/echo-music.desktop"
cp "$dist/echo-music.png" "$appdir/echo-music.png"
sed -i 's/^Exec=.*/Exec=AppRun/' "$appdir/echo-music.desktop"
# The minimal build ships no ffmpeg, yt-dlp or QuickJS and takes them from
# PATH, but the AppImage's own mount point is on PATH, where the copies a
# full build stacks there would shadow the system's.
if [[ "$variant" == minimal ]]; then
  cat > "$appdir/AppRun" <<'EOF'
#!/bin/sh
HERE="$(dirname "$(readlink -f "$0")")"
CLEAN=""
old_ifs=$IFS
IFS=:
for entry in $PATH; do
  [ "$entry" = "$HERE" ] && continue
  CLEAN="${CLEAN:+$CLEAN:}$entry"
done
IFS=$old_ifs
PATH="$CLEAN"
export PATH
exec "$HERE/usr/bin/echo-music" "$@"
EOF
else
  cat > "$appdir/AppRun" <<'EOF'
#!/bin/sh
HERE="$(dirname "$(readlink -f "$0")")"
exec "$HERE/usr/bin/echo-music" "$@"
EOF
fi
chmod +x "$appdir/AppRun"

APPIMAGETOOL_APP_NAME="Echo Music" VERSION="$version" ARCH="$appimage_arch" \
  "$APPIMAGETOOL" --appimage-extract-and-run --no-appstream \
    "$appdir" "$artifacts/Echo Music-$version-linux-$arch.AppImage"

# The Flatpak runs in a sandbox with its own runtime, so it cannot find ffmpeg
# or yt-dlp on the host. Only the full build, which bundles them, gets one.
# It repackages the same files as the AppImage with `flatpak build-*`, which
# runs nothing from the target architecture, so arm64 needs no emulation.
if [[ "$variant" == full ]]; then
  if ! command -v flatpak >/dev/null; then
    echo "flatpak is required" >&2
    exit 2
  fi
  app_id=echo.music.iad1tya
  runtime_version=48
  build="$tmp/flatpak-build"
  repo="$tmp/flatpak-repo"
  if ! flatpak build-init --arch="$appimage_arch" "$build" "$app_id" \
    org.gnome.Sdk org.gnome.Platform "$runtime_version"; then
    echo "the .flatpak needs org.gnome.Sdk//$runtime_version for $appimage_arch, from flathub" >&2
    exit 2
  fi
  mkdir -p "$build/files/bin" "$build/files/share/applications" \
    "$build/files/share/icons/hicolor/512x512/apps"
  tar -xzf "$archive" -C "$build/files/bin"
  # Flatpak rejects an icon larger than 512x512, and the app icon is 1024x1024.
  convert "$dist/echo-music.png" -resize 512x512 \
    "$build/files/share/icons/hicolor/512x512/apps/$app_id.png"
  sed -e 's/^Exec=.*/Exec=echo-music %U/' -e "s/^Icon=.*/Icon=$app_id/" \
    "$dist/echo-music.desktop" > "$build/files/share/applications/$app_id.desktop"
  # Import reads the user's browser profiles, and the Secret Service key that
  # encrypts a Chromium browser's cookies. The sign-in window also starts the
  # browser on the host through flatpak-spawn, which needs
  # org.freedesktop.Flatpak. That would leave the sandbox, so the bundle does
  # not ask for it: the dialog shows the override that grants it. A Flatpak
  # or Snap browser needs write access too: its sign-in profile is made in
  # its data.
  browser_access=(--talk-name=org.freedesktop.secrets)
  for dir in xdg-config/google-chrome xdg-config/BraveSoftware \
    xdg-config/microsoft-edge xdg-config/net.imput.helium \
    xdg-config/mozilla xdg-config/zen home/.mozilla home/.zen; do
    browser_access+=("--filesystem=$dir:ro")
  done
  for dir in com.google.Chrome org.chromium.Chromium com.microsoft.Edge \
    com.brave.Browser com.vivaldi.Vivaldi org.mozilla.firefox \
    app.zen_browser.zen; do
    browser_access+=("--filesystem=~/.var/app/$dir")
  done
  browser_access+=('--filesystem=~/snap/chromium' '--filesystem=~/snap/firefox')
  flatpak build-finish "$build" --command=echo-music \
    --share=network --share=ipc \
    --socket=wayland --socket=fallback-x11 --socket=pulseaudio --device=dri \
    --talk-name=org.kde.StatusNotifierWatcher \
    --talk-name=org.freedesktop.Notifications \
    --own-name='org.mpris.MediaPlayer2.echomusic.*' \
    "${browser_access[@]}"
  flatpak build-export --arch="$appimage_arch" "$repo" "$build"
  flatpak build-bundle --arch="$appimage_arch" \
    --runtime-repo=https://dl.flathub.org/repo/flathub.flatpakrepo \
    "$repo" "$artifacts/Echo Music-$version-linux-$arch.flatpak" "$app_id"
fi

# makepkg groups what it installs under /opt as "thumbnails" and reads a
# file of another group as that group's user, which it cannot resolve. A
# set-group directory gives MyGo's copies that group; a minimal app has no
# bin/, so a full one gets it over the tree.
pkgbuild=$(find "$dist" -maxdepth 1 -type f -name PKGBUILD -print -quit)
if [[ -n "$pkgbuild" && "$variant" == full ]]; then
  opt_dir="\"\$pkgdir\"/opt/echo-music"
  awk -v opt="$opt_dir" '
    $0 == "\tinstall -d " opt {
      print "\tinstall -d -m 2775 " opt
      next
    }
    index($0, "\tcp -dR -- ") == 1 {
      print
      print "\tchgrp -R thumbnails " opt
      next
    }
    { print }
  ' "$pkgbuild" > "$pkgbuild.new"
  mv "$pkgbuild.new" "$pkgbuild"
fi

if [[ "$variant" == minimal ]]; then
  for file in "$artifacts"/*; do
    [[ -f "$file" ]] || continue
    if [[ "$file" == *.tar.gz ]]; then
      mv "$file" "${file%.tar.gz}-minimal.tar.gz"
    else
      mv "$file" "${file%.*}-minimal.${file##*.}"
    fi
  done
fi
