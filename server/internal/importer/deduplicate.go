package importer

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"regexp"
	"sort"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/text/unicode/norm"
	"quizlock.local/server/internal/model"
)

var spaces = regexp.MustCompile(`[\t\r\n\f ]+`)
var mathText = regexp.MustCompile(`(?s)\$[^$]*\$|\\\(.*?\\\)|\\\[.*?\\\]`)

func normalizeSpaces(value string) string {
	var result strings.Builder
	position := 0
	for _, location := range mathText.FindAllStringIndex(value, -1) {
		result.WriteString(spaces.ReplaceAllString(value[position:location[0]], " "))
		result.WriteString(value[location[0]:location[1]])
		position = location[1]
	}
	result.WriteString(spaces.ReplaceAllString(value[position:], " "))
	return norm.NFC.String(result.String())
}

func CanonicalHTML(value string) string {
	tokenizer := html.NewTokenizer(strings.NewReader(value))
	var result strings.Builder
	for {
		kind := tokenizer.Next()
		if kind == html.ErrorToken {
			break
		}
		token := tokenizer.Token()
		if kind == html.TextToken {
			result.WriteString(normalizeSpaces(token.Data))
			continue
		}
		if kind != html.StartTagToken && kind != html.EndTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		switch token.Data {
		case "span", "font", "b", "strong", "i", "em", "u":
			continue
		case "p", "div", "br", "section":
			result.WriteByte(' ')
			continue
		}
		// 保留上下标、表格、公式、图片等语义结构，不能只用残缺纯文本合并。
		sort.Slice(token.Attr, func(i, j int) bool { return token.Attr[i].Key < token.Attr[j].Key })
		result.WriteString(token.String())
	}
	return strings.TrimSpace(normalizeSpaces(result.String()))
}

func PlainHTML(value string) string {
	tokenizer := html.NewTokenizer(strings.NewReader(value))
	var result strings.Builder
	hidden := 0
	for {
		kind := tokenizer.Next()
		if kind == html.ErrorToken {
			break
		}
		token := tokenizer.Token()
		if kind == html.StartTagToken && (token.Data == "script" || token.Data == "style") {
			hidden++
		}
		if kind == html.EndTagToken && (token.Data == "script" || token.Data == "style") && hidden > 0 {
			hidden--
			continue
		}
		if hidden != 0 {
			continue
		}
		if kind == html.TextToken {
			result.WriteString(token.Data)
		} else if token.Data == "p" || token.Data == "br" || token.Data == "div" || token.Data == "li" || token.Data == "tr" {
			result.WriteByte('\n')
		}
	}
	lines := strings.Split(result.String(), "\n")
	nonempty := lines[:0]
	for _, line := range lines {
		if line = strings.TrimSpace(normalizeSpaces(line)); line != "" {
			nonempty = append(nonempty, line)
		}
	}
	return strings.Join(nonempty, "\n")
}

func Fingerprint(subject int, kind, prompt string, options []model.Option, children any, images []string) string {
	if values, ok := children.([]any); ok && len(values) == 0 {
		children = nil
	}
	if len(images) == 0 {
		images = nil
	}
	ordered := append([]model.Option(nil), options...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ID < ordered[j].ID })
	for index := range ordered {
		ordered[index].Text = CanonicalHTML(ordered[index].Text)
	}
	encoded, _ := json.Marshal(struct {
		Subject  int
		Kind     string
		Prompt   string
		Options  []model.Option
		Children any
		Images   []string
	}{subject, kind, CanonicalHTML(prompt), ordered, children, images})
	return Digest(encoded)
}

func Digest(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}

func hasComplexHTML(value string) bool {
	tokenizer := html.NewTokenizer(strings.NewReader(value))
	for {
		kind := tokenizer.Next()
		if kind == html.ErrorToken {
			return tokenizer.Err() != io.EOF
		}
		if kind == html.StartTagToken || kind == html.SelfClosingTagToken {
			switch tokenizer.Token().Data {
			case "img", "svg", "math", "table", "iframe", "script", "object", "embed":
				return true
			}
		}
	}
}
