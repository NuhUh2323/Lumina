package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

const release = "Lumina 0.3.0"
const blue = "\x1b[44;97m"
const light = "\x1b[47;30m"
const cyan = "\x1b[46;30m"

type screen struct {
	input         *bufio.Reader
	columns, rows int
}

func clean(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) && !unicode.Is(unicode.Cf, r) {
			return r
		}
		return ' '
	}, text)
}

func fit(line string, width int) string {
	runes := []rune(line)
	if len(runes) > width {
		return string(runes[:width])
	}
	return line + strings.Repeat(" ", width-len(runes))
}

func (s *screen) page(title, footer string, lines []string, selected int) {
	var out strings.Builder
	width := min(78, s.columns-4)
	height := min(max(14, len(lines)+4), s.rows-2)
	top := (s.rows-height)/2 + 1
	left := (s.columns-width)/2 + 1
	out.WriteString(blue + "\x1b[2J\x1b[H\x1b[?25l")
	draw := func(row int, style, text string) {
		fmt.Fprintf(&out, "\x1b[%d;%dH%s%s", top+row, left, style, fit(text, width))
	}
	draw(0, light, " "+release+" Setup   /   "+title)
	for row := 1; row < height-1; row++ {
		index := row - 2
		text := ""
		style := blue
		if index >= 0 && index < len(lines) {
			text = lines[index]
			if index == selected {
				style = cyan
			}
		}
		middle := fit(" "+text, width-2)
		fmt.Fprintf(&out, "\x1b[%d;%dH%s|", top+row, left, blue)
		fmt.Fprintf(&out, "%s%s%s|", style, middle, blue)
	}
	draw(height-1, light, " "+footer)
	fmt.Print(out.String(), blue)
}

func (s *screen) key() (byte, error) {
	ch, err := s.input.ReadByte()
	if err != nil || ch != 27 {
		return ch, err
	}
	if s.input.Buffered() == 0 {
		fds := []unix.PollFd{{Fd: int32(os.Stdin.Fd()), Events: unix.POLLIN}}
		if n, err := unix.Poll(fds, 50); err != nil || n == 0 {
			return 27, err
		}
	}
	next, err := s.input.ReadByte()
	if err != nil || next != '[' {
		return 27, err
	}
	direction, err := s.input.ReadByte()
	switch direction {
	case 'A':
		return 'k', err
	case 'B':
		return 'j', err
	}
	return 27, err
}

func (s *screen) choose(disks []disk) (disk, error) {
	selected := 0
	visible := s.rows - 12
	for {
		start := max(0, selected-visible+1)
		end := min(len(disks), start+visible)
		lines := []string{"Choose the entire drive for Lumina.", "Only idle internal drives are listed.", ""}
		for _, d := range disks[start:end] {
			model := clean(d.model)
			if model == "" {
				model = "Drive"
			}
			lines = append(lines, fmt.Sprintf("%-15s %7.1f GiB   %s", d.path, float64(d.size)/(1<<30), model))
		}
		serial := clean(disks[selected].serial)
		if serial != "" {
			lines = append(lines, "", "Serial: "+serial)
		}
		s.page("Destination", "Up/Down: select   Enter: continue   B: back", lines, selected-start+3)
		key, err := s.key()
		if err != nil {
			return disk{}, err
		}
		switch key {
		case 'j':
			if selected < len(disks)-1 {
				selected++
			}
		case 'k':
			if selected > 0 {
				selected--
			}
		case '\n', '\r':
			return disks[selected], nil
		case 'b', 'B', 'q', 'Q', 27, 3:
			return disk{}, nil
		}
	}
}

func (s *screen) confirm(d disk) (bool, error) {
	phrase := "erase " + d.path
	var input strings.Builder
	for {
		lines := []string{
			fmt.Sprintf("Target: %s  (%.1f GiB)", d.path, float64(d.size)/(1<<30)),
			"This replaces the entire partition table.",
			"Existing files on the selected drive will be lost.",
			"", "Lumina will create a boot partition and a persistent ext4 root.",
			"This release uses the first 1 GiB. The rest stays unallocated.",
			"", "To start writing, type: " + phrase, "", "> " + input.String(),
		}
		s.page("Confirm write", "Enter: confirm   Esc: back", lines, -1)
		key, err := s.key()
		if err != nil {
			return false, err
		}
		switch key {
		case 27, 3:
			return false, nil
		case '\r', '\n':
			if input.String() == phrase {
				return true, nil
			}
			input.Reset()
		case 8, 127:
			value := input.String()
			input.Reset()
			if len(value) != 0 {
				input.WriteString(value[:len(value)-1])
			}
		default:
			if key >= 32 && key <= 126 && input.Len() < 45 {
				input.WriteByte(key)
			}
		}
	}
}

func (s *screen) notice(title string, lines ...string) error {
	s.page(title, "Enter: continue", lines, -1)
	for {
		key, err := s.key()
		if err != nil {
			return err
		}
		if key == '\r' || key == '\n' || key == 27 || key == 3 {
			return nil
		}
	}
}

func (s *screen) run() error {
	for {
		s.page("Welcome", "Enter: select disk   Q: exit", []string{
			"Install Lumina on an internal drive.", "",
			"The installer runs offline. An installation replaces the",
			"partition table on the selected drive after confirmation.", "",
			"Press Enter to see the available drives.",
		}, -1)
		key, err := s.key()
		if err != nil {
			return err
		}
		if key == 'q' || key == 'Q' || key == 27 || key == 3 {
			return nil
		}
		if key != '\n' && key != '\r' {
			continue
		}

		disks, err := availableDisks()
		if err != nil {
			return err
		}
		if len(disks) == 0 {
			if err := s.notice("No available drive", "Connect an idle internal drive of at least 1 GiB.",
				"SATA, NVMe and VirtIO are supported with 512-byte logical sectors."); err != nil {
				return err
			}
			continue
		}
		selected, err := s.choose(disks)
		if err != nil {
			return err
		}
		if selected.path == "" {
			continue
		}
		confirmed, err := s.confirm(selected)
		if err != nil {
			return err
		}
		if !confirmed {
			continue
		}

		s.page("Preparing", "Verifying the installation image", []string{selected.path}, -1)
		if err := install(selected, func(percent int) {
			bar := strings.Repeat("#", percent/5) + strings.Repeat("-", 20-percent/5)
			s.page("Installing", "Keep power connected", []string{
				"Writing Lumina to " + selected.path, "", "[" + bar + "] " + strconv.Itoa(percent) + "%",
			}, -1)
		}); err != nil {
			return s.notice("Installation stopped", clean(err.Error()), "The disk may contain an incomplete installation.")
		}
		return s.notice("Installation complete", "Lumina was installed on "+selected.path+".",
			"Exit to the live console and run reboot.",
			"Remove the installation media and boot the installed drive.")
	}
}

func start() error {
	input, output := int(os.Stdin.Fd()), int(os.Stdout.Fd())
	if os.Geteuid() != 0 {
		return fmt.Errorf("run lumina-install from Lumina Live as root")
	}
	if !term.IsTerminal(input) || !term.IsTerminal(output) {
		return fmt.Errorf("an interactive terminal is required")
	}
	columns, rows, err := term.GetSize(output)
	if err != nil || columns == 0 || rows == 0 {
		columns, rows = 80, 25
	}
	if columns < 60 || rows < 20 {
		return fmt.Errorf("the terminal must have at least 60 columns and 20 rows")
	}
	original, err := term.MakeRaw(input)
	if err != nil {
		return err
	}
	defer func() {
		fmt.Print("\x1b[0m\x1b[?25h\x1b[?1049l")
		term.Restore(input, original)
	}()
	fmt.Print("\x1b[?1049h")
	return (&screen{input: bufio.NewReader(os.Stdin), columns: columns, rows: rows}).run()
}

func main() {
	if err := start(); err != nil && err != io.EOF {
		fmt.Fprintln(os.Stderr, "lumina-install:", err)
		os.Exit(1)
	}
}
