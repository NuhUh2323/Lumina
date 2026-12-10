#!/usr/bin/env bash
set -euo pipefail
project=$(cd "$(dirname "$0")/.." && pwd)
build=${LUMINA_BUILD:-/var/tmp/lumina-build}
openssl=$build/openssl-3.5.10
curl=$build/curl-8.24.0
prefix=$build/openssl-3.5.10-musl
test -x "$curl/src/curl" && exit 0
bash "$project/scripts/sources.sh"
if [[ ! -d $openssl ]]; then tar -xf "$openssl.tar.gz" -C "$build"; fi
if [[ ! -d $curl ]]; then tar -xf "$curl.tar.xz" -C "$build"; fi
export CC=musl-gcc LC_ALL=C
export CFLAGS='-O2 -idirafter /usr/include -idirafter /usr/include/x86_64-linux-gnu'
if [[ ! -f $prefix/lib/libssl.a ]]; then
    cd "$openssl"
    ./Configure linux-x86_64 --prefix="$prefix" --libdir=lib --openssldir=/etc/ssl \
        no-shared no-module no-dso no-tests
    make -j"${JOBS:-$(nproc)}" build_libs
    make install_dev
fi
cd "$curl"
LDFLAGS="-static -L$prefix/lib" CPPFLAGS="-I$prefix/include" ./configure \
    --disable-shared --enable-static --with-openssl="$prefix" \
    --with-ca-bundle=/etc/ssl/certs/ca-certificates.crt --without-ca-path \
    --disable-ldap --disable-ldaps --disable-manual \
    --without-libpsl --without-libidn2 --without-zstd --without-brotli \
    --without-nghttp2 --without-zlib --without-libssh2
make -j"${JOBS:-$(nproc)}" -C lib
make -j"${JOBS:-$(nproc)}" -C src curl LDFLAGS="-all-static -L$prefix/lib"
strip "$curl/src/curl"
readelf -h "$curl/src/curl" | grep 'Class:.*ELF64' >/dev/null
if readelf -l "$curl/src/curl" | grep 'INTERP' >/dev/null; then
    rm -f -- "$curl/src/curl"
    echo 'curl requires a dynamic loader' >&2
    exit 1
fi
