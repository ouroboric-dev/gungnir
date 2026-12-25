package layers

import (
	"html"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// markdownLine is a line of a Markdown file as a reader sees it: a heading, or a line of text. No line of a fenced block
// is one. A paragraph that a line of = or - makes a heading comes twice, the second time as that heading.
type markdownLine struct {
	at      int    // its index
	heading int    // 1 to 6, or 0
	text    string // without the marks of the lists and quotes around it; an underlined heading may have more than one line
}

// container is a list item or a quote.
type container struct {
	quote bool
	width int  // the columns that the text of a list item stands in from
	empty bool // a list item with no text yet, which an empty line ends
}

const deepest = 100 // containers in one another

var (
	quoteMark   = regexp.MustCompile(`^ {0,3}> ?`)
	listMark    = regexp.MustCompile(`^ {0,3}(?:[-+*]|(\d{1,9})[.)])( +|$)`)
	ruler       = regexp.MustCompile(`^ {0,3}(?:(?:- *){3,}|(?:_ *){3,}|(?:\* *){3,})$`)
	underline   = regexp.MustCompile(`^ {0,3}(?:(=+)|-+) *$`)
	hashes      = regexp.MustCompile(`^ {0,3}(#{1,6})(?:` + space + `|$)`)
	fenceOpens  = regexp.MustCompile("^ {0,3}(?:(`{3,})[^`]*|(~{3,}).*)$")
	fenceCloses = regexp.MustCompile("^ {0,3}(`{3,}|~{3,}) *$")
	definitions = regexp.MustCompile(`^(?: {0,3}\[[^\[\]]+\]:[ \n]*(?:<[^<>\n]*>|[^ \n]+)(?:[ \n]+(?:"[^"]*"|'[^']*'|\([^()]*\)))? *(?:\n|$))+`)
	htmlHeading = regexp.MustCompile(`(?i)^ *<h([1-6])[ >]`)
	emptyLine   = regexp.MustCompile(`^ *$`)

	// The HTML blocks of CommonMark, each with the line that ends it. The last one does not end a paragraph.
	htmlBlocks = []struct{ opens, closes *regexp.Regexp }{
		{regexp.MustCompile(`(?i)^ {0,3}<(?:pre|script|style|textarea)(?:[ >]|$)`), regexp.MustCompile(`(?i)</(?:pre|script|style|textarea)>`)},
		{regexp.MustCompile(`^ {0,3}<!--`), regexp.MustCompile(`-->`)},
		{regexp.MustCompile(`^ {0,3}<\?`), regexp.MustCompile(`\?>`)},
		{regexp.MustCompile(`^ {0,3}<!\[CDATA\[`), regexp.MustCompile(`\]\]>`)},
		{regexp.MustCompile(`^ {0,3}<![A-Za-z]`), regexp.MustCompile(`>`)},
		{regexp.MustCompile(`(?i)^ {0,3}</?(?:address|article|aside|base|basefont|blockquote|body|caption|center|col|colgroup|dd|` +
			`details|dialog|dir|div|dl|dt|fieldset|figcaption|figure|footer|form|frame|frameset|h[1-6]|head|header|hr|html|iframe|` +
			`legend|li|link|main|menu|menuitem|nav|noframes|ol|optgroup|option|p|param|search|section|summary|table|tbody|td|` +
			`tfoot|th|thead|title|tr|track|ul)(?: |/?>|$)`), emptyLine},
		{regexp.MustCompile(`^ {0,3}<(?:/[A-Za-z][A-Za-z0-9-]* *|[A-Za-z][A-Za-z0-9-]*(?: +[A-Za-z_:][\w.:-]*(?: *= *(?:[^ "'=<>` + "`" + `]+|'[^']*'|"[^"]*"))?)* */?)> *$`), emptyLine},
	}
)

// readMarkdown reads the blocks of a file as CommonMark has them, as far as it takes to tell a heading and a line of text
// from code. say gets what keeps it from reading on, with the index of the line.
func readMarkdown(lines []string, say func(at int, message string)) []markdownLine {
	var out []markdownLine
	var open []container
	paragraph := -1         // the line where the open paragraph starts
	var parts []string      // and the text of its lines
	fence, fenceAt := "", 0 // the mark of the open fence
	var htmlEnd *regexp.Regexp
	noEnd := func() { say(fenceAt, "this fenced block has no end, so what follows is not read") }

	for at, line := range lines {
		rest := expandTabs(line)
		n := 0 // the open containers that the line is in
		for ; n < len(open); n++ {
			if open[n].quote {
				mark := quoteMark.FindString(rest)
				if mark == "" {
					break
				}
				rest = rest[len(mark):]
			} else if isBlank(rest) && !open[n].empty {
				rest = ""
			} else if indent(rest) >= open[n].width && !isBlank(rest) {
				rest, open[n].empty = rest[open[n].width:], false
			} else {
				break
			}
		}
		if n < len(open) { // a fence and HTML end with the item or the quote that they are in
			if fence != "" {
				noEnd()
			}
			fence, htmlEnd = "", nil
		}
		if fence != "" {
			if m := fenceCloses.FindStringSubmatch(rest); m != nil && m[1][0] == fence[0] && len(m[1]) >= len(fence) {
				fence = ""
			}
			continue
		}
		inParagraph := paragraph >= 0 && n == len(open)
		for htmlEnd == nil && !ruler.MatchString(rest) {
			next := container{quote: true}
			mark := quoteMark.FindString(rest)
			if mark == "" {
				m := listMark.FindStringSubmatch(rest)
				if m == nil {
					break
				}
				mark = m[0]
				empty := len(mark) == len(rest)
				if inParagraph && (empty || m[1] != "" && m[1] != "1") {
					break
				}
				if empty || len(m[2]) > 4 { // the text is empty, or code
					mark = mark[:len(mark)-len(m[2])]
					next.width++
				}
				next = container{width: next.width + len(mark), empty: empty}
			}
			if n == deepest {
				say(at, "more than 100 lists and quotes in one another")
				return out
			}
			rest = strings.TrimPrefix(rest[len(mark):], strings.Repeat(" ", max(0, next.width-len(mark))))
			open, paragraph, inParagraph = append(open[:n], next), -1, false
			n++
		}

		found := markdownLine{at: at, text: rest}
		if m := htmlHeading.FindStringSubmatch(rest); m != nil {
			found.heading = int(m[1][0] - '0')
		}
		text := false // a line of a paragraph
		switch m := hashes.FindStringSubmatch(rest); {
		case htmlEnd != nil: // the company's script reads a heading in HTML too
			if m != nil {
				found.heading = len(m[1])
			}
			if htmlEnd.MatchString(rest) {
				htmlEnd = nil
			}
		case isBlank(rest):
		case m != nil:
			found.heading = len(m[1])
		case inParagraph && underline.MatchString(rest):
			// A paragraph of link definitions alone shows nothing, and the line under it is a ruler.
			if text := definitions.ReplaceAllString(strings.Join(parts, "\n"), ""); !isBlank(text) {
				found = markdownLine{at: paragraph, heading: 2, text: text}
			}
		case ruler.MatchString(rest):
		case fenceOpens.MatchString(rest):
			m := fenceOpens.FindStringSubmatch(rest)
			fence, fenceAt = m[1]+m[2], at
		case indent(rest) >= 4 && paragraph < 0: // code
			found.heading = 0
		default:
			text = true
			for i, block := range htmlBlocks {
				if block.opens.MatchString(rest) && (paragraph < 0 || i < len(htmlBlocks)-1) {
					text = false
					if !block.closes.MatchString(rest) {
						htmlEnd = block.closes
					}
					break
				}
			}
		}
		switch {
		case !text:
			paragraph = -1
		case paragraph < 0:
			paragraph, parts = at, append(parts[:0], rest)
		default: // the line goes on with the paragraph, also outside the containers of it
			n, parts = len(open), append(parts, rest)
		}
		open = open[:n]
		if fence == "" {
			out = append(out, found)
		}
	}
	if fence != "" {
		noEnd()
	}
	return out
}

func isBlank(line string) bool { return strings.Trim(line, " ") == "" }

func indent(line string) int { return len(line) - len(strings.TrimLeft(line, " ")) }

// expandTabs sets each tab to the next column that 4 divides.
func expandTabs(line string) string {
	if !strings.Contains(line, "\t") {
		return line
	}
	var b strings.Builder
	column := 0
	for _, r := range line {
		if r != '\t' {
			b.WriteRune(r)
			column++
			continue
		}
		for more := true; more; more = column%4 != 0 {
			b.WriteByte(' ')
			column++
		}
	}
	return b.String()
}

var (
	htmlTags   = regexp.MustCompile(`(?s)<!--.*?(?:-->|$)|</?[A-Za-z][^<>]*>`)
	linkTarget = regexp.MustCompile(`\](?:\([^()]*\)|\[[^\[\]]*\])`)
	escaped    = regexp.MustCompile("\\\\([!-/:-@\\[-`{-~])")
	markup     = strings.NewReplacer("*", "", "_", "", "~", "", "`", "", "[", "", "]", "")

	lookAlikes = map[rune]rune{'\u2212': '-', '\u2043': '-', '\u02d7': '-'}
)

func init() {
	for _, pair := range [][2]string{{"АВЕЅІЈКМНОРԚСТԜУҮХ", "ABESIJKMHOPQCTWYYX"}, {"ΑΒΕΖΗΙΚΜΝΟΡΤΥΧ", "ABEZHIKMNOPTYX"}} {
		latin := []rune(pair[1])
		for i, r := range []rune(pair[0]) {
			lookAlikes[r], lookAlikes[unicode.ToLower(r)] = latin[i], unicode.ToLower(latin[i])
		}
	}
}

// fold returns a line about as a reader sees it, in plain letters: without markup and characters that do not show, and
// with the Latin letter, the hyphen or a digit for one that looks like it. It starts at the first letter or digit.
func fold(line string) string {
	line = linkTarget.ReplaceAllString(htmlTags.ReplaceAllString(line, ""), "")
	line = html.UnescapeString(escaped.ReplaceAllString(markup.Replace(line), "$1"))
	line = strings.Map(func(r rune) rune {
		if to, ok := lookAlikes[r]; ok {
			return to
		}
		switch {
		case unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point):
			return -1
		case unicode.Is(unicode.Pd, r):
			return '-'
		case unicode.Is(unicode.Nd, r):
			return '0'
		}
		return r
	}, norm.NFKD.String(line))
	return strings.TrimLeftFunc(line, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}
