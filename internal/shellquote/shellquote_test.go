package shellquote

import "testing"

func TestQuote(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", "''"},
		{"plain word", "hello", "'hello'"},
		{"single quote", "it's", `'it'\''s'`},
		{"only single quote", "'", `''\'''`},
		{"dollar sign", "$HOME", "'$HOME'"},
		{"backticks", "`whoami`", "'`whoami`'"},
		{"semicolon", "a; rm -rf /", "'a; rm -rf /'"},
		{"spaces", "hello world", "'hello world'"},
		{"newline", "line1\nline2", "'line1\nline2'"},
		{"double quote", `say "hi"`, `'say "hi"'`},
		{"asterisk", "*.go", "'*.go'"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Quote(c.in)
			if got != c.want {
				t.Errorf("Quote(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestQuoteAll(t *testing.T) {
	in := []string{"-i", "-A", "3", "it's here"}
	want := []string{"'-i'", "'-A'", "'3'", `'it'\''s here'`}

	got := QuoteAll(in)
	if len(got) != len(want) {
		t.Fatalf("QuoteAll returned %d elements, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("QuoteAll(%v)[%d] = %q, want %q", in, i, got[i], want[i])
		}
	}
}

func TestQuoteAllEmpty(t *testing.T) {
	got := QuoteAll(nil)
	if len(got) != 0 {
		t.Errorf("QuoteAll(nil) = %v, want empty", got)
	}
}
