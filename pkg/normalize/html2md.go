package normalize

import (
	"regexp"
	"strings"

	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2"
)

const maxDescriptionChars = 100_000

var (
	blankLines = regexp.MustCompile(`\n{3,}`)
	nbsp       = strings.NewReplacer("\u00a0", " ", "\u200b", "")
)

func HTMLToMarkdown(html string) (string, error) {
	md, err := htmltomarkdown.ConvertString(html)
	if err != nil {
		return "", err
	}
	md = nbsp.Replace(md)
	md = blankLines.ReplaceAllString(strings.TrimSpace(md), "\n\n")
	if len(md) > maxDescriptionChars {
		md = md[:maxDescriptionChars]
	}
	return md, nil
}
