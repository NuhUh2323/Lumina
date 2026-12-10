#!/usr/bin/env bash
set -euo pipefail
project=$(cd "$(dirname "$0")/.." && pwd)
build=${LUMINA_BUILD:-/var/tmp/lumina-build}
kernel=$build/linux-6.18.67
busybox=$build/busybox-1.38.0
vterm=$build/libvterm-0.3.3
terminus=$build/xfonts-terminus-4.49.orig
export LC_ALL=C GOTOOLCHAIN=go1.27.5
export PATH=/usr/sbin:/usr/bin:/sbin:/bin:$PATH

bash "$project/scripts/sources.sh"
if [[ ! -d $busybox ]]; then tar -xf "$busybox.tar.bz2" -C "$build"; fi
if [[ ! -d $vterm ]]; then tar -xf "$vterm.tar.gz" -C "$build"; fi

if [[ ! -f $terminus/ter-u16n.bdf || ! -f $terminus/OFL.TXT ]]; then tar -xf "$build/xfonts-terminus_4.49.orig.tar.gz" -C "$build"; fi

cd "$busybox"
make allnoconfig
enable=(
 STATIC ASH SH_IS_ASH ASH_JOB_CONTROL ASH_ALIAS ASH_GETOPTS ASH_BUILTIN_ECHO
 ASH_BUILTIN_PRINTF ASH_BUILTIN_TEST ASH_CMDCMD FEATURE_EDITING FEATURE_TAB_COMPLETION FEATURE_SH_MATH ASH_EXPAND_PRMT
 UNICODE_SUPPORT FEATURE_ASSUME_UNICODE
 INIT FEATURE_USE_INITTAB FEATURE_INIT_SCTTY REBOOT POWEROFF HALT
 MOUNT UMOUNT FEATURE_MOUNT_FLAGS FEATURE_MOUNT_LABEL MOUNTPOINT
 AWK CAT CHMOD CLEAR CMP CP CUT DATE DD DF DIFF DIRNAME DMESG DU ECHO ENV EXPR FALSE FIND FREE
 GREP GZIP GUNZIP HEAD HOSTNAME ID IFCONFIG IP FEATURE_IP_ADDRESS FEATURE_IP_LINK
 FEATURE_IP_ROUTE KILL LESS LN LS LSPCI LSUSB MKDIR MKNOD MKTEMP MORE MV OPENVT CHVT SETFONT
 PING PRINTF PS PWD READLINK REALPATH RM RMDIR SED SLEEP SORT STTY SYNC TAIL TAR
 TEE TEST TEST1 TEST2 TOUCH TR TRUE UDHCPC FEATURE_UDHCPC_ARPING UDHCP_DEBUG UNAME UNIQ UPTIME VI WC WHICH
 FEATURE_LS_COLOR FEATURE_LS_SORTFILES FEATURE_TAR_CREATE FEATURE_SEAMLESS_GZ FEATURE_SEAMLESS_XZ FEATURE_SEAMLESS_BZ2
)
for setting in "${enable[@]}"; do
    sed -i "s/^# CONFIG_${setting} is not set$/CONFIG_${setting}=y/" .config
done
# BusyBox's interactive configurator consumes the defaults supplied by yes.
set +o pipefail
yes '' | make oldconfig > "$build/busybox-config.log"
set -o pipefail
busybox_toolchain=(CC=musl-gcc "EXTRA_CFLAGS=-idirafter /usr/include -idirafter /usr/include/x86_64-linux-gnu")
make -j"${JOBS:-$(nproc)}" "${busybox_toolchain[@]}"

stage=$(mktemp -d "$build/live.XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
root=$stage/root
mkdir -p "$root"/{dev,proc,sys,tmp,root,run,mnt,usr/local/bin,etc/ssl/certs,usr/share/licenses,usr/share/terminfo/x,usr/share/consolefonts}
make "${busybox_toolchain[@]}" CONFIG_PREFIX="$root" install
cp -R "$project/root/." "$root/"
chmod 1777 "$root/tmp"
chmod 755 "$root/init" "$root/bin/lumina-session" "$root/usr/bin/"{nfetch,net-up,buildapp} "$root/etc/lumina-dhcp"
mknod -m 600 "$root/dev/console" c 5 1
mknod -m 666 "$root/dev/null" c 1 3
install -m 644 "$build/cacert-2026-12-03.pem" "$root/etc/ssl/certs/ca-certificates.crt"
install -m 644 /usr/share/terminfo/x/xterm "$root/usr/share/terminfo/x/xterm"

python3 "$project/scripts/font.py" "$terminus/ter-u16n.bdf" "$root/usr/share/consolefonts/lumina.psf" "$stage/font.c"
musl-gcc -O2 -Wall -Wextra -Werror -idirafter /usr/include -idirafter /usr/include/x86_64-linux-gnu -I "$vterm/include" -c "$project/src/wm/wm.c" -o "$stage/wm.o"
musl-gcc -O2 -static -s -idirafter /usr/include -idirafter /usr/include/x86_64-linux-gnu -I "$vterm/include" "$stage/wm.o" "$stage/font.c" "$vterm"/src/*.c -o "$root/usr/bin/lumina-wm"

(
    cd "$project/src/moon"
    export CGO_ENABLED=0 GOOS=linux GOARCH=amd64
    go build -mod=readonly -trimpath -ldflags '-s -w' -o "$root/usr/bin/moon" .
)

bash "$project/scripts/curl.sh"
install -m 755 "$build/curl-8.24.0/src/curl" "$root/usr/bin/curl"
install -m 644 "$build/curl-8.24.0/COPYING" "$root/usr/share/licenses/curl"
install -m 644 "$build/openssl-3.5.10/LICENSE.txt" "$root/usr/share/licenses/OpenSSL"

install -m 644 "$busybox/LICENSE" "$root/usr/share/licenses/BusyBox"
install -m 644 "$kernel/COPYING" "$root/usr/share/licenses/Linux"
install -m 644 "$kernel/LICENSES/preferred/GPL-2.0" "$root/usr/share/licenses/GPL-2.0"
install -m 644 "$terminus/OFL.TXT" "$root/usr/share/licenses/Terminus-Font"
install -m 644 "$vterm/LICENSE" "$root/usr/share/licenses/libvterm"
install -m 644 /usr/share/doc/musl/copyright "$root/usr/share/licenses/musl"
install -m 644 "$(go env GOROOT)/LICENSE" "$root/usr/share/licenses/Go"
for module in net text term sys; do
    version=$(cd "$project/src/moon" && go list -m -f '{{.Version}}' "golang.org/x/$module")
    install -m 644 "$(go env GOMODCACHE)/golang.org/x/$module@$version/LICENSE" \
        "$root/usr/share/licenses/golang-x-$module"
done

# Build the installed root before adding live-only files.
payload=$root/usr/share/lumina-install
cp "$root/etc/os-release" "$stage/os-release.live"
sed -i 's/^PRETTY_NAME="Lumina Live /PRETTY_NAME="Lumina /' "$root/etc/os-release"
bash "$project/scripts/install-image.sh" "$root" "$kernel/arch/x86/boot/bzImage" "$stage/installed.img.gz"
mv "$stage/os-release.live" "$root/etc/os-release"
mkdir -p "$payload"
install -m 644 "$stage/installed.img.gz" "$payload/disk.img.gz"
install -m 644 "$stage/installed.img.gz.sha256" "$payload/disk.img.gz.sha256"
(
    cd "$project/src/installer"
    export CGO_ENABLED=0 GOOS=linux GOARCH=amd64
    go build -mod=readonly -trimpath -ldflags '-s -w' -o "$root/usr/bin/lumina-install" .
)

for executable in "$root/bin/busybox" "$root/usr/bin/moon" "$root/usr/bin/lumina-wm" "$root/usr/bin/curl" "$root/usr/bin/lumina-install"; do
    readelf -h "$executable" | grep 'Class:.*ELF64' >/dev/null
    if readelf -l "$executable" | grep 'INTERP' >/dev/null; then
        echo "Dynamic loader found in $executable" >&2
        exit 1
    fi
done
readelf -h "$kernel/vmlinux" | grep 'Class:.*ELF64' >/dev/null
mkdir -p "$stage/iso/boot/grub" "$project/dist" "$project/work"
install -m 644 "$project/boot/grub.cfg" "$stage/iso/boot/grub/grub.cfg"
install -m 644 "$kernel/arch/x86/boot/bzImage" "$stage/iso/boot/bzImage"
install -m 644 /usr/share/doc/grub-common/copyright "$stage/iso/boot/grub/COPYRIGHT"
(
    cd "$root"
    find . -print0 | sort -z | cpio --null -o -H newc --owner=0:0 | gzip -n -6
) > "$stage/iso/boot/initramfs.gz"
name=Lumina-Live-0.3.0-x86_64.iso
grub-mkrescue -o "$stage/$name" "$stage/iso" -- -volid LUMINA_LIVE
install -m 644 "$stage/$name" "$project/dist/$name"
(
    cd "$project/dist"
    sha256sum "$name" > "$name.sha256"
)
cp "$kernel/.config" "$project/work/linux.config"
cp "$busybox/.config" "$project/work/busybox.config"
