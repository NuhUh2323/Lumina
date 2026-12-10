# Building Firefox ESR Directly on Lumina

You can download the Firefox source archive with `curl` from a running Lumina session. The base live image supports the download step. Compiling and running Firefox requires a Lumina development profile with build tools, libraries, and a graphical session. The commands below run in Lumina.

## Prepare a persistent drive

The live root filesystem is stored in RAM. Use an existing **ext4** partition with enough free space. Mozilla recommends at least 30 GB of free disk space and 8 GB of RAM or more. Allow about 50 GB for a working partition. [Firefox build requirements](https://source.firefox.dev/docs/setup/linux_build.html)

List the partitions and enter the path of the one you want to use, such as `/dev/sdb1`. The commands mount an existing filesystem.

```sh
cat /proc/partitions
printf 'ext4 partition for the build: '
IFS= read -r DEV
if test -b "$DEV"; then
    mkdir -p /mnt/firefox-work
    mountpoint -q /mnt/firefox-work || mount -t ext4 "$DEV" /mnt/firefox-work
    df -k /mnt/firefox-work
else
    printf '%s\n' 'Enter the path to an existing block device.'
fi
```

## Download the source from Lumina Live

If Ethernet is still unconfigured, run:

```sh
net-up
```

The following block downloads the **Firefox ESR 153.9.0esr** source archive, the checksum list, and its signature from Mozilla. The example pins an ESR release for reproducibility. Set `ESR` to the release you intend to build when updating the guide. [Mozilla release archive](https://archive.mozilla.org/pub/firefox/releases/153.9.0esr/) · [Current Firefox versions](https://product-details.mozilla.org/1.0/firefox_versions.json)

```sh
sh <<'LUMINA'
set -eu
mountpoint -q /mnt/firefox-work || {
    printf '%s\n' 'Mount the working drive first.'
    exit 1
}
ESR=153.9.0esr
DIR="/mnt/firefox-work/firefox-$ESR"
ARCHIVE="firefox-$ESR.source.tar.xz"
BASE="https://archive.mozilla.org/pub/firefox/releases/$ESR"

mkdir -p "$DIR"
cd "$DIR"
curl -fL --retry 3 -o "$ARCHIVE" "$BASE/source/$ARCHIVE"
curl -fL --retry 3 -o SHA512SUMS "$BASE/SHA512SUMS"
curl -fL --retry 3 -o SHA512SUMS.asc "$BASE/SHA512SUMS.asc"
awk -v path="source/$ARCHIVE" -v file="$ARCHIVE" \
    '$2 == path { print $1 "  " file; found = 1 } END { if (!found) exit 1 }' \
    SHA512SUMS > "$ARCHIVE.sha512"
ls -l "$ARCHIVE" "$ARCHIVE.sha512" SHA512SUMS.asc
LUMINA
```

The archive stays on the persistent drive. Verify its checksum before extracting it in a development profile that provides `sha512sum`.

## Prepare the Lumina development profile

The profile must boot as Lumina with native **x86-64 musl** tools, including Clang/LLVM, Rust and Cargo, Python, GNU Make, pkg-config, Node.js, and GNU tar. Include GTK 3 headers and libraries, X11 or Wayland development files, and any dependencies required by the selected ESR. Enable seccomp and namespaces in the kernel for browser process isolation. Run Firefox under a regular user in a graphical session. The built-in `lumina-wm` provides framebuffer terminal windows. [Firefox system requirements](https://www.mozilla.org/en-US/firefox/system-requirements/) · [Firefox's Linux sandbox](https://firefox-source-docs.mozilla.org/tools/profiler/sandbox.html)

Use `curl` to fetch the profile's library sources as well. Pin their versions, URLs, checksums, and patches in the profile's build recipe. Publish the download commands alongside a tested recipe. The base live image does not include this development profile.

If your profile provides a `sources.sha512.tsv` manifest, place it in `/mnt/firefox-work` and run the block below. Each manifest line contains a SHA-512 checksum, an HTTPS URL, and an archive filename without directory components. Separate the fields with spaces or tabs.

```sh
sh <<'LUMINA'
set -eu
mountpoint -q /mnt/firefox-work
command -v sha512sum >/dev/null
cd /mnt/firefox-work
mkdir -p sdk-sources
while read -r hash url file; do
    case "$hash" in ''|\#*) continue ;; esac
    case "$url" in https://*) ;; *) exit 1 ;; esac
    case "$file" in ''|.*|*/*) exit 1 ;; esac
    curl -fL --retry 3 -o "sdk-sources/$file" "$url"
    printf '%s  %s\n' "$hash" "sdk-sources/$file" | sha512sum -c -
done < sources.sha512.tsv
LUMINA
```

After booting the development profile, mount the same partition. As an administrator, give the regular build user ownership of the working directory. Enter the username when prompted:

```sh
printf 'Build username: '
IFS= read -r BUILDER
if mountpoint -q /mnt/firefox-work && id "$BUILDER" >/dev/null 2>&1; then
    chown "$BUILDER" /mnt/firefox-work/firefox-153.9.0esr
fi
```

## Verify and build Firefox in Lumina

From the regular user's session in the development profile, run the block below. It checks the required tools and archive checksum. A configuration error stops the block before compilation. Match library versions and musl patches to your chosen ESR release. [Configuring mozconfig](https://source.firefox.dev/docs/setup/configuring_build_options.html)

```sh
sh <<'LUMINA'
set -eu
if test "$(id -u)" -eq 0; then
    printf '%s\n' 'Run the build as a regular user.'
    exit 1
fi

for tool in clang clang++ llvm-ar rustc cargo python3 make pkg-config node sha512sum; do
    command -v "$tool" >/dev/null || {
        printf 'The development profile is missing %s\n' "$tool"
        exit 1
    }
done
mountpoint -q /mnt/firefox-work
pkg-config --exists gtk+-3.0

ESR=153.9.0esr
DIR="/mnt/firefox-work/firefox-$ESR"
ARCHIVE="firefox-$ESR.source.tar.xz"
cd "$DIR"
sha512sum -c "$ARCHIVE.sha512"
mkdir -p src
tar -xJf "$ARCHIVE" --strip-components=1 -C src
cd src
test -x ./mach

cat > mozconfig.lumina <<'MOZCONFIG'
mk_add_options MOZ_OBJDIR=@TOPSRCDIR@/obj-lumina
ac_add_options --enable-project=browser
ac_add_options --disable-bootstrap
MOZCONFIG

export MOZCONFIG="$PWD/mozconfig.lumina"
export CC=clang CXX=clang++
./mach configure
./mach build
./mach package
ls -l obj-lumina/dist/firefox-*.tar.*
LUMINA
```

Apply any required musl patches before `./mach configure` and use the development profile's `mozconfig` settings if it provides its own. To authenticate the release, verify `SHA512SUMS.asc` against Mozilla's published signing key. The checksum step above confirms that the downloaded archive matches the checksum list.

## Install and run

In Lumina's graphical session, run the block as a regular user. Enter the path to the archive under `obj-lumina/dist`. The browser and its test profile are stored on the persistent drive.

```sh
(
set -eu
mountpoint -q /mnt/firefox-work
if test "$(id -u)" -eq 0; then
    printf '%s\n' 'Run Firefox from a regular user’s graphical session.'
    exit 1
fi
if test -z "${DISPLAY:-}${WAYLAND_DISPLAY:-}"; then
    printf '%s\n' 'Start a Lumina graphical session first.'
    exit 1
fi

printf 'Full path to the Firefox archive in obj-lumina/dist: '
IFS= read -r PACKAGE
test -f "$PACKAGE"

DIR=/mnt/firefox-work/firefox-153.9.0esr
DEST="$DIR/installed"
mkdir -p "$DEST" "$DIR/profile"
tar -xf "$PACKAGE" -C "$DEST"
"$DEST/firefox/firefox" --profile "$DIR/profile" https://example.com
)
```

Open `about:support` and check the sandbox status. Test HTTPS, keyboard input, and restarting Firefox with the same profile. [Firefox command-line options](https://source.firefox.dev/docs/browser/CommandLineParameters.html)
