#!/usr/bin/env bash
set -euo pipefail
build=${LUMINA_BUILD:-/var/tmp/lumina-build}
mkdir -p "$build"
cd "$build"
fetch() {
    local url=$1 checksum=$2 file=${1##*/}
    if [[ ! -s $file ]]; then wget -nv "$url" -O "$file.part"; mv "$file.part" "$file"; fi
    printf '%s  %s\n' "$checksum" "$file" | sha256sum -c -
}
fetch https://busybox.net/downloads/busybox-1.38.0.tar.bz2 34f9ea6ff8636f2c9241153b9114eefa9e65674a45318ae1ef95bb5f31c53bb2
fetch https://www.leonerd.org.uk/code/libvterm/libvterm-0.3.3.tar.gz 09156f43dd2128bd347cbeebe50d9a571d32c64e0cf18d211197946aff7226e0
fetch https://curl.se/ca/cacert-2026-12-03.pem e356a5219f234da64b8589947e3a6f1ed9fc0906358c8d354d804bf3c0ff2f12
fetch https://deb.debian.org/debian/pool/main/x/xfonts-terminus/xfonts-terminus_4.49.orig.tar.gz d844fa91cf89ef9703cd0441748993f62c14051307843022d1c5e15388a27cff
fetch https://github.com/openssl/openssl/releases/download/openssl-3.5.10/openssl-3.5.10.tar.gz 809c73022dfbda5dc7c6c6908cb838d59cbbace61c02f4e6b5cbf0b3c456ca03
fetch https://curl.se/download/curl-8.24.0.tar.xz fc2186817a3966cc99567da5d7284bcd5ed0538d654a634f666ebeeeebe4b174
