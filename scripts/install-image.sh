#!/usr/bin/env bash
# Build the offline disk image used by lumina-install. All writes are to staging files.
set -euo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin LC_ALL=C
project=$(cd "$(dirname "$0")/.." && pwd)
root=$1
kernel=$2
output=$3
stage=$(mktemp -d "$(dirname "$output")/install-image.XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT

# MBR with one 64 MiB ESP at 1 MiB and an ext4 root filling the rest of the 1 GiB image.
python3 - "$stage/disk.img" <<'PY'
import os
import struct
import sys

mib = 1024 * 1024
sector = 512
size = 1024 * mib
esp_start = mib // sector
esp_size = 64 * mib // sector
root_start = esp_start + esp_size
root_size = size // sector - root_start
mbr = bytearray(sector)
mbr[440:444] = b"LUMA"
struct.pack_into("<B3sB3sII", mbr, 446, 0x80, b"\xfe\xff\xff", 0xef, b"\xfe\xff\xff", esp_start, esp_size)
struct.pack_into("<B3sB3sII", mbr, 462, 0, b"\xfe\xff\xff", 0x83, b"\xfe\xff\xff", root_start, root_size)
mbr[510:512] = b"\x55\xaa"
with open(sys.argv[1], "wb") as disk:
    disk.write(mbr)
    disk.truncate(size)
PY

mkdir -p "$stage/grub"
cp /usr/lib/grub/i386-pc/boot.img "$stage/grub/"
printf '(hd0) %s/disk.img\n' "$stage" > "$stage/grub/device.map"
printf '%s\n' 'normal' > "$stage/bios.cfg"
cat > "$stage/efi.cfg" <<'GRUB'
if regexp --set=1:root '^\(([^)]+)\)/' "$cmdpath"; then
    set prefix=($root)/boot/grub
else
    search --no-floppy --label --set=root LUMINA_BOOT
    set prefix=($root)/boot/grub
fi
normal
GRUB
modules=(part_msdos fat normal configfile linux probe regexp search search_label test serial all_video gfxterm font)
grub-mkimage -O i386-pc -p '(,msdos1)/boot/grub' -c "$stage/bios.cfg" \
    -o "$stage/grub/core.img" biosdisk "${modules[@]}"
/usr/lib/grub/i386-pc/grub-bios-setup -d "$stage/grub" -m "$stage/grub/device.map" "$stage/disk.img"
grub-mkimage -O x86_64-efi -p /boot/grub -c "$stage/efi.cfg" \
    -o "$stage/BOOTX64.EFI" "${modules[@]}"

truncate -s 64M "$stage/esp.img"
mkfs.vfat -F 32 -n LUMINA_BOOT "$stage/esp.img"
mmd -i "$stage/esp.img" ::EFI ::EFI/BOOT ::boot ::boot/grub ::boot/grub/fonts
mcopy -i "$stage/esp.img" "$stage/BOOTX64.EFI" ::EFI/BOOT/BOOTX64.EFI
mcopy -i "$stage/esp.img" "$kernel" ::boot/bzImage
mcopy -i "$stage/esp.img" "$project/boot/installed-grub.cfg" ::boot/grub/grub.cfg
mcopy -i "$stage/esp.img" /usr/share/grub/unicode.pf2 ::boot/grub/fonts/unicode.pf2
dd if="$stage/esp.img" of="$stage/disk.img" bs=1M seek=1 conv=sparse,notrunc status=none

# Populate the filesystem directly. Installed Lumina boots this ext4 root without an initramfs.
truncate -s 959M "$stage/root.img"
mkfs.ext4 -q -F -m 0 -L LUMINA_ROOT -E lazy_itable_init=0,lazy_journal_init=0 -d "$root" "$stage/root.img"
dd if="$stage/root.img" of="$stage/disk.img" bs=1M seek=65 conv=sparse,notrunc status=none

gzip -n -1 -c "$stage/disk.img" > "$output.part"
mv -- "$output.part" "$output"
sha256sum "$output" | cut -d' ' -f1 > "$output.sha256"
