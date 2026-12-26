package fzf

import (
	"slices"
	"testing"
)

func TestParseRange(t *testing.T) {
	{
		i := ".."
		r, _ := ParseRange(&i)
		if r.begin != rangeEllipsis || r.end != rangeEllipsis {
			t.Errorf("%v", r)
		}
	}
	{
		i := "3.."
		r, _ := ParseRange(&i)
		if r.begin != 3 || r.end != rangeEllipsis {
			t.Errorf("%v", r)
		}
	}
	{
		i := "3..5"
		r, _ := ParseRange(&i)
		if r.begin != 3 || r.end != 5 {
			t.Errorf("%v", r)
		}
	}
	{
		i := "-3..-5"
		r, _ := ParseRange(&i)
		if r.begin != -3 || r.end != -5 {
			t.Errorf("%v", r)
		}
	}
	{
		i := "3"
		r, _ := ParseRange(&i)
		if r.begin != 3 || r.end != 3 {
			t.Errorf("%v", r)
		}
	}
	{
		i := "1..3..5"
		if r, ok := ParseRange(&i); ok {
			t.Errorf("%v", r)
		}
	}
	{
		i := "-3..3"
		if r, ok := ParseRange(&i); ok {
			t.Errorf("%v", r)
		}
	}
}

func TestTokenize(t *testing.T) {
	// AWK-style
	input := "  abc: \n\t def:  ghi  "
	tokens := Tokenize(input, Delimiter{})
	if tokens[0].text.ToString() != "abc: \n\t " || tokens[0].prefixLength != 2 {
		t.Errorf("%s", tokens)
	}

	// With delimiter
	tokens = Tokenize(input, delimiterRegexp(":"))
	if tokens[0].text.ToString() != "  abc:" || tokens[0].prefixLength != 0 {
		t.Error(tokens[0].text.ToString(), tokens[0].prefixLength)
	}

	// With delimiter regex
	tokens = Tokenize(input, delimiterRegexp("\\s+"))
	if tokens[0].text.ToString() != "  " || tokens[0].prefixLength != 0 ||
		tokens[1].text.ToString() != "abc: \n\t " || tokens[1].prefixLength != 2 ||
		tokens[2].text.ToString() != "def:  " || tokens[2].prefixLength != 10 ||
		tokens[3].text.ToString() != "ghi  " || tokens[3].prefixLength != 16 {
		t.Errorf("%s", tokens)
	}
}

func TestTransform(t *testing.T) {
	input := "  abc:  def:  ghi:  jkl"
	{
		tokens := Tokenize(input, Delimiter{})
		{
			ranges, _ := splitNth("1,2,3")
			tx := Transform(tokens, ranges)
			if JoinTokens(tx) != "abc:  def:  ghi:  " {
				t.Errorf("%s", tx)
			}
		}
		{
			ranges, _ := splitNth("1..2,3,2..,1")
			tx := Transform(tokens, ranges)
			if string(JoinTokens(tx)) != "abc:  def:  ghi:  def:  ghi:  jklabc:  " ||
				len(tx) != 4 ||
				tx[0].text.ToString() != "abc:  def:  " || tx[0].prefixLength != 2 ||
				tx[1].text.ToString() != "ghi:  " || tx[1].prefixLength != 14 ||
				tx[2].text.ToString() != "def:  ghi:  jkl" || tx[2].prefixLength != 8 ||
				tx[3].text.ToString() != "abc:  " || tx[3].prefixLength != 2 {
				t.Errorf("%s", tx)
			}
		}
	}
	{
		tokens := Tokenize(input, delimiterRegexp(":"))
		{
			ranges, _ := splitNth("1..2,3,2..,1")
			tx := Transform(tokens, ranges)
			if JoinTokens(tx) != "  abc:  def:  ghi:  def:  ghi:  jkl  abc:" ||
				len(tx) != 4 ||
				tx[0].text.ToString() != "  abc:  def:" || tx[0].prefixLength != 0 ||
				tx[1].text.ToString() != "  ghi:" || tx[1].prefixLength != 12 ||
				tx[2].text.ToString() != "  def:  ghi:  jkl" || tx[2].prefixLength != 6 ||
				tx[3].text.ToString() != "  abc:" || tx[3].prefixLength != 0 {
				t.Errorf("%s", tx)
			}
		}
	}
}

func TestTransformIndexOutOfBounds(t *testing.T) {
	s, _ := splitNth("1")
	Transform([]Token{}, s)
}

func TestTokenizeAnsi(t *testing.T) {
	check := func(input string, delimiter Delimiter, expected ...string) {
		t.Helper()
		tokens := tokenizeAnsi(input, delimiter)
		actual := make([]string, len(tokens))
		for i, token := range tokens {
			actual[i] = token.text.ToString()
		}
		if !slices.Equal(actual, expected) {
			t.Errorf("%q: %q != %q", input, actual, expected)
		}
	}
	red, reset := "\x1b[31m", "\x1b[m"
	// A sequence surrounded by whitespace is not a field
	check("one "+red+" two", Delimiter{}, "one "+red+" ", "two")
	check("one "+red+reset+" two", Delimiter{}, "one "+red+reset+" ", "two")
	// Sequences before the first field are kept
	check(red+" one "+reset+"two", Delimiter{}, red+"one ", reset+"two")
	check(red+"one"+reset, Delimiter{}, red+"one"+reset)
	// Nothing but sequences
	colon := ":"
	check(red+reset, Delimiter{str: &colon}, red+reset)
	// Parameters of a sequence are not delimiters
	semicolon := ";"
	check("\x1b[1;31ma;b"+reset, Delimiter{str: &semicolon}, "\x1b[1;31ma;", "b"+reset)
	check("a"+red+";é;"+reset+"c", delimiterRegexp(";"), "a"+red+";", "é;", reset+"c")
	// Newlines are part of the text
	check("a\n"+red+"b", Delimiter{}, "a\n", red+"b")
	check("a\n"+red+" b", Delimiter{}, "a\n"+red+" ", "b")
}

func TestTemplateStripsDelimiterBeforeSequences(t *testing.T) {
	red, reset := "\x1b[31m", "\x1b[m"
	colon := ":"
	check := func(input string, delimiter Delimiter, template string, expected string) {
		t.Helper()
		delimiter.ansi = true
		factory, err := nthTransformer(template)
		if err != nil {
			t.Fatal(err)
		}
		actual := factory(delimiter)(tokenizeAnsi(input, delimiter), 0)
		if actual != expected {
			t.Errorf("%q %s: %q != %q", input, template, actual, expected)
		}
	}
	for _, delimiter := range []Delimiter{{str: &colon}, delimiterRegexp("[:;]+")} {
		check(red+"red:"+reset+"blue", delimiter, "{1}", red+"red")
		check("red:"+reset, delimiter, "{1..}", "red"+reset)
		check(red+"red"+reset+":"+reset+"blue", delimiter, "{1}-{2}", red+"red"+reset+"-"+reset+"blue")
	}
	// A regular expression delimiter leaves no empty field after the last one
	check(red+"red:"+reset, Delimiter{str: &colon}, "{1}", red+"red")
	check(red+"red:"+reset, delimiterRegexp("[:;]+"), "{1}", red+"red"+reset)
	check("a:"+reset+":b", delimiterRegexp("[:]+"), "{1}", "a"+reset)
	check("; "+reset, Delimiter{}, "{1}", ";"+reset)
	check("red "+reset+" blue", Delimiter{}, "{1}|{2}", "red"+reset+"|blue")
	check(red+"red "+reset+"blue", Delimiter{}, "{1}", red+"red")
}
