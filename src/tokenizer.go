package fzf

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/junegunn/fzf/src/util"
)

const rangeEllipsis = 0

// Range represents nth-expression
type Range struct {
	begin int
	end   int
}

func (r Range) IsFull() bool {
	return r.begin == rangeEllipsis && r.end == rangeEllipsis
}

func compareRanges(r1 []Range, r2 []Range) bool {
	if len(r1) != len(r2) {
		return false
	}
	for idx := range r1 {
		if r1[idx] != r2[idx] {
			return false
		}
	}
	return true
}

func RangesToString(ranges []Range) string {
	strs := []string{}
	for _, r := range ranges {
		s := ""
		if r.begin == rangeEllipsis && r.end == rangeEllipsis {
			s = ".."
		} else if r.begin == r.end {
			s = strconv.Itoa(r.begin)
		} else {
			if r.begin != rangeEllipsis {
				s += strconv.Itoa(r.begin)
			}

			if r.begin != -1 {
				s += ".."
				if r.end != rangeEllipsis {
					s += strconv.Itoa(r.end)
				}
			}
		}
		strs = append(strs, s)
	}

	return strings.Join(strs, ",")
}

// Token contains the tokenized part of the strings and its prefix length
type Token struct {
	text         *util.Chars
	prefixLength int32
}

// String returns the string representation of a Token.
func (t Token) String() string {
	return fmt.Sprintf("Token{text: %s, prefixLength: %d}", t.text, t.prefixLength)
}

// Delimiter for tokenizing the input
type Delimiter struct {
	regex *regexp.Regexp
	str   *string
	// ansi is set when the text to split may contain ANSI escape sequences
	ansi bool
}

// IsAwk returns true if the delimiter is an AWK-style delimiter
func (d Delimiter) IsAwk() bool {
	return d.regex == nil && d.str == nil
}

// String returns the string representation of a Delimiter.
func (d Delimiter) String() string {
	return fmt.Sprintf("Delimiter{regex: %v, str: &%q}", d.regex, *d.str)
}

func newRange(begin int, end int) Range {
	if begin == 1 && end != 1 {
		begin = rangeEllipsis
	}
	if end == -1 {
		end = rangeEllipsis
	}
	return Range{begin, end}
}

// ParseRange parses nth-expression and returns the corresponding Range object
func ParseRange(str *string) (Range, bool) {
	if (*str) == ".." {
		return newRange(rangeEllipsis, rangeEllipsis), true
	} else if strings.HasPrefix(*str, "..") {
		end, err := strconv.Atoi((*str)[2:])
		if err != nil || end == 0 {
			return Range{}, false
		}
		return newRange(rangeEllipsis, end), true
	} else if strings.HasSuffix(*str, "..") {
		begin, err := strconv.Atoi((*str)[:len(*str)-2])
		if err != nil || begin == 0 {
			return Range{}, false
		}
		return newRange(begin, rangeEllipsis), true
	} else if strings.Contains(*str, "..") {
		ns := strings.Split(*str, "..")
		if len(ns) != 2 {
			return Range{}, false
		}
		begin, err1 := strconv.Atoi(ns[0])
		end, err2 := strconv.Atoi(ns[1])
		if err1 != nil || err2 != nil || begin == 0 || end == 0 || begin < 0 && end > 0 {
			return Range{}, false
		}
		return newRange(begin, end), true
	}

	n, err := strconv.Atoi(*str)
	if err != nil || n == 0 {
		return Range{}, false
	}
	return newRange(n, n), true
}

func withPrefixLengths(tokens []string, begin int) []Token {
	ret := make([]Token, len(tokens))

	prefixLength := begin
	for idx := range tokens {
		chars := util.ToChars(stringBytes(tokens[idx]))
		ret[idx] = Token{&chars, int32(prefixLength)}
		prefixLength += chars.Length()
	}
	return ret
}

const (
	awkNil = iota
	awkBlack
	awkWhite
)

func awkTokenizer(input string) ([]string, int) {
	// 9, 32
	ret := []string{}
	prefixLength := 0
	state := awkNil
	begin := 0
	end := 0
	for idx := 0; idx < len(input); idx++ {
		r := input[idx]
		white := r == 9 || r == 32 || r == 10
		switch state {
		case awkNil:
			if white {
				prefixLength++
			} else {
				state, begin, end = awkBlack, idx, idx+1
			}
		case awkBlack:
			end = idx + 1
			if white {
				state = awkWhite
			}
		case awkWhite:
			if white {
				end = idx + 1
			} else {
				ret = append(ret, input[begin:end])
				state, begin, end = awkBlack, idx, idx+1
			}
		}
	}
	if begin < end {
		ret = append(ret, input[begin:end])
	}
	return ret, prefixLength
}

// Tokenize tokenizes the given string with the delimiter
func Tokenize(text string, delimiter Delimiter) []Token {
	if delimiter.str == nil && delimiter.regex == nil {
		// AWK-style (\S+\s*)
		tokens, prefixLength := awkTokenizer(text)
		return withPrefixLengths(tokens, prefixLength)
	}

	if delimiter.str != nil {
		return withPrefixLengths(strings.SplitAfter(text, *delimiter.str), 0)
	}

	// FIXME performance
	var tokens []string
	if delimiter.regex != nil {
		locs := delimiter.regex.FindAllStringIndex(text, -1)
		begin := 0
		tokens = make([]string, len(locs))
		for i, loc := range locs {
			tokens[i] = text[begin:loc[1]]
			begin = loc[1]
		}
		if begin < len(text) {
			tokens = append(tokens, text[begin:])
		}
	}
	return withPrefixLengths(tokens, 0)
}

// ansiSequences appends the ranges of the sequences in the text that are not
// part of its visible text
func ansiSequences(text string, sequences [][2]int) [][2]int {
	for idx := 0; idx < len(text); {
		start, end := nextAnsiEscapeSequence(text[idx:])
		if start < 0 {
			break
		}
		start, end = start+idx, end+idx
		if text[start:end] != "\n" {
			sequences = append(sequences, [2]int{start, end})
		}
		idx = end
	}
	return sequences
}

func withoutSequences(text string, sequences [][2]int) string {
	var visible strings.Builder
	visible.Grow(len(text))
	prev := 0
	for _, seq := range sequences {
		visible.WriteString(text[prev:seq[0]])
		prev = seq[1]
	}
	visible.WriteString(text[prev:])
	return visible.String()
}

// affectsAwkFields returns whether any of the sequences can change how the text
// is split into AWK-style fields: by containing whitespace, or by standing
// between two whitespaces or an end of the text.
func affectsAwkFields(text string, sequences [][2]int) bool {
	white := func(c byte) bool { return c == ' ' || c == '\t' || c == '\n' }
	for i := 0; i < len(sequences); i++ {
		start, end := sequences[i][0], sequences[i][1]
		if strings.ContainsAny(text[start:end], " \t\n") {
			return true
		}
		// Adjacent sequences make up a single run
		for i+1 < len(sequences) && sequences[i+1][0] == end {
			i++
			if strings.ContainsAny(text[sequences[i][0]:sequences[i][1]], " \t\n") {
				return true
			}
			end = sequences[i][1]
		}
		if (start == 0 || white(text[start-1])) && (end == len(text) || white(text[end])) {
			return true
		}
	}
	return false
}

// tokenizeAnsi splits a string containing ANSI escape sequences into fields
// based on its visible text, so that a sequence cannot be counted as a field.
// A sequence between two fields goes to the latter, and the ones before the
// first field are moved into it.
func tokenizeAnsi(text string, delimiter Delimiter) []Token {
	var buffer [16][2]int
	sequences := ansiSequences(text, buffer[:0])

	// Splitting the text as it is gives the same fields in the common case, and
	// is faster
	if len(sequences) == 0 || delimiter.IsAwk() && !affectsAwkFields(text, sequences) {
		return Tokenize(text, delimiter)
	}

	visible := withoutSequences(text, sequences)

	// Returns the position in text of the byte at the given offset of the
	// visible string, or of the sequences that precede it. Offsets must be
	// given in ascending order.
	next, skipped := 0, 0
	position := func(offset int) int {
		for next < len(sequences) && sequences[next][0] < offset+skipped {
			skipped += sequences[next][1] - sequences[next][0]
			next++
		}
		return offset + skipped
	}

	tokens := Tokenize(visible, delimiter)
	if len(tokens) == 0 {
		return tokens
	}

	// Offset of the first field in the visible string. Only AWK-style
	// tokenization skips leading characters, and they are all single-byte.
	offset := int(tokens[0].prefixLength)
	begin := position(offset)
	var codes strings.Builder
	for _, seq := range sequences {
		if seq[1] > begin {
			break
		}
		codes.WriteString(text[seq[0]:seq[1]])
	}
	for i := range tokens {
		offset += len(tokens[i].text.ToString())
		end := len(text)
		if i < len(tokens)-1 {
			end = position(offset)
		}
		part := text[begin:end]
		if i == 0 {
			part = codes.String() + part
		}
		chars := util.ToChars(stringBytes(part))
		tokens[i].text = &chars
		begin = end
	}
	return tokens
}

// StripLastDelimiter removes the trailing delimiter
func StripLastDelimiter(str string, delimiter Delimiter) string {
	if delimiter.ansi {
		var buffer [16][2]int
		if sequences := ansiSequences(str, buffer[:0]); len(sequences) > 0 {
			return stripLastDelimiterAnsi(str, sequences, delimiter)
		}
	}
	return stripLastDelimiter(str, delimiter)
}

// stripLastDelimiterAnsi removes the delimiter that ends the visible text,
// keeping the sequences around it
func stripLastDelimiterAnsi(str string, sequences [][2]int, delimiter Delimiter) string {
	visible := withoutSequences(str, sequences)
	length := len(stripLastDelimiter(visible, delimiter))
	if length == len(visible) {
		return str
	}

	// Position in str of the first byte to remove
	cut, next := length, 0
	for ; next < len(sequences) && sequences[next][0] <= cut; next++ {
		cut += sequences[next][1] - sequences[next][0]
	}
	var output strings.Builder
	output.WriteString(str[:cut])
	for _, seq := range sequences[next:] {
		output.WriteString(str[seq[0]:seq[1]])
	}
	return output.String()
}

func stripLastDelimiter(str string, delimiter Delimiter) string {
	if delimiter.str != nil {
		return strings.TrimSuffix(str, *delimiter.str)
	}
	if delimiter.regex != nil {
		locs := delimiter.regex.FindAllStringIndex(str, -1)
		if len(locs) > 0 {
			lastLoc := locs[len(locs)-1]
			if lastLoc[1] == len(str) {
				str = str[:lastLoc[0]]
			}
		}
		return str
	}
	return strings.TrimRightFunc(str, unicode.IsSpace)
}

func GetLastDelimiter(str string, delimiter Delimiter) string {
	if delimiter.str != nil {
		if strings.HasSuffix(str, *delimiter.str) {
			return *delimiter.str
		}
	} else if delimiter.regex != nil {
		locs := delimiter.regex.FindAllStringIndex(str, -1)
		if len(locs) > 0 {
			lastLoc := locs[len(locs)-1]
			if lastLoc[1] == len(str) {
				return str[lastLoc[0]:]
			}
		}
	}
	return ""
}

// JoinTokens concatenates the tokens into a single string
func JoinTokens(tokens []Token) string {
	var output bytes.Buffer
	for _, token := range tokens {
		output.WriteString(token.text.ToString())
	}
	return output.String()
}

// Transform is used to transform the input when --with-nth option is given
func Transform(tokens []Token, withNth []Range) []Token {
	transTokens := make([]Token, len(withNth))
	numTokens := len(tokens)
	for idx, r := range withNth {
		parts := []*util.Chars{}
		minIdx := 0
		if r.begin == r.end {
			idx := r.begin
			if idx == rangeEllipsis {
				chars := util.ToChars(stringBytes(JoinTokens(tokens)))
				parts = append(parts, &chars)
			} else {
				if idx < 0 {
					idx += numTokens + 1
				}
				if idx >= 1 && idx <= numTokens {
					minIdx = idx - 1
					parts = append(parts, tokens[idx-1].text)
				}
			}
		} else {
			var begin, end int
			if r.begin == rangeEllipsis { // ..N
				begin, end = 1, r.end
				if end < 0 {
					end += numTokens + 1
				}
			} else if r.end == rangeEllipsis { // N..
				begin, end = r.begin, numTokens
				if begin < 0 {
					begin += numTokens + 1
				}
			} else {
				begin, end = r.begin, r.end
				if begin < 0 {
					begin += numTokens + 1
				}
				if end < 0 {
					end += numTokens + 1
				}
			}
			minIdx = max(0, begin-1)
			for idx := begin; idx <= end; idx++ {
				if idx >= 1 && idx <= numTokens {
					parts = append(parts, tokens[idx-1].text)
				}
			}
		}
		// Merge multiple parts
		var merged util.Chars
		switch len(parts) {
		case 0:
			merged = util.ToChars([]byte{})
		case 1:
			merged = *parts[0]
		default:
			var output bytes.Buffer
			for _, part := range parts {
				output.WriteString(part.ToString())
			}
			merged = util.ToChars(output.Bytes())
		}

		var prefixLength int32
		if minIdx < numTokens {
			prefixLength = tokens[minIdx].prefixLength
		} else {
			prefixLength = 0
		}
		transTokens[idx] = Token{&merged, prefixLength}
	}
	return transTokens
}
