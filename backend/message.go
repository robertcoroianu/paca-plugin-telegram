package main

import (
	"encoding/json"
	"strings"
)

const (
	maxTitle   = 200
	maxExcerpt = 500
)

var htmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")

// escapeHTML escapes text for Telegram's HTML parse mode, attributes included.
func escapeHTML(s string) string { return htmlEscaper.Replace(s) }

// message is a notification before formatting; every field is plain text.
type message struct {
	Actor string // who did it; "Someone" when unknown
	Did   string // what they did, e.g. "assigned you a task"
	Title string // the task or document
	URL   string
	// Body is an optional extra line; Quote formats it as a quotation.
	Body  string
	Quote bool
}

func (m message) html() string {
	actor := strings.TrimSpace(m.Actor)
	if actor == "" {
		actor = "Someone"
	}
	title := strings.TrimSpace(m.Title)
	if title == "" {
		title = "Open in Paca"
	}
	var b strings.Builder
	b.WriteString("<b>" + escapeHTML(truncate(actor, 100)) + "</b> " + escapeHTML(m.Did) + "\n")
	title = escapeHTML(truncate(title, maxTitle))
	if strings.HasPrefix(m.URL, "https://") || strings.HasPrefix(m.URL, "http://") {
		b.WriteString(`<a href="` + escapeHTML(m.URL) + `">` + title + "</a>")
	} else {
		b.WriteString(title)
	}
	if body := strings.TrimSpace(m.Body); body != "" {
		body = escapeHTML(truncate(body, maxExcerpt))
		if m.Quote {
			body = "<blockquote>" + body + "</blockquote>"
		}
		b.WriteString("\n" + body)
	}
	return b.String()
}

// parseComment reads a comment's BlockNote blocks (or the legacy
// {"text": "..."} object) into plain text and the ids of the people it
// mentions.
func parseComment(raw string) (text string, mentioned []string) {
	var blocks []any
	if json.Unmarshal([]byte(raw), &blocks) != nil {
		var legacy struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal([]byte(raw), &legacy)
		return legacy.Text, nil
	}
	var lines []string
	var walkBlocks func(blocks []any)
	walkBlocks = func(blocks []any) {
		for _, b := range blocks {
			block, isMap := b.(map[string]any)
			if !isMap {
				continue
			}
			var line strings.Builder
			inline, _ := block["content"].([]any)
			walkInline(inline, &line, &mentioned)
			if s := strings.TrimSpace(line.String()); s != "" {
				lines = append(lines, s)
			}
			children, _ := block["children"].([]any)
			walkBlocks(children)
		}
	}
	walkBlocks(blocks)
	return strings.Join(lines, "\n"), mentioned
}

func walkInline(nodes []any, out *strings.Builder, mentioned *[]string) {
	for _, n := range nodes {
		node, isMap := n.(map[string]any)
		if !isMap {
			continue
		}
		if node["type"] == "teamMention" {
			props, _ := node["props"].(map[string]any)
			name, _ := props["name"].(string)
			id, _ := props["id"].(string)
			out.WriteString("@" + name)
			*mentioned = append(*mentioned, id)
			continue
		}
		text, _ := node["text"].(string)
		out.WriteString(text)
		// A link holds its own inline content.
		inner, _ := node["content"].([]any)
		walkInline(inner, out, mentioned)
	}
}
