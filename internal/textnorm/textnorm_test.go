package textnorm

import (
	"errors"
	"testing"
)

func TestTransliterate(t *testing.T) {
	tests := []struct{ in, want string }{
		{"лаптоп", "laptop"},
		{"љубав", "ljubav"},
		{"Љубав", "Ljubav"},
		{"ЉУБАВ", "LJUBAV"},
		{"њушка", "njuška"},
		{"Њ", "Nj"},
		{"џак", "džak"},
		{"Џем", "Džem"},
		{"ђак Ђорђе", "đak Đorđe"},
		{"ћевап ЧШЖ", "ćevap ČŠŽ"},
		{"laptop 15\"", "laptop 15\""},
		{"Монитор 27 инча", "Monitor 27 inča"},
		{"", ""},
	}
	for _, tt := range tests {
		if got := Transliterate(tt.in); got != tt.want {
			t.Errorf("Transliterate(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestFold(t *testing.T) {
	tests := []struct{ in, want string }{
		{"Miš", "mis"},
		{"ŠĆČŽ", "sccz"},
		{"đak", "djak"},
		{"Đorđe", "djordje"},
		{"Grafička Karta", "graficka karta"},
		{"plain", "plain"},
		{"", ""},
	}
	for _, tt := range tests {
		if got := Fold(tt.in); got != tt.want {
			t.Errorf("Fold(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestNormalizeQuery(t *testing.T) {
	tests := []struct{ in, want string }{
		{"  rtx   5070 ", "rtx 5070"},
		{"лаптоп", "laptop"},
		{"\tлаптоп  Асус\n", "laptop Asus"},
		{"Logitech miš", "Logitech miš"},
		{"", ""},
	}
	for _, tt := range tests {
		if got := NormalizeQuery(tt.in); got != tt.want {
			t.Errorf("NormalizeQuery(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestParsePrice(t *testing.T) {
	tests := []struct {
		in   string
		want int64
	}{
		{"59.990,00", 5999000},
		{"59.990,00 RSD", 5999000},
		{"59.990", 5999000},
		{"59.990 00", 5999000},
		{"64,990", 6499000},
		{"64.694,00 RSD", 6469400},
		{"VIP cena: 57.990 00 RSD", 5799000},
		{"VIP cena: 57.990 00", 5799000},
		{"4.799", 479900},
		{"1.234.567,89", 123456789},
		{"1,234,567", 123456700},
		{"59990", 5999000},
		{"12,5", 1250},
		{"0,99", 99},
		{"800", 80000},
		{"  1.299,90 RSD ", 129990},
	}
	for _, tt := range tests {
		got, err := ParsePrice(tt.in)
		if err != nil {
			t.Errorf("ParsePrice(%q) error: %v", tt.in, err)
			continue
		}
		if got != tt.want {
			t.Errorf("ParsePrice(%q) = %d, want %d", tt.in, got, tt.want)
		}
	}
}

func TestParsePriceErrors(t *testing.T) {
	for _, in := range []string{"", "RSD", "abc", "..,", "  "} {
		if _, err := ParsePrice(in); !errors.Is(err, ErrNoPrice) {
			t.Errorf("ParsePrice(%q) error = %v, want ErrNoPrice", in, err)
		}
	}
}

func TestFormatPrice(t *testing.T) {
	tests := []struct {
		in   int64
		want string
	}{
		{5999000, "59.990,00 RSD"},
		{0, "0,00 RSD"},
		{99, "0,99 RSD"},
		{479900, "4.799,00 RSD"},
		{123456789, "1.234.567,89 RSD"},
		{100000, "1.000,00 RSD"},
		{-5000, "-50,00 RSD"},
	}
	for _, tt := range tests {
		if got := FormatPrice(tt.in); got != tt.want {
			t.Errorf("FormatPrice(%d) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestFormatParseRoundTrip(t *testing.T) {
	for _, v := range []int64{0, 1, 99, 100, 12345, 5999000, 99999999900} {
		got, err := ParsePrice(FormatPrice(v))
		if err != nil || got != v {
			t.Errorf("round trip %d = %d, %v", v, got, err)
		}
	}
}

func TestSKUFromURL(t *testing.T) {
	tests := []struct{ in, want string }{
		{"https://www.bigbang.rs/laptopovi/asus-vivobook-15-x1504va_bqa4105-%28full-hd-ips.-core-5-120u.-16gb.-512gb-ssd%29-358132", "358132"},
		{"/laptopovi/asus-vivobook-15-x1504va_bqa4105-(full-hd-ips.-core-5-120u.-16gb.-512gb-ssd)-358132", "358132"},
		{"/laptopovi/dell-pro-15-essential-pv15250-(carbon-black)-fhd-ips-120hz.-core-3-100u.-8gb.-512gb-ssd.-fp-333960", "333960"},
		{"https://www.bigbang.rs/laptopovi/x-1?utm=1#frag", "1"},
		{"/laptopovi/x-123/", "123"},
		{"https://www.bigbang.rs/laptopovi", ""},
		{"/laptopovi/abc-def", ""},
		{"/laptopovi/abc-", ""},
		{"358132", ""},
		{"", ""},
	}
	for _, tt := range tests {
		if got := SKUFromURL(tt.in); got != tt.want {
			t.Errorf("SKUFromURL(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestLevenshtein(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"", "", 0},
		{"", "abc", 3},
		{"abc", "", 3},
		{"kitten", "sitting", 3},
		{"monitor", "monitori", 1},
		{"same", "same", 0},
		{"čaj", "caj", 1},
	}
	for _, tt := range tests {
		if got := Levenshtein(tt.a, tt.b); got != tt.want {
			t.Errorf("Levenshtein(%q,%q) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestMatchScore(t *testing.T) {
	tests := []struct {
		name         string
		query, label string
		match        bool
	}{
		{"prefix of plural", "monitor", "Monitori", true},
		{"exact", "laptopovi", "Laptopovi", true},
		{"diacritics", "graficke karte", "Grafičke karte", true},
		{"typo 1", "frizider", "Frizideri", true},
		{"typo 2 long", "laptpvi", "Laptopovi", true},
		{"cyrillic", "лаптопови", "Laptopovi", true},
		{"contained", "karta", "Graficka karta", true},
		{"short typo no match", "mis", "Mop", false},
		{"unrelated", "televizor", "Laptopovi", false},
		{"all tokens needed", "graficka sto", "Graficka karta", false},
		{"empty query", "", "Laptopovi", false},
		{"empty label", "laptop", "", false},
	}
	for _, tt := range tests {
		got := MatchScore(tt.query, tt.label)
		if (got > 0) != tt.match {
			t.Errorf("%s: MatchScore(%q,%q) = %v, match want %v", tt.name, tt.query, tt.label, got, tt.match)
		}
	}
	if MatchScore("laptopovi", "Laptopovi") != 1 {
		t.Error("exact match must score 1")
	}
	if MatchScore("monitor", "Monitori") <= MatchScore("monitr", "Monitori") {
		t.Error("prefix match must score higher than typo match")
	}
	if MatchScore("laptpvi", "Laptopovi") >= MatchScore("laptop", "Laptopovi") {
		t.Error("typo match must score lower than prefix match")
	}
}
