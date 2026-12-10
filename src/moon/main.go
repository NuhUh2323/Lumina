package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

const maxPage = 4 << 20

type page struct {
	address *url.URL
	text    string
	links   []*url.URL
	forms   []form
	status  string
}

func webURL(u *url.URL) bool {
	return u != nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil
}

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || r == '\r' {
			return r
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
}

func address(input string, base *url.URL) (*url.URL, error) {
	if strings.HasPrefix(input, "//") && base == nil {
		input = "https:" + input
	} else if base == nil && !strings.Contains(input, "://") {
		input = "https://" + input
	}
	parsed, err := url.Parse(input)
	if err != nil {
		return nil, err
	}
	if base != nil {
		parsed = base.ResolveReference(parsed)
	}
	if !webURL(parsed) {
		return nil, errors.New("expected an HTTP or HTTPS address")
	}
	return parsed, nil
}

func attribute(attributes []html.Attribute, key string) string {
	for _, a := range attributes {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func renderHTML(r io.Reader, p *page) error {
	var output strings.Builder
	skip := ""
	base := p.address
	baseSeen := false
	known := make(map[string]int)
	tokenizer := html.NewTokenizer(r)
	for {
		switch tokenizer.Next() {
		case html.ErrorToken:
			if err := tokenizer.Err(); err != io.EOF {
				return err
			}
			p.text = output.String()
			return nil
		case html.TextToken:
			if skip == "" {
				output.WriteString(strings.Map(func(r rune) rune {
					if unicode.IsSpace(r) {
						return ' '
					}
					return r
				}, clean(string(tokenizer.Text()))))
			}
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			t := tokenizer.Token()
			if skip != "" {
				if t.Type == html.EndTagToken && t.Data == skip {
					skip = ""
				}
				continue
			}
			switch t.Data {
			case "script", "style", "template", "noscript", "svg":
				if t.Type == html.StartTagToken {
					skip = t.Data
				}
			case "p", "article", "div", "section", "main", "nav", "br", "hr", "tr", "ul", "ol",
				"h1", "h2", "h3", "h4", "h5", "h6", "pre", "title", "blockquote":
				output.WriteByte('\n')
			case "li":
				if t.Type == html.StartTagToken {
					output.WriteString("\n* ")
				}
			case "td", "th":
				output.WriteByte(' ')
			case "base":
				if t.Type != html.EndTagToken && !baseSeen {
					if href := attribute(t.Attr, "href"); href != "" {
						if u, err := address(href, p.address); err == nil {
							base = u
							baseSeen = true
						}
					}
				}
			case "a":
				if t.Type == html.EndTagToken {
					continue
				}
				href := strings.TrimSpace(attribute(t.Attr, "href"))
				if href == "" || strings.HasPrefix(href, "#") {
					continue
				}
				u, err := address(href, base)
				if err != nil {
					continue
				}
				key := u.String()
				id := known[key]
				if id == 0 && len(p.links) < 999 {
					p.links = append(p.links, u)
					id = len(p.links)
					known[key] = id
				}
				if id != 0 {
					fmt.Fprintf(&output, " [%d] ", id)
				}
			case "img":
				if alt := clean(attribute(t.Attr, "alt")); alt != "" {
					fmt.Fprintf(&output, " [%s] ", alt)
				}
			}
		}
	}
}

func visit(client *http.Client, req *http.Request) (*page, error) {
	req.Header.Set("User-Agent", "Moon/0.2 (Lumina text browser)")
	req.Header.Set("Accept", "text/html, text/plain;q=0.9")
	res, err := client.Do(req)
	if err != nil {
		var dns *net.DNSError
		if errors.As(err, &dns) {
			return nil, fmt.Errorf("%w (on Lumina, check net-up and /etc/resolv.conf)", err)
		}
		return nil, err
	}
	defer res.Body.Close()
	contentType := res.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "text/html"
	}
	kind, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return nil, err
	}
	if kind != "text/html" && kind != "application/xhtml+xml" && kind != "text/plain" {
		return nil, fmt.Errorf("unsupported content type %q", kind)
	}
	raw := &io.LimitedReader{R: res.Body, N: maxPage + 1}
	reader, err := charset.NewReader(raw, contentType)
	if err != nil {
		return nil, err
	}
	decoded := &io.LimitedReader{R: reader, N: maxPage + 1}
	data, err := io.ReadAll(decoded)
	if err != nil {
		return nil, err
	}
	if raw.N == 0 || decoded.N == 0 {
		return nil, errors.New("page exceeds 4 MiB")
	}
	p := &page{address: res.Request.URL}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		p.status = "HTTP " + res.Status
	}
	if kind == "text/plain" {
		p.text = clean(string(data))
		return p, nil
	}
	if err := renderHTML(bytes.NewReader(data), p); err != nil {
		return nil, err
	}
	p.forms, err = extractForms(data, p.address)
	if err != nil {
		return nil, err
	}
	return p, nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "moon:", err)
		os.Exit(1)
	}
}
