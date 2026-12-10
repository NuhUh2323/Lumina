package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/net/publicsuffix"
	"golang.org/x/term"
	"golang.org/x/text/width"
)

type view struct {
	page *page
	top  int
}

func wrap(text string, columns int) []string {
	var lines []string
	var line strings.Builder
	span := 0
	flush := func() {
		lines = append(lines, line.String())
		line.Reset()
		span = 0
	}
	runeWidth := func(r rune) int {
		if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) {
			return 0
		}
		switch width.LookupRune(r).Kind() {
		case width.EastAsianWide, width.EastAsianFullwidth:
			return 2
		}
		return 1
	}
	for _, paragraph := range strings.Split(text, "\n") {
		for _, word := range strings.Fields(paragraph) {
			size := 0
			for _, r := range word {
				size += runeWidth(r)
			}
			if span > 0 && span+size+1 > columns {
				flush()
			}
			if span > 0 {
				line.WriteByte(' ')
				span++
			}
			for _, r := range word {
				count := runeWidth(r)
				if span+count > columns {
					flush()
				}
				line.WriteRune(r)
				span += count
			}
		}
		if line.Len() > 0 {
			flush()
		}
	}
	if len(lines) == 0 {
		lines = []string{""}
	}
	return lines
}

func viewport() (int, int) {
	columns, rows, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || columns == 0 || rows == 0 {
		return 76, 19
	}
	return max(20, columns-1), max(1, rows-6)
}

func (p *page) heading() {
	fmt.Printf("\n%s\n", clean(p.address.String()))
	if p.status != "" {
		fmt.Println(p.status)
	}
	fmt.Println()
}

func (v *view) show() {
	columns, rows := viewport()
	lines := wrap(v.page.text, columns)
	v.top = min(max(v.top, 0), max(0, len(lines)-rows))
	end := min(len(lines), v.top+rows)
	v.page.heading()
	fmt.Println(strings.Join(lines[v.top:end], "\n"))
	fmt.Printf("\nLines %d-%d of %d", v.top+1, end, len(lines))
	if len(v.page.forms) > 0 {
		fmt.Printf(" | %d form(s)", len(v.page.forms))
	}
	fmt.Println()
}

func (p *page) showLinks() {
	for i, u := range p.links {
		fmt.Printf("%3d  %s\n", i+1, clean(u.String()))
	}
}

func (p *page) showForms() {
	for i, f := range p.forms {
		target := f.unsupported
		if target == "" {
			target = f.method + " " + clean(f.action.String())
		}
		fmt.Printf("%3d  %s  %s\n", i+1, f.title, target)
	}
	if len(p.forms) == 0 {
		fmt.Println("This page has no HTML forms")
	}
}

const commands = "n/p next/previous page, j/k one line, g/G start/end, NUMBER link,\n" +
	"links, open URL, back, show, forms, form NUMBER, q quit"

func run() error {
	dump := flag.Bool("dump", false, "print the page and its links, then exit")
	flag.Parse()
	if flag.NArg() != 1 {
		return errors.New("usage: moon [-dump] URL")
	}
	u, err := address(flag.Arg(0), nil)
	if err != nil {
		return err
	}
	jar, err := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 20 * time.Second, Jar: jar, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 || !webURL(req.URL) {
			return errors.New("redirect refused")
		}
		first := via[0]
		if first.Method == http.MethodPost &&
			(req.Method == http.MethodPost && !sameOrigin(req.URL, first.URL) ||
				first.URL.Scheme == "https" && req.URL.Scheme != "https") {
			return errors.New("unsafe redirect after form submission")
		}
		return nil
	}}
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	first, err := visit(client, req)
	if err != nil {
		return err
	}
	if *dump {
		columns, _ := viewport()
		first.heading()
		fmt.Println(strings.Join(wrap(first.text, columns), "\n"))
		first.showLinks()
		return nil
	}

	current := view{page: first}
	var history []view
	reader := bufio.NewReader(os.Stdin)
	current.show()
	for {
		fmt.Print("\nmoon (? for commands)> ")
		answer, err := readAnswer(reader)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		command := strings.TrimSpace(answer)
		_, rows := viewport()
		switch command {
		case "quit", "q":
			return nil
		case "?", "help":
			fmt.Println(commands)
			continue
		case "links":
			current.page.showLinks()
			continue
		case "forms":
			current.page.showForms()
			continue
		case "", "n", "next", "\x1b[6~":
			current.top += rows
		case "p", "prev", "\x1b[5~":
			current.top -= rows
		case "j", "\x1b[B":
			current.top++
		case "k", "\x1b[A":
			current.top--
		case "g", "home":
			current.top = 0
		case "G", "end":
			current.top = int(^uint(0) >> 1)
		case "show":
		case "back":
			if len(history) > 0 {
				current = history[len(history)-1]
				history = history[:len(history)-1]
			}
		default:
			req, err := browserRequest(current.page, command, reader)
			if err == nil && req == nil {
				continue
			}
			var next *page
			if err == nil {
				next, err = visit(client, req)
			}
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				continue
			}
			if len(history) == 8 {
				history = history[1:]
			}
			history = append(history, current)
			current = view{page: next}
		}
		current.show()
	}
}

func browserRequest(p *page, command string, reader *bufio.Reader) (*http.Request, error) {
	if number, ok := strings.CutPrefix(command, "form "); ok {
		id, err := strconv.Atoi(strings.TrimSpace(number))
		if err != nil || id < 1 || id > len(p.forms) {
			return nil, errors.New("unknown form number")
		}
		return p.forms[id-1].request(reader, p.address)
	}
	if input, ok := strings.CutPrefix(command, "open "); ok {
		u, err := address(strings.TrimSpace(input), nil)
		if err != nil {
			return nil, err
		}
		return http.NewRequest(http.MethodGet, u.String(), nil)
	}
	id, err := strconv.Atoi(command)
	if err != nil || id < 1 || id > len(p.links) {
		return nil, errors.New("unknown command or link")
	}
	return http.NewRequest(http.MethodGet, p.links[id-1].String(), nil)
}
