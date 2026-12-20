package tmepage

import (
	"io"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

var generated = regexp.MustCompile(`^You can (contact|view and join) @[A-Za-z0-9_]+ right away\.$`)

func parse(r io.Reader) (Page, bool, error) {
	doc, err := html.Parse(r)
	if err != nil {
		return Page{}, false, err
	}
	var page Page
	var og, button string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch {
			case n.Data == "meta" && attr(n, "property") == "og:description":
				og = attr(n, "content")
			case n.Data == "div" && hasClass(n, "tgme_page_title"):
				page.Title = text(n)
			case n.Data == "div" && hasClass(n, "tgme_page_description"):
				page.Description = text(n)
			case n.Data == "div" && hasClass(n, "tgme_page_extra"):
				page.Extra = text(n)
			case n.Data == "a" && hasClass(n, "tgme_action_button_new"):
				button = text(n)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if page.Title == "" {
		return Page{}, false, nil
	}
	if page.Description == "" {
		page.Description = strings.TrimSpace(strings.ReplaceAll(og, "\t", "\n"))
	}
	if generated.MatchString(page.Description) {
		page.Description = ""
	}
	switch {
	case button == "Start Bot":
		page.Kind = "bot"
	case button == "Send Message":
		page.Kind = "user"
	case strings.Contains(page.Extra, "subscriber") || button == "Join Channel":
		page.Kind = "channel"
	case strings.Contains(page.Extra, "member") || button == "Join Group":
		page.Kind = "group"
	}
	if page.Kind != "group" && page.Kind != "channel" {
		page.Extra = ""
	}
	page.Title, page.Description, page.Extra = clip(page.Title, 256), clip(page.Description, 2048), clip(page.Extra, 128)
	return page, true, nil
}

func hasClass(n *html.Node, class string) bool {
	for _, a := range n.Attr {
		if a.Key == "class" {
			for _, c := range strings.Fields(a.Val) {
				if c == class {
					return true
				}
			}
		}
	}
	return false
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func text(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch {
		case n.Type == html.TextNode:
			b.WriteString(n.Data)
		case n.Type == html.ElementNode && n.Data == "br":
			b.WriteString("\n")
		case n.Type == html.ElementNode && n.Data == "i":
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	lines := strings.Split(b.String(), "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func clip(s string, limit int) string {
	if r := []rune(s); len(r) > limit {
		return string(r[:limit])
	}
	return s
}
