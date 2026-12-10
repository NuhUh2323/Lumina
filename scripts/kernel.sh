#!/usr/bin/env bash
set -euo pipefail
version=6.18.67
build=${LUMINA_BUILD:-/var/tmp/lumina-build}
mkdir -p "$build"
cd "$build"
archive=linux-$version.tar.xz
base=https://cdn.kernel.org/pub/linux/kernel/v6.x
if [[ ! -f $archive ]]; then wget -nv "$base/$archive" -O "$archive.part"; mv "$archive.part" "$archive"; fi
wget -nv "$base/sha256sums.asc" -O kernel-checksums
awk -v file="$archive" '$2 == file { print }' kernel-checksums | sha256sum -c -
if [[ ! -d linux-$version ]]; then tar -xf "$archive"; fi
cd "linux-$version"
make tinyconfig
settings=(
 64BIT PRINTK BUG MULTIUSER BINFMT_ELF BINFMT_SCRIPT BLK_DEV_INITRD RD_GZIP
 PROC_FS SYSFS TMPFS DEVTMPFS DEVPTS_MULTIPLE_INSTANCES UNIX98_PTYS TTY VT VT_CONSOLE
 VT_HW_CONSOLE_BINDING VGA_CONSOLE DUMMY_CONSOLE FRAMEBUFFER_CONSOLE FB FB_VESA FB_EFI
 SYSFB EFI EFI_STUB DMI INPUT INPUT_KEYBOARD INPUT_MOUSE KEYBOARD_ATKBD SERIO SERIO_I8042
 HID HID_GENERIC USB_HID USB_SUPPORT USB USB_XHCI_HCD USB_XHCI_PCI USB_EHCI_HCD USB_EHCI_PCI
 USB_OHCI_HCD USB_OHCI_HCD_PCI USB_UHCI_HCD
 PCI PCI_MSI SMP ACPI X86_LOCAL_APIC X86_IO_APIC ACPI_BUTTON
 SERIAL_8250 SERIAL_8250_CONSOLE
 BLOCK BLK_DEV_SD SCSI ATA SATA_AHCI ATA_PIIX BLK_DEV_NVME USB_STORAGE
 MSDOS_PARTITION EFI_PARTITION EXT4_FS FAT_FS VFAT_FS ISO9660_FS NLS NLS_CODEPAGE_437 NLS_ISO8859_1
 NET INET IPV6 PACKET UNIX NETDEVICES ETHERNET NET_VENDOR_INTEL E1000 E1000E IGB
 NET_VENDOR_REALTEK R8169 NET_VENDOR_VIRTIO VIRTIO_MENU VIRTIO_PCI VIRTIO_NET VIRTIO_BLK
 NET_VENDOR_AMD PCNET32 NET_VENDOR_BROADCOM TG3 PHYLIB FIRMWARE_IN_KERNEL
 EPOLL EVENTFD TIMERFD SIGNALFD FUTEX AIO SHMEM FHANDLE POSIX_TIMERS
 SECURITY SECURITY_DMESG_RESTRICT X86_EFI_RUNTIME_MAP
)
for option in "${settings[@]}"; do scripts/config --enable "$option"; done
scripts/config --set-str LOCALVERSION -lumina --disable LOCALVERSION_AUTO --set-str DEFAULT_HOSTNAME lumina
make olddefconfig
for option in 64BIT X86_64 SMP VT FRAMEBUFFER_CONSOLE FB_VESA FB_EFI USB_HID DEVTMPFS INET E1000; do
    grep -qx "CONFIG_${option}=y" .config || { echo "Missing kernel option: $option" >&2; exit 1; }
done
make -j"${JOBS:-$(nproc)}" bzImage
