package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/term"
)

type option struct {
	value, label string
	selected     bool
}

type field struct {
	name, label, kind, value              string
	checked, required, readOnly, multiple bool
	options                               []option
}

type form struct {
	action                     *url.URL
	method, title, unsupported string
	fields                     []field
}

func hasAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Key == key {
			return true
		}
	}
	return false
}

func nodeText(n *html.Node) string {
	var text strings.Builder
	for item := range n.Descendants() {
		if item.Type == html.TextNode {
			text.WriteString(item.Data)
		}
	}
	return text.String()
}

func sameOrigin(left, right *url.URL) bool {
	port := func(u *url.URL) string {
		if u.Port() != "" {
			return u.Port()
		}
		if u.Scheme == "https" {
			return "443"
		}
		return "80"
	}
	return left.Scheme == right.Scheme && strings.EqualFold(left.Hostname(), right.Hostname()) &&
		port(left) == port(right)
}

func disabled(n, parent *html.Node) bool {
	for ; n != nil && n != parent; n = n.Parent {
		if hasAttr(n, "disabled") {
			return true
		}
	}
	return false
}

func fieldFor(n *html.Node, labels map[string]string) *field {
	name := attribute(n.Attr, "name")
	kind := n.Data
	if kind == "input" || kind == "button" {
		kind = strings.ToLower(attribute(n.Attr, "type"))
		if kind == "" {
			kind = "text"
			if n.Data == "button" {
				kind = "submit"
			}
		}
	}
	if name == "" && kind != "submit" {
		return nil
	}

	f := &field{name: name, kind: kind, value: attribute(n.Attr, "value"),
		required: hasAttr(n, "required"), readOnly: hasAttr(n, "readonly"), checked: hasAttr(n, "checked")}
	f.label = attribute(n.Attr, "aria-label")
	if f.label == "" {
		f.label = labels[attribute(n.Attr, "id")]
	}
	for parent := n.Parent; f.label == "" && parent != nil && parent.Data != "form"; parent = parent.Parent {
		if parent.Data == "label" {
			f.label = nodeText(parent)
		}
	}
	if f.label == "" {
		f.label = attribute(n.Attr, "placeholder")
	}
	if f.label == "" {
		f.label = name
	}
	f.label = strings.Join(strings.Fields(clean(f.label)), " ")

	switch kind {
	case "textarea":
		f.value = nodeText(n)
	case "select":
		f.multiple = hasAttr(n, "multiple")
		for child := range n.Descendants() {
			if child.Type != html.ElementNode || child.Data != "option" || disabled(child, n) {
				continue
			}
			label := strings.Join(strings.Fields(nodeText(child)), " ")
			value := attribute(child.Attr, "value")
			if !hasAttr(child, "value") {
				value = label
			}
			f.options = append(f.options, option{value, label, hasAttr(child, "selected")})
		}
	case "checkbox", "radio":
		if !hasAttr(n, "value") {
			f.value = "on"
		}
	case "password":
		f.value = ""
	case "submit":
		if n.Data == "button" {
			f.label = strings.Join(strings.Fields(clean(nodeText(n))), " ")
		}
		if f.label == "" {
			f.label = clean(f.value)
		}
	case "text", "hidden", "email", "search", "url", "tel", "number", "date",
		"time", "datetime-local", "month", "week", "color", "range", "file":
	case "button", "reset", "image":
		return nil
	default:
		f.kind = "text"
	}
	return f
}

func extractForms(data []byte, pageURL *url.URL) ([]form, error) {
	if !bytes.Contains(bytes.ToLower(data), []byte("<form")) {
		return nil, nil
	}
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	base := pageURL
	labels := map[string]string{}
	var nodes []*html.Node
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		switch n.Data {
		case "base":
			if base == pageURL {
				if href := attribute(n.Attr, "href"); href != "" {
					if u, err := address(href, pageURL); err == nil {
						base = u
					}
				}
			}
		case "label":
			if id := attribute(n.Attr, "for"); id != "" {
				labels[id] = nodeText(n)
			}
		case "form":
			if len(nodes) < 64 {
				nodes = append(nodes, n)
			}
		}
	}
	forms := make([]form, 0, len(nodes))
	for _, n := range nodes {
		f := form{action: pageURL, title: strings.Join(strings.Fields(clean(attribute(n.Attr, "aria-label"))), " ")}
		if action := strings.TrimSpace(attribute(n.Attr, "action")); action != "" {
			f.action, err = address(action, base)
			if err != nil {
				f.unsupported = "invalid form address"
			}
		}
		f.method = strings.ToUpper(attribute(n.Attr, "method"))
		if f.method != http.MethodPost {
			f.method = http.MethodGet
		}
		if enc := strings.ToLower(attribute(n.Attr, "enctype")); f.method == http.MethodPost &&
			enc != "" && enc != "application/x-www-form-urlencoded" {
			f.unsupported = "this form requires an unsupported encoding"
		}

		radios := make(map[string]int)
		haveSubmit := false
		for child := range n.Descendants() {
			if child.Type != html.ElementNode || disabled(child, n) || hasAttr(child, "form") {
				continue
			}
			switch child.Data {
			case "input", "select", "textarea", "button":
			default:
				continue
			}
			item := fieldFor(child, labels)
			if item == nil {
				continue
			}
			switch item.kind {
			case "submit":
				if haveSubmit {
					continue
				}
				haveSubmit = true
				if f.title == "" {
					f.title = item.label
				}
				if action := strings.TrimSpace(attribute(child.Attr, "formaction")); action != "" {
					f.action, err = address(action, base)
					if err != nil {
						f.unsupported = "invalid submit address"
					}
				}
				if method := strings.ToUpper(attribute(child.Attr, "formmethod")); method == "GET" || method == "POST" {
					f.method = method
				}
				if encoding := strings.ToLower(attribute(child.Attr, "formenctype")); encoding != "" &&
					encoding != "application/x-www-form-urlencoded" && f.method == http.MethodPost {
					f.unsupported = "this button requires an unsupported encoding"
				}
			case "file":
				if item.required {
					f.unsupported = "this form requires a file upload"
				}
				continue
			case "radio":
				if index, ok := radios[item.name]; ok {
					group := &f.fields[index]
					group.options = append(group.options, option{item.value, item.label, item.checked})
					group.required = group.required || item.required
					continue
				}
				radios[item.name] = len(f.fields)
				item.options = []option{{item.value, item.label, item.checked}}
				item.label = item.name
			}
			f.fields = append(f.fields, *item)
		}
		forms = append(forms, f)
	}
	return forms, nil
}

func readAnswer(reader *bufio.Reader) (string, error) {
	line, err := reader.ReadString('\n')
	if line != "" {
		return strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r"), nil
	}
	return "", err
}

func (f field) askChoice(reader *bufio.Reader) ([]string, error) {
	if len(f.options) == 0 {
		return nil, nil
	}
	var defaults []int
	for index, option := range f.options {
		fmt.Printf("  %d. %s\n", index+1, clean(option.label))
		if option.selected {
			if !f.multiple {
				defaults = defaults[:0]
			}
			defaults = append(defaults, index+1)
		}
	}
	if len(defaults) == 0 && f.kind == "select" && !f.multiple {
		defaults = []int{1}
	}
	for {
		fmt.Printf("%s (number", f.label)
		if f.multiple {
			fmt.Print("s separated by commas")
		}
		if len(defaults) != 0 {
			fmt.Printf(", Enter for %v", defaults)
		}
		if !f.required {
			fmt.Print(", 0 to skip")
		}
		fmt.Print("): ")
		answer, err := readAnswer(reader)
		if err != nil {
			return nil, err
		}
		answer = strings.TrimSpace(answer)
		if answer == "" && len(defaults) != 0 {
			var values []string
			for _, number := range defaults {
				values = append(values, f.options[number-1].value)
			}
			return values, nil
		}
		if !f.required && (answer == "0" || answer == "") {
			return nil, nil
		}
		var values []string
		valid := true
		parts := strings.Split(answer, ",")
		if len(parts) > 1 && !f.multiple {
			valid = false
		}
		used := make(map[int]bool)
		for _, part := range parts {
			index, err := strconv.Atoi(strings.TrimSpace(part))
			if err != nil || index < 1 || index > len(f.options) {
				valid = false
				break
			}
			if !used[index] {
				values = append(values, f.options[index-1].value)
				used[index] = true
			}
		}
		if valid {
			return values, nil
		}
	}
}

func (f field) ask(reader *bufio.Reader) ([]string, error) {
	if f.kind == "hidden" || f.kind == "submit" || f.readOnly {
		return []string{f.value}, nil
	}
	if f.kind == "select" || f.kind == "radio" {
		return f.askChoice(reader)
	}
	for {
		fmt.Print(f.label)
		switch f.kind {
		case "password":
			if !term.IsTerminal(int(os.Stdin.Fd())) {
				return nil, errors.New("password entry requires a terminal")
			}
			fmt.Print(": ")
			secret, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Println()
			if err != nil {
				return nil, err
			}
			if len(secret) != 0 || !f.required {
				return []string{string(secret)}, nil
			}
		case "checkbox":
			if f.checked {
				fmt.Print(" [Y/n]: ")
			} else {
				fmt.Print(" [y/N]: ")
			}
			answer, err := readAnswer(reader)
			if err != nil {
				return nil, err
			}
			switch strings.ToLower(strings.TrimSpace(answer)) {
			case "y", "yes":
				return []string{f.value}, nil
			case "":
				if f.checked {
					return []string{f.value}, nil
				}
				if !f.required {
					return nil, nil
				}
			case "n", "no":
				if !f.required {
					return nil, nil
				}
			}
		default:
			if f.required {
				fmt.Print(" *")
			}
			if f.value != "" {
				fmt.Printf(" [%s]", strings.Join(strings.Fields(clean(f.value)), " "))
			}
			fmt.Print(": ")
			answer, err := readAnswer(reader)
			if err != nil {
				return nil, err
			}
			if answer == "" {
				answer = f.value
			} else if answer == "\"\"" {
				answer = ""
			}
			if answer != "" || !f.required {
				return []string{answer}, nil
			}
		}
	}
}

func (f form) request(reader *bufio.Reader, source *url.URL) (*http.Request, error) {
	if f.unsupported != "" {
		return nil, errors.New(f.unsupported)
	}
	if !webURL(f.action) {
		return nil, errors.New("form has no valid destination")
	}
	for _, field := range f.fields {
		if field.kind == "password" && (f.method != http.MethodPost || source.Scheme != "https" ||
			!sameOrigin(f.action, source)) {
			return nil, errors.New("password forms require a same-origin HTTPS POST")
		}
	}
	fmt.Printf("%s %s\n", f.method, clean(f.action.String()))
	values := make(url.Values)
	for _, field := range f.fields {
		if field.name == "" {
			continue
		}
		entries, err := field.ask(reader)
		if err != nil {
			return nil, err
		}
		for _, value := range entries {
			values.Add(field.name, value)
		}
	}
	fmt.Print("Send form? [y/N]: ")
	confirmed, err := readAnswer(reader)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(strings.TrimSpace(confirmed), "y") {
		return nil, nil
	}
	target := *f.action
	target.Fragment = ""
	if f.method == http.MethodGet {
		target.RawQuery = values.Encode()
		return http.NewRequest(http.MethodGet, target.String(), nil)
	}
	req, err := http.NewRequest(http.MethodPost, target.String(), strings.NewReader(values.Encode()))
	if err == nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	return req, err
}
