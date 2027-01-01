#!/usr/bin/env bash
# Package the Linux AppDir prepared by desktop/build.sh.
set -euo pipefail

appdir=${1:?expected AppDir}
version=${2:?expected release version}
stage=${3:?expected staging directory}
# A tilde sorts release candidates before the final version in both
# package managers. Keep the original tag spelling on download filenames.
package_version=${version/-/\~}
package_version=${package_version//-/.}
if [[ ! $package_version =~ ^[0-9][0-9a-zA-Z.+~]*$ ]]; then
    echo "Invalid package version: $version" >&2
    exit 1
fi

mkdir -p dist "$stage/deb/DEBIAN" "$stage/rpm/SPECS"
cp -a "$appdir/usr" "$stage/deb/"
cat > "$stage/deb/DEBIAN/control" <<EOF
Package: tokensaver-desktop
Version: $package_version
Architecture: amd64
Section: devel
Priority: optional
Maintainer: TokenSaver contributors <nhrbuilds@users.noreply.github.com>
Depends: libc6 (>= 2.34), libgtk-3-0t64 | libgtk-3-0, libwebkit2gtk-4.1-0
Description: TokenSaver desktop app, CLI and MCP server
 Search files, condense command output and review coding agent usage.
EOF
dpkg-deb -Zxz -z3 --root-owner-group --build "$stage/deb" "dist/tokensaver-desktop_${version}_amd64.deb"

# Preserve the release executable and documentation byte for byte.
cat > "$stage/rpm/SPECS/tokensaver.spec" <<'EOF'
%global debug_package %{nil}
%global __os_install_post %{nil}
%global _build_id_links none
Name: tokensaver-desktop
Version: %{release_version}
Release: 1
Summary: TokenSaver desktop app, CLI and MCP server
License: Apache-2.0
BuildArch: x86_64
Requires: libgtk-3.so.0()(64bit)
Requires: libwebkit2gtk-4.1.so.0()(64bit)

%description
Search files, condense command output and review coding agent usage with TokenSaver.

%install
mkdir -p "%{buildroot}"
cp -a "$APPDIR/usr" "%{buildroot}/"

%files
%defattr(-,root,root,-)
%{_bindir}/tokensaver
%{_datadir}/applications/tokensaver.desktop
%{_datadir}/icons/hicolor/*/apps/tokensaver.*
%doc %{_datadir}/doc/*
EOF
APPDIR="$appdir" rpmbuild -bb --define "_topdir $stage/rpm" \
    --define "_tmppath $stage" \
    --define "release_version $package_version" "$stage/rpm/SPECS/tokensaver.spec"
mv "$stage/rpm/RPMS/x86_64/tokensaver-desktop-$package_version-1.x86_64.rpm" \
    "dist/tokensaver-desktop_${version}_x86_64.rpm"
