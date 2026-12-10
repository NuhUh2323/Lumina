package main

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

const imageSize = 1 << 30
const imagePath = "/usr/share/lumina-install/disk.img.gz"

var deviceName = regexp.MustCompile(`^(sd[a-z]+|vd[a-z]+|nvme[0-9]+n[0-9]+)$`)

type disk struct {
	name, path, sysPath, model, serial string
	size, rdev                         uint64
}

func sysValue(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func inspectDisk(name string) (disk, error) {
	d := disk{name: name, path: filepath.Join("/dev", name)}
	if !deviceName.MatchString(name) {
		return d, errors.New("unsupported drive type")
	}
	sysPath, err := filepath.EvalSymlinks(filepath.Join("/sys/class/block", name))
	if err != nil {
		return d, err
	}
	d.sysPath = sysPath
	if strings.Contains(sysPath, "/usb") || sysValue(filepath.Join(sysPath, "partition")) != "" ||
		sysValue(filepath.Join(sysPath, "ro")) != "0" ||
		sysValue(filepath.Join(sysPath, "queue/logical_block_size")) != "512" {
		return d, errors.New("drive must be internal, writable and use 512-byte logical sectors")
	}
	sectors, err := strconv.ParseUint(sysValue(filepath.Join(sysPath, "size")), 10, 64)
	if err != nil || sectors < imageSize/512 || sectors > 1<<43 {
		return d, errors.New("unsupported drive capacity")
	}
	d.size = sectors * 512
	d.model = sysValue(filepath.Join(sysPath, "device/model"))
	d.serial = sysValue(filepath.Join(sysPath, "device/serial"))
	if d.serial == "" {
		d.serial = sysValue(filepath.Join(sysPath, "serial"))
	}

	var info unix.Stat_t
	if err := unix.Lstat(d.path, &info); err != nil {
		return d, err
	}
	if info.Mode&unix.S_IFMT != unix.S_IFBLK {
		return d, errors.New("not a block device")
	}
	d.rdev = info.Rdev

	file, err := os.OpenFile(d.path, os.O_RDONLY|unix.O_EXCL|unix.O_NOFOLLOW, 0)
	if err != nil {
		return d, err
	}
	defer file.Close()
	if err := d.checkFile(file); err != nil {
		return d, err
	}
	return d, nil
}

func (d disk) checkFile(file *os.File) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Mode&unix.S_IFMT != unix.S_IFBLK || stat.Rdev != d.rdev {
		return errors.New("selected device changed")
	}
	var signature [5]byte
	if _, err := file.ReadAt(signature[:], 16*2048+1); err != nil {
		return err
	}
	if string(signature[:]) == "CD001" {
		return errors.New("drive contains the live ISO")
	}
	return nil
}

func availableDisks() ([]disk, error) {
	entries, err := os.ReadDir("/sys/class/block")
	if err != nil {
		return nil, err
	}
	var devices []disk
	for _, entry := range entries {
		if d, err := inspectDisk(entry.Name()); err == nil {
			devices = append(devices, d)
		}
	}
	return devices, nil
}

func verifiedPayload() ([]byte, error) {
	manifest, err := os.ReadFile(imagePath + ".sha256")
	if err != nil {
		return nil, err
	}
	expected, err := hex.DecodeString(strings.TrimSpace(string(manifest)))
	if err != nil || len(expected) != sha256.Size {
		return nil, errors.New("invalid image checksum")
	}
	payload, err := os.ReadFile(imagePath)
	if err != nil {
		return nil, err
	}
	actual := sha256.Sum256(payload)
	if !bytes.Equal(expected, actual[:]) {
		return nil, errors.New("installation image checksum mismatch")
	}
	return payload, nil
}

type imageWriter struct {
	file        *os.File
	written     int64
	lastPercent int
	progress    func(int)
}

func (w *imageWriter) Write(data []byte) (int, error) {
	n, err := w.file.Write(data)
	w.written += int64(n)
	percent := int(w.written * 100 / imageSize)
	if percent >= w.lastPercent+4 && percent < 100 {
		w.lastPercent = percent
		w.progress(percent)
	}
	return n, err
}

func install(d disk, progress func(int)) error {
	payload, err := verifiedPayload()
	if err != nil {
		return err
	}
	reader, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		return err
	}
	defer reader.Close()

	sector := make([]byte, 512)
	if _, err := io.ReadFull(reader, sector); err != nil {
		return err
	}
	if sector[510] != 0x55 || sector[511] != 0xaa {
		return errors.New("image is missing its boot signature")
	}
	if _, err := rand.Read(sector[440:444]); err != nil {
		return err
	}
	sector[440] |= 1 // Keep the new MBR disk identifier nonzero.

	current, err := inspectDisk(d.name)
	if err != nil {
		return err
	}
	if current != d {
		return errors.New("selected device changed before installation")
	}
	target, err := os.OpenFile(d.path, os.O_RDWR|unix.O_EXCL|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer target.Close()
	if err := d.checkFile(target); err != nil {
		return err
	}

	progress(0)
	// Remove a previous backup GPT or RAID signature outside the new partition layout.
	if d.size > imageSize {
		length := min(d.size-imageSize, 1<<20)
		if _, err := target.WriteAt(make([]byte, int(length)), int64(d.size-length)); err != nil {
			return err
		}
	}
	writer := &imageWriter{file: target, progress: progress}
	if _, err := writer.Write(sector); err != nil {
		return err
	}
	written, err := io.CopyN(writer, reader, imageSize-int64(len(sector)))
	if err != nil {
		return fmt.Errorf("disk write stopped after %d bytes: %w", written+int64(len(sector)), err)
	}
	var extra [1]byte
	if _, err := reader.Read(extra[:]); err != io.EOF {
		return errors.New("invalid length or trailer in installation image")
	}
	progress(99)
	if err := target.Sync(); err != nil {
		return err
	}
	if err := target.Close(); err != nil {
		return err
	}
	return nil
}
