#!/usr/bin/env python3
"""Exercise the installer against disposable virtual disks and verify persistent boots."""
import argparse
from contextlib import contextmanager
import importlib.util
from pathlib import Path
import shutil
import subprocess
import tempfile
import time

sysroot = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location("live_test", sysroot / "scripts/test-live.py")
live = importlib.util.module_from_spec(spec)
spec.loader.exec_module(live)

iso = sysroot / "dist/Lumina-Live-0.3.0-x86_64.iso"
work = sysroot / "work"


@contextmanager
def guest(mode, disk, with_iso, label):
    with tempfile.TemporaryDirectory(prefix="lumina-install-vm-") as directory, \
         (work / f"install-{mode}-{label}.log").open("wb") as log, \
         (work / f"install-{mode}-{label}-qemu.log").open("wb") as errors:
        path = Path(directory)
        bootindex = 2 if with_iso else 1
        args = ["qemu-system-x86_64", "-m", "384", "-display", "none", "-vga", "std",
                "-qmp", f"unix:{path / 'qmp'},server=on,wait=off",
                "-serial", f"unix:{path / 'serial'},server=on,wait=off",
                "-drive", f"if=none,id=target,format=raw,file={disk}",
                "-device", f"virtio-blk-pci,drive=target,bootindex={bootindex}",
                "-boot", "strict=on", "-S"]
        if with_iso:
            args += ["-drive", f"if=none,id=live,format=raw,file={iso},readonly=on",
                     "-device", "qemu-xhci", "-device", "usb-storage,drive=live,bootindex=1"]
        if mode == "uefi":
            vars_file = path / "vars.fd"
            shutil.copyfile("/usr/share/OVMF/OVMF_VARS_4M.fd", vars_file)
            args += ["-drive", "if=pflash,format=raw,readonly=on,file=/usr/share/OVMF/OVMF_CODE_4M.fd",
                     "-drive", f"if=pflash,format=raw,file={vars_file}"]

        vm = subprocess.Popen(args, stderr=errors)
        try:
            with live.connect(path / "qmp") as qmp_socket, live.connect(path / "serial") as serial_socket:
                qmp = live.QMP(qmp_socket)
                serial = live.Serial(serial_socket, log)
                qmp.run("cont")
                yield vm, qmp, serial, path
        finally:
            if vm.poll() is None:
                vm.terminate()
                vm.wait(timeout=10)


def boot_serial(qmp, serial):
    serial.wait(b"serial console", 45)
    qmp.key("down")
    qmp.key("ret")
    serial.wait(b"lumina# ", 40)


def test_menu(mode):
    with tempfile.TemporaryDirectory(prefix="lumina-install-menu-") as directory:
        disk = Path(directory) / "target.img"
        with disk.open("wb") as drive:
            drive.truncate(1280 * 1024**2)
        with guest(mode, disk, True, "menu") as (_, qmp, serial, path):
            serial.wait(b"Install Lumina", 45)
            qmp.key("down")
            qmp.key("down")
            qmp.key("ret")
            screenshot = path / "menu.ppm"
            blue = bytes.fromhex("0000aa")
            until = time.monotonic() + 15
            while time.monotonic() < until:
                qmp.run("screendump", filename=str(screenshot))
                if screenshot.read_bytes().count(blue) > 10000:
                    break
                time.sleep(0.5)
            else:
                raise AssertionError("Installer did not open from the GRUB entry")
            qmp.key("ret")
            time.sleep(0.4)
            qmp.run("screendump", filename=str(screenshot))
            shutil.copyfile(screenshot, work / f"installer-{mode}-menu.ppm")
            print(f"{mode}: installer opens directly from the GRUB menu", flush=True)


def test_installer(mode):
    with tempfile.TemporaryDirectory(prefix="lumina-install-test-") as directory:
        disk = Path(directory) / "target.img"
        initial = b"Uninstalled Lumina test drive"
        with disk.open("wb") as drive:
            drive.write(initial)
            drive.truncate(1280 * 1024**2)

        with guest(mode, disk, True, "live") as (vm, qmp, serial, path):
            boot_serial(qmp, serial)

            # Open the actual local-console installer and check its blue background.
            qmp.type("lumina-install\n")
            time.sleep(0.7)
            screenshot = path / "installer.ppm"
            qmp.run("screendump", filename=str(screenshot))
            data = screenshot.read_bytes()
            assert data.count(bytes.fromhex("0000aa")) > 10000, "Blue installer background missing"
            shutil.copyfile(screenshot, work / f"installer-{mode}.ppm")
            qmp.key("q")

            serial.command("lumina-install")
            serial.wait(b"Welcome")
            serial.sock.sendall(b"\r")
            selected = serial.wait(b"Enter: continue   B: back")
            assert "/dev/vda" in selected and "/dev/sda" not in selected
            serial.sock.sendall(b"\r")
            serial.wait(b"Confirm write")
            serial.sock.sendall(b"\x1b")
            serial.wait(b"Welcome")
            serial.sock.sendall(b"q")
            serial.wait(b"lumina# ")
            with disk.open("rb") as drive:
                assert drive.read(len(initial)) == initial, "Cancelling changed the disk"

            serial.command("lumina-install")
            serial.wait(b"Welcome")
            serial.sock.sendall(b"\r")
            serial.wait(b"/dev/vda")
            serial.sock.sendall(b"\r")
            serial.wait(b"Confirm write")
            serial.sock.sendall(b"erase /dev/vda\r")
            serial.wait(b"Installation complete", 150)
            serial.sock.sendall(b"\r")
            serial.wait(b"lumina# ")
            serial.command("poweroff")
            assert vm.wait(timeout=20) == 0

        with guest(mode, disk, False, "disk") as (vm, qmp, serial, _):
            boot_serial(qmp, serial)
            serial.command("test ! -e /usr/bin/lumina-install && grep -q ' / ext4 ' /proc/mounts && "
                           "printf 'installed Lumina\n' >/root/persistence-check && "
                           "printf '\n%s-%s\n' INSTALLED ROOT")
            serial.wait(b"INSTALLED-ROOT")
            serial.command("poweroff")
            assert vm.wait(timeout=20) == 0

        with guest(mode, disk, False, "reboot") as (vm, qmp, serial, _):
            boot_serial(qmp, serial)
            serial.command("grep -qx 'installed Lumina' /root/persistence-check && "
                           "printf '\n%s-%s\n' PERSISTENCE OK")
            serial.wait(b"PERSISTENCE-OK")
            serial.command("poweroff")
            assert vm.wait(timeout=20) == 0

    print(f"{mode}: cancelled installation preserved drive, installed from USB, booted from disk, data persisted", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--mode", choices=["bios", "uefi", "both"], default="both")
    args = parser.parse_args()
    modes = ["bios", "uefi"] if args.mode == "both" else [args.mode]
    for mode in modes:
        test_menu(mode)
        test_installer(mode)


if __name__ == "__main__":
    main()
