#!/usr/bin/env python3
"""Boot the hybrid ISO as USB media in BIOS and UEFI QEMU guests."""
import argparse
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
from pathlib import Path
import re
import shutil
import socket
import subprocess
import tempfile
import threading
import time
from urllib.parse import parse_qs, urlsplit


class Fixture(BaseHTTPRequestHandler):
    def send_page(self, data, cookie=None):
        self.send_response(200)
        self.send_header("Content-Type", "text/html; charset=utf-8")
        self.send_header("Content-Length", str(len(data)))
        if cookie:
            self.send_header("Set-Cookie", cookie)
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        path = urlsplit(self.path)
        if path.path == "/":
            self.send_page(b'<h1>Moon integration fixture</h1><a href="/next">Next page</a><script>hidden test content</script>')
        elif path.path == "/next":
            self.send_page(b"<h1>Moon followed the relative URL</h1>")
        elif path.path == "/forms":
            rows = b"".join(f"<p>Row {index}</p>".encode() for index in range(1, 61))
            self.send_page(rows + b"""
                <form action="/register" method="post">
                  <input type="hidden" name="csrf" value="moon-fixture">
                  <label for="username">Name</label><input id="username" name="name" required>
                  <select name="lang"><option value="en">English</option><option value="ru">Russian</option></select>
                  <label><input name="ok" type="checkbox" required>Accept terms</label>
                  <button name="intent" value="register">Register</button>
                </form>
                <form action="/search"><input name="q"><button>Search</button></form>
            """, "session=moon; Path=/")
        elif path.path == "/search" and parse_qs(path.query) == {"q": ["lumina docs"]}:
            self.send_page(b"<h1>GET search accepted</h1>")
        else:
            self.send_error(404)

    def do_POST(self):
        length = int(self.headers.get("Content-Length", "0"))
        values = parse_qs(self.rfile.read(length).decode())
        if self.path == "/register" and self.headers.get("Cookie") == "session=moon" and values == {
            "name": ["Selene"], "csrf": ["moon-fixture"], "lang": ["ru"],
            "ok": ["on"], "intent": ["register"],
        }:
            self.send_page(b"<h1>Form submission and session cookie accepted</h1>")
        else:
            self.send_error(400)


def connect(path):
    until = time.monotonic() + 10
    while time.monotonic() < until:
        sock = socket.socket(socket.AF_UNIX)
        try:
            sock.connect(str(path))
            return sock
        except (FileNotFoundError, ConnectionRefusedError):
            sock.close()
            time.sleep(0.05)
    raise RuntimeError(f"QEMU socket unavailable: {path}")


class QMP:
    def __init__(self, sock):
        self.sock = sock
        sock.settimeout(8)
        self.stream = sock.makefile("rb")
        json.loads(self.stream.readline())
        self.run("qmp_capabilities")

    def run(self, command, **arguments):
        msg = {"execute": command, "arguments": arguments}
        self.sock.sendall(json.dumps(msg).encode() + b"\n")
        while True:
            result = json.loads(self.stream.readline())
            if "return" in result:
                return result["return"]
            if "error" in result:
                raise RuntimeError(result["error"])

    def key(self, *codes):
        self.run("send-key", keys=[{"type": "qcode", "data": code} for code in codes],
                 **{"hold-time": 30})
        time.sleep(0.055)

    def type(self, line):
        symbols = {" ": "spc", "-": "minus", ".": "dot", "/": "slash", "\n": "ret"}
        for character in line:
            self.key(symbols.get(character, character))


class Serial:
    def __init__(self, sock, log):
        self.sock = sock
        self.log = log

    def wait(self, needle, timeout=30):
        deadline = time.monotonic() + timeout
        output = b""
        while time.monotonic() < deadline:
            self.sock.settimeout(max(deadline - time.monotonic(), 0.01))
            try:
                data = self.sock.recv(16384)
            except TimeoutError:
                break
            if not data:
                break
            self.log.write(data)
            self.log.flush()
            output += data
            if needle in output:
                return output.decode(errors="replace")
        raise RuntimeError(f"Serial did not contain {needle!r}")

    def command(self, line):
        self.sock.sendall(line.encode() + b"\r")


def test(firmware, iso, port, work, https):
    mode = "uefi" if firmware else "bios"
    with tempfile.TemporaryDirectory(prefix="lumina-test-") as directory:
        path = Path(directory)
        args = ["qemu-system-x86_64", "-m", "256", "-display", "none", "-vga", "std",
                "-qmp", f"unix:{path / 'qmp'},server=on,wait=off",
                "-serial", f"unix:{path / 'serial'},server=on,wait=off",
                "-drive", f"if=none,id=stick,format=raw,file={iso},readonly=on",
                "-device", "qemu-xhci", "-device", "usb-storage,drive=stick,bootindex=1",
                "-netdev", "user,id=net", "-device", "e1000,netdev=net",
                "-boot", "strict=on", "-S"]
        if firmware:
            vars_file = path / "vars.fd"
            shutil.copyfile("/usr/share/OVMF/OVMF_VARS_4M.fd", vars_file)
            args += ["-drive", f"if=pflash,format=raw,readonly=on,file={firmware}",
                     "-drive", f"if=pflash,format=raw,file={vars_file}"]

        with (work / f"qemu-{mode}.log").open("wb") as error_log, \
             (work / f"serial-{mode}.log").open("wb") as serial_log:
            vm = subprocess.Popen(args, stderr=error_log)
            try:
                with connect(path / "qmp") as qmp_socket, connect(path / "serial") as serial_socket:
                    qmp = QMP(qmp_socket)
                    serial = Serial(serial_socket, serial_log)
                    qmp.run("cont")
                    serial.wait(b"serial console", 35)
                    qmp.key("down")
                    qmp.key("ret")
                    serial.wait(b"system information", 30)
                    serial.command("nfetch; test -c /dev/fb0 && printf '\\n%s-%s\\n' FRAMEBUFFER OK")
                    summary = serial.wait(b"FRAMEBUFFER-OK")
                    assert "6.18.67-lumina" in summary and "x86_64" in summary and "☾" in summary
                    qmp.type("lumina-wm\n")
                    time.sleep(1)
                    qmp.key("ctrl", "g")
                    qmp.key("n")
                    time.sleep(0.3)
                    qmp.type("nfetch\n")
                    time.sleep(0.4)
                    # QMP writes locally. Copy to the project only after the capture completes.
                    screenshot = path / "windows.ppm"
                    qmp.run("screendump", filename=str(screenshot))
                    data = screenshot.read_bytes()
                    assert re.match(rb"P6\n[0-9]+ [0-9]+\n255\n", data)
                    assert data.count(bytes.fromhex("606060")) > 10000, "Gray Lumina desktop missing"
                    shutil.copyfile(screenshot, work / f"windows-{mode}.ppm")
                    qmp.key("ctrl", "g")
                    qmp.key("q")
                    time.sleep(0.4)
                    qmp.run("screendump", filename=str(screenshot))
                    assert screenshot.read_bytes().count(bytes.fromhex("606060")) < 10000
                    serial.command(f"net-up && moon -dump http://10.0.2.2:{port}/ && "
                                   "printf '\\n%s-%s\\n' HTTP OK")
                    web = serial.wait(b"HTTP-OK")
                    assert "Moon integration fixture" in web and "/next" in web
                    assert "hidden test content" not in web
                    serial.command(f"printf '1\\nq\\n' | moon http://10.0.2.2:{port}/ && "
                                   "printf '\\n%s-%s\\n' FOLLOW OK")
                    assert "Moon followed the relative URL" in serial.wait(b"FOLLOW-OK")
                    serial.command(f"printf 'n\nG\nforms\nform 1\nSelene\n2\ny\ny\nback\nform 2\nlumina docs\ny\nq\n' | "
                                   f"moon http://10.0.2.2:{port}/forms; printf '\n%s-%s\n' FORMS DONE")
                    forms_output = serial.wait(b"FORMS-DONE")
                    assert "Row 20\r\n" in forms_output and "Row 60\r\n" in forms_output
                    assert "Register" in forms_output and "Form submission and session cookie accepted" in forms_output
                    assert "GET search accepted" in forms_output
                    serial.command(f"curl -fsS http://10.0.2.2:{port}/next -o /tmp/download && "
                                   "grep -q 'Moon followed' /tmp/download && cp /usr/bin/nfetch /tmp/demo && "
                                   "buildapp install /tmp/demo /tmp/apps && /tmp/apps/demo && "
                                   "printf '\n%s-%s\n' TOOLS OK")
                    assert "/tmp/apps/demo" in serial.wait(b"TOOLS-OK")
                    if https:
                        serial.command("moon -dump https://example.com && printf '\\n%s-%s\\n' HTTPS OK")
                        assert "Example Domain" in serial.wait(b"HTTPS-OK")
                        serial.command("curl -fsSL https://github.com/octocat/Hello-World/archive/refs/heads/master.tar.gz "
                                       "-o /tmp/example.tar.gz && tar -tzf /tmp/example.tar.gz && "
                                       "printf '\n%s-%s\n' GITHUB OK")
                        assert "Hello-World-master/README" in serial.wait(b"GITHUB-OK", 40)
                    print(f"{mode}: USB boot, nfetch, framebuffer WM, DHCP, Moon paging/forms, curl and buildapp passed", flush=True)
            finally:
                vm.terminate()
                vm.wait(timeout=10)


def main():
    parser = argparse.ArgumentParser(__doc__)
    parser.add_argument("--iso", type=Path)
    parser.add_argument("--https", action="store_true")
    parser.add_argument("--mode", choices=["bios", "uefi", "both"], default="both")
    options = parser.parse_args()
    project = Path(__file__).resolve().parents[1]
    iso = (options.iso or project / "dist" / "Lumina-Live-0.3.0-x86_64.iso").resolve()
    work = project / "work"
    server = HTTPServer(("127.0.0.1", 0), Fixture)
    worker = threading.Thread(target=server.serve_forever, daemon=True)
    worker.start()
    try:
        if options.mode in ("bios", "both"):
            test(None, iso, server.server_port, work, options.https)
        if options.mode in ("uefi", "both"):
            test("/usr/share/OVMF/OVMF_CODE_4M.fd", iso, server.server_port, work, options.https)
    finally:
        server.shutdown()
        server.server_close()


if __name__ == "__main__":
    main()
