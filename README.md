# Lumina Live 0.3.0 “Selene”

Lumina is a minimal, Unix-like live system for x86-64 computers. It uses Linux 6.18.67, a small init script, BusyBox with musl, and GRUB. Debian, including Debian under WSL, provides the build tools. The finished image boots on its own and keeps its live root filesystem in RAM.

## Boot from USB

1. In Rufus, select your USB drive and `dist/Lumina-Live-0.3.0-x86_64.iso`. Writing the image erases the selected USB drive.
2. Click **Start**. When Rufus asks how to write the image, select **DD Image mode** to preserve the hybrid ISO's boot layout. [Rufus FAQ](https://github.com/pbatard/rufus/wiki/FAQ)
3. Select the USB drive in your computer's boot menu. The image supports legacy BIOS and x86-64 UEFI with Secure Boot disabled.
4. In GRUB, choose **Lumina Live 0.3.0**. The console appears after a few seconds. Select the **serial console** entry to use a serial terminal.

The live console runs as root. Internal disks stay unmounted by default. Changes to the live filesystem disappear when the system powers off. Save files you want to keep on a separately mounted drive. Use `poweroff` to shut down.

## Install to disk

Choose **Install Lumina 0.3.0** in GRUB, or run `lumina-install` from the live console.

1. Press **Enter** on the blue setup screen, use the arrow keys to select an internal drive, then press **Enter** again.
2. Check the drive path, model, and size. Type the confirmation shown on screen, such as `erase /dev/vda`. The path must match exactly. You can go back before confirming.
3. When you see **Installation complete**, press **Enter**, run `reboot`, remove the installation media, and boot from the installed drive.

The installer replaces the partition table on the selected drive. Back up files you want to keep before installing. The installer accepts idle internal SATA, NVMe, and VirtIO drives with 512-byte logical sectors and a capacity of at least 1 GiB. USB drives and drives in use are excluded from the list. This release uses the first 1 GiB and leaves the rest unallocated. The installed system boots from ext4 and keeps files across restarts. Keep Secure Boot disabled when using UEFI.

### Test disk in QEMU

From the repository root in PowerShell, create a blank virtual disk and attach it alongside the ISO. The first command fails if the disk image already exists.

```powershell
wsl -d Debian -- bash -lc 'set -eC; : > lumina-test.img; truncate -s 2G lumina-test.img'
wsl -d Debian -- qemu-system-x86_64 -m 384 -vga std -display sdl -boot d -cdrom dist/Lumina-Live-0.3.0-x86_64.iso -drive file=lumina-test.img,if=virtio,format=raw -nic user,model=e1000
```

After installation, shut down the live system. Run the same QEMU command with `-boot c` and remove both `-cdrom` and the ISO path.

## Commands

| Command | What it does |
| --- | --- |
| `nfetch` | Shows system information beside a penguin with a crescent moon. |
| `lumina-wm` | Opens up to six overlapping terminal windows on the Linux framebuffer. |
| `net-up` | Requests an IPv4 address and DNS settings via DHCP over Ethernet. Pass an interface name to choose one explicitly. |
| `moon https://example.com` | Opens a text page over HTTP or HTTPS. |
| `moon -dump https://example.com` | Prints a page and its links to the terminal. |
| `curl -fL -o src.tar.gz URL` | Downloads a file over HTTP or HTTPS and follows redirects. |
| `buildapp install ./hello` | Installs a compiled binary in `/usr/local/bin`. |

On the gray desktop, press **Ctrl+G**, release both keys, and press a lowercase command key. Use `n` to open a window, `t` to switch focus, `x` to close the active window, `w`, `a`, `s`, or `d` to move it, and `q` to return to the console. The window manager uses the keyboard and requires `/dev/fb0` in a color mode of at least 640 × 480. It runs terminal applications. X11 and Wayland applications require a separate graphical session. [Window manager guide](docs/using-lumina-wm.md)

In Moon, press **Enter** after each command. Use `n` or `p` to scroll by a page, `j` or `k` to scroll by a line, and `g` or `G` to jump to the beginning or end. Enter a link number to open it. Use `forms` to list HTML forms, then `form 1` to fill out the first form and confirm submission. Moon hides passwords as you type and sends them only in same-origin HTTPS POST requests. Cookies last until you exit Moon. Ordinary HTML forms support hidden fields, select lists, and checkboxes. Sites that require JavaScript, a CAPTCHA, or file uploads need a full browser. Enter `?` for the command list.

Lumina includes Ethernet drivers for adapters such as Intel e1000/e1000e and Realtek r8169. Network setup in this release uses wired Ethernet.

## Port an application

Build your application on x86-64 Linux or in WSL. The project's `buildapp` script uses musl-gcc for static C builds and the Go toolchain for static Go builds.

```sh
LUMINA_SRC="$PWD"  # Run this from the Lumina repository root.
cd /path/to/your/project
sh "$LUMINA_SRC/root/usr/bin/buildapp" c ./hello main.c
# For a Go project:
sh "$LUMINA_SRC/root/usr/bin/buildapp" go ./hello .
```

In Lumina, connect Ethernet with `net-up`, then download an archive or a compiled binary. This example fetches a small source archive from GitHub.

```sh
curl -fL -o hello-world.tar.gz https://github.com/octocat/Hello-World/archive/refs/heads/master.tar.gz
tar -xzf hello-world.tar.gz
```

Transfer your binary to Lumina on an external drive and run `buildapp install ./hello`. To include it in the next ISO, place it in `root/usr/local/bin/` and rebuild. Set its executable bit on the build host or in the build script. Applications are installed manually.

For a graphical browser, see [Porting Firefox ESR to Lumina](docs/porting-firefox.md) and [Building Firefox ESR directly on Lumina](docs/native-firefox-lumina.md).

## Build from source

Install the tools below on Debian 13 or in Debian under WSL. Run the build as root so it can create the device nodes needed by the initramfs. The kernel and BusyBox build trees use the Linux filesystem at `/var/tmp/lumina-build`. Set `LUMINA_BUILD` to choose another directory, or `JOBS` to limit parallel builds.

```sh
apt-get install build-essential bc bison flex libelf-dev libssl-dev libncurses-dev \
    linux-libc-dev musl-tools grub-pc-bin grub-efi-amd64-bin grub-common \
    xorriso cpio mtools dosfstools e2fsprogs golang-go python3 wget
# Run from the Lumina repository root.
bash build.sh
```

The first build downloads the source archives and Go 1.27.5. Find the finished ISO and its SHA-256 checksum in `dist/`. The installer, browser, and window manager sources are in `src/`, the filesystem overlay is in `root/`, and the GRUB configuration is in `boot/`.

Install `qemu-system-x86` and `ovmf` to test USB boot with `python3 scripts/test-live.py`. Add `--https` to test Internet access. Run `python3 scripts/test-install.py` to test installation on disposable virtual disks. Logs and screenshots are written to `work/`.

## Upstream components

- Linux 6.18.67. [Linux source](https://cdn.kernel.org/pub/linux/kernel/v6.x/linux-6.18.67.tar.xz)
- BusyBox 1.38.0. [BusyBox source](https://busybox.net/downloads/busybox-1.38.0.tar.bz2)
- GRUB and musl from the Debian build environment. [GRUB source package](https://sources.debian.org/src/grub2/) · [musl source package](https://sources.debian.org/src/musl/)
- libvterm 0.3.3 for terminal emulation. [libvterm source](https://www.leonerd.org.uk/code/libvterm/libvterm-0.3.3.tar.gz)
- Go and the browser's Go modules. Module versions are pinned in `src/moon/go.mod`. [Go source](https://go.googlesource.com/go/)
- The Lumina console font uses Terminus Font with Cyrillic glyphs and a crescent moon. [Terminus Font source](https://terminus-font.sourceforge.net/)
- curl 8.24.0 and OpenSSL 3.5.10. [curl source](https://curl.se/download.html) · [OpenSSL source](https://openssl-library.org/source/)
- Mozilla root certificates. [Certificate bundle archive](https://curl.se/ca/cacert-2026-12-03.pem)

## Credits

- NuhUh2323 — Creator and maintainer of Lumina.
- OpenAI Codex (ChatGPT) — AI-assisted development.
