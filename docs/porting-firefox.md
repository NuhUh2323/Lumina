# Porting Firefox ESR to Lumina

Lumina Live provides a musl-based console environment and a window manager for its own terminal windows. Firefox ESR needs a separate graphical profile with dynamic libraries and either X.Org or Wayland. Build it as a separate root filesystem layer and include that layer in a dedicated ISO. The steps below describe how to develop and verify an x86-64 Linux port. The graphical profile is still to be built.

## 1. Build a reference Firefox ESR package for musl

Use an x86-64 Linux build machine with sufficient memory and disk space. Mozilla recommends at least 8 GB of RAM and at least 30 GB of free disk space for a source build. Under WSL, keep the build tree on the Linux filesystem, for example in `~/src`. You can transfer source and release archives separately. [Mozilla's Linux build guide](https://source.firefox.dev/docs/setup/linux_build.html)

For the musl target ABI, start with the Alpine aports recipe at `community/firefox-esr/APKBUILD`. It provides a working example of Firefox on musl, including toolchain versions, configuration, patches, and package contents. Record the recipe commit and ESR version in your build log. Use an Alpine release, aports branch, and package repositories from the same series. [Alpine build recipe](https://github.com/alpinelinux/aports/blob/master/community/firefox-esr/APKBUILD) · [Firefox ESR for Alpine x86-64](https://pkgs.alpinelinux.org/package/edge/community/x86_64/firefox-esr)

On a clean Alpine build VM, install `alpine-sdk`, create a regular build user in the `abuild` group, and set up a signing key with `abuild-keygen -a -i`. Build the recipe as that user:

```sh
git clone https://github.com/alpinelinux/aports.git
cd aports
git switch --detach "$APORTS_COMMIT"
git rev-parse HEAD
cd community/firefox-esr
abuild -r
```

Set `APORTS_COMMIT` to the SHA of your chosen revision before running these commands. Keep the build logs, output packages, source archive, and patches. If you move the build to a different environment, reproduce the reference configuration for Clang, Rust, Python, and system libraries first. When using Mozilla's build workflow directly, choose a full source build. Mozilla's prebuilt artifacts target its supported environments. [Mozilla build modes](https://source.firefox.dev/docs/setup/linux_build.html) · [Mozilla's binary system requirements](https://www.mozilla.org/en-US/firefox/system-requirements/)

## 2. Prepare the kernel and graphical session

Check the final kernel `.config` for the separate Lumina graphical profile. Some of these options are disabled in the base ISO. Enable them in the graphical profile, run `make olddefconfig`, and check that Kconfig dependencies leave the necessary options enabled.

| Capability | Kernel options and requirements |
| --- | --- |
| Browser process isolation | `CONFIG_SECCOMP`, `CONFIG_SECCOMP_FILTER`, `CONFIG_NAMESPACES`, `CONFIG_USER_NS`, `CONFIG_PID_NS`, `CONFIG_NET_NS`, `CONFIG_IPC_NS`, and `CONFIG_UTS_NS`. Enable `CONFIG_SYSVIPC` for IPC. |
| Memory and input | `CONFIG_TMPFS`, `CONFIG_SHMEM`, `CONFIG_MEMFD_CREATE`, and `CONFIG_INPUT_EVDEV`, plus access to `/dev/shm` and input devices. |
| Video in the first test VM | `CONFIG_DRM`, `CONFIG_DRM_VIRTIO_GPU`, and `CONFIG_VIRTIO_PCI`, with `-vga virtio` in QEMU. Physical hardware needs the appropriate DRM driver. |

Start with X.Org and a simple X11 window manager. Check that a regular user can start a session, access the video and input devices, use fonts, and connect to a working D-Bus session. Open an X11 terminal before testing Firefox. To use Wayland, set up a compositor and a user session. Resolve seccomp and namespace errors in the system environment so Firefox can keep its process sandbox enabled. [Firefox's Linux sandbox](https://firefox-source-docs.mozilla.org/tools/profiler/sandbox.html)

## 3. Assemble the root filesystem layer

Collect the contents of the Firefox package and its dependencies from the same build. Include the musl dynamic loader, C and C++ libraries, GTK and its dependencies, X11 or Wayland client libraries, NSS/NSPR, fonts, GTK modules, and required configuration files. Record versions and checksums in the layer manifest. Preserve symbolic links, file permissions, and absolute library paths. [Alpine package contents](https://pkgs.alpinelinux.org/package/edge/community/x86_64/firefox-esr) · [Recipe and package layout](https://github.com/alpinelinux/aports/blob/master/community/firefox-esr/APKBUILD)

On the build host, inspect the browser ELF and its library dependencies in the staged root filesystem. The first path below is on the build host. The second is relative to the layer root. If the package includes a launcher script, inspect the ELF that the launcher runs.

```sh
readelf -l "$ROOTFS/usr/lib/firefox-esr/firefox-esr"
lddtree -R "$ROOTFS" /usr/lib/firefox-esr/firefox-esr
```

An x86-64 musl ELF needs its specified interpreter, usually `/lib/ld-musl-x86_64.so.1`. Repeat the check for `libxul.so`, helper executables, and loadable modules. `lddtree` reports ELF dependencies. Check runtime-loaded modules and configuration separately. [lddtree root option](https://github.com/gentoo/pax-utils/blob/master/lddtree.py)

Add the layer to the staged root filesystem in `scripts/live.sh` before it packs the `initramfs`. Once you have a working boot, you can move a large layer to a separate filesystem to avoid unpacking the entire browser into RAM at startup.

## 4. Test the port in QEMU

1. Boot the graphical ISO as a regular user with a writable home directory. Check DNS, the system clock, and HTTPS certificates.
2. Run Firefox with a separate profile. A headless screenshot gives you a way to test the libraries and Gecko before testing the graphical session.
3. Open a visible window under X11 or Wayland. Check keyboard input, Cyrillic text, JavaScript, TLS, file downloads, and whether the same profile works after restarting.
4. Open `about:support` and check the sandbox status. Before release, repeat the checks from a fresh image and on the target hardware.

```sh
mkdir -p "$HOME/.local/share/lumina-firefox-test"
firefox-esr --headless --profile "$HOME/.local/share/lumina-firefox-test" \
  --screenshot /tmp/firefox.png https://example.com
```

For a visible window, run `firefox-esr --profile "$HOME/.local/share/lumina-firefox-test" https://example.com` from the graphical session. [Firefox command-line options](https://source.firefox.dev/docs/browser/CommandLineParameters.html)

## 5. Prepare a release

Publish the ESR version, recipe commit, patches, kernel configuration, library manifest, and SHA-256 checksum for the finished image. Provide access to source code as required by the component licenses. For a modified Mozilla build, review the rules for using the Firefox name and logo before choosing its branding. [MPL 2.0 FAQ](https://www.mozilla.org/en-US/MPL/2.0/FAQ/) · [Mozilla distribution policy](https://www.mozilla.org/en-US/foundation/trademarks/distribution-policy/)
