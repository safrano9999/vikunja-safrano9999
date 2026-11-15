// Vikunja is a to-do list application to facilitate your life.
// Copyright 2018-present Vikunja and contributors. All rights reserved.
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package mcp

import (
	"bytes"
	"fmt"
	"net/mail"
	"regexp"
	"strings"

	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/parser"
	renderer "github.com/yuin/goldmark/v2/renderer/html"
	"golang.org/x/net/html"
)

var watchEmailPattern = regexp.MustCompile(`[a-zA-Z0-9.!#$%&'*+/=?^_{}|~-]+@[a-zA-Z0-9](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?)+`)

func watchChecklist(description string, includeChecked bool) ([]watchItem, error) {
	// Preserve raw HTML for extraction only. This output is never rendered or saved,
	// and fenced code remains escaped; both stored TipTap HTML and GFM lists work.
	p := parser.New(parser.WithExtensions(extension.GFMParser))
	r := renderer.New(renderer.WithUnsafe(), renderer.WithExtensions(extension.GFMHTMLRenderer))
	source := []byte(description)
	var rendered bytes.Buffer
	if err := r.Render(&rendered, source, p.Parse(source)); err != nil {
		return nil, fmt.Errorf("render checklist for extraction: %w", err)
	}
	doc, err := html.Parse(&rendered)
	if err != nil {
		return nil, fmt.Errorf("parse checklist HTML: %w", err)
	}
	items := []watchItem{}
	index := 0
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if watchInert(n) {
			return
		}
		root, checked, ok := watchCheckbox(n)
		if ok {
			text := watchCheckboxText(root)
			if strings.Contains(text, "🦙") && (includeChecked || !checked) {
				items = append(items, watchItem{
					Index:   index,
					Text:    text,
					Checked: checked,
					Emails:  watchEmails(text),
				})
			}
			index++
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(doc)
	return items, nil
}

func watchAttr(n *html.Node, name string) (string, bool) {
	for _, attr := range n.Attr {
		if attr.Key == name {
			return attr.Val, true
		}
	}
	return "", false
}

func watchTaskItem(n *html.Node) bool {
	kind, _ := watchAttr(n, "data-type")
	return n.Type == html.ElementNode && n.Data == "li" && strings.EqualFold(kind, "taskItem")
}

func watchCheckbox(n *html.Node) (root *html.Node, checked, ok bool) {
	if watchTaskItem(n) {
		value, _ := watchAttr(n, "data-checked")
		return n, strings.EqualFold(value, "true"), true
	}
	kind, _ := watchAttr(n, "type")
	if n.Type != html.ElementNode || n.Data != "input" || !strings.EqualFold(kind, "checkbox") {
		return nil, false, false
	}
	_, checked = watchAttr(n, "checked")
	for parent := n.Parent; parent != nil; parent = parent.Parent {
		if parent.Data == "li" {
			// TipTap can contain a rendered input as well as data-checked.
			return parent, checked, !watchTaskItem(parent)
		}
	}
	for parent := n.Parent; parent != nil; parent = parent.Parent {
		if parent.Data == "label" {
			return parent, checked, true
		}
	}
	return n, checked, true
}

func watchInert(n *html.Node) bool {
	return n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style" || n.Data == "pre")
}

func watchCheckboxText(root *html.Node) string {
	var text strings.Builder
	if root.Data == "input" {
		for n := root.NextSibling; n != nil && n.Data != "input" && n.Data != "br"; n = n.NextSibling {
			watchText(n, &text)
		}
	} else {
		for n := root.FirstChild; n != nil; n = n.NextSibling {
			watchText(n, &text)
		}
	}
	return strings.Join(strings.Fields(text.String()), " ")
}

func watchText(n *html.Node, text *strings.Builder) {
	if watchInert(n) || watchTaskItem(n) {
		return
	}
	if n.Type == html.TextNode {
		text.WriteString(n.Data)
		return
	}
	// A nested list belongs to its own items, not to the parent's watch text.
	if n.Type != html.ElementNode || n.Data == "ul" || n.Data == "ol" || n.Data == "input" {
		return
	}
	block := n.Data == "p" || n.Data == "div" || n.Data == "br"
	if block {
		text.WriteByte(' ')
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		watchText(child, text)
	}
	if block {
		text.WriteByte(' ')
	}
}

func watchEmails(text string) []string {
	emails := []string{}
	seen := map[string]bool{}
	for _, candidate := range watchEmailPattern.FindAllString(text, -1) {
		address, err := mail.ParseAddress(candidate)
		key := strings.ToLower(candidate)
		if err == nil && address.Address == candidate && !seen[key] {
			emails = append(emails, candidate)
			seen[key] = true
		}
	}
	return emails
}
