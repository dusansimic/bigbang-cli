// Package textnorm holds text helpers for Serbian shop data: transliteration,
// diacritic folding, price parsing and fuzzy matching.
package textnorm

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Serbian Cyrillic letters in lower case and their Latin form.
var cyrillic = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'ђ': "đ", 'е': "e",
	'ж': "ž", 'з': "z", 'и': "i", 'ј': "j", 'к': "k", 'л': "l", 'љ': "lj",
	'м': "m", 'н': "n", 'њ': "nj", 'о': "o", 'п': "p", 'р': "r", 'с': "s",
	'т': "t", 'ћ': "ć", 'у': "u", 'ф': "f", 'х': "h", 'ц': "c", 'ч': "č",
	'џ': "dž", 'ш': "š",
}

// Transliterate converts Serbian Cyrillic text to Latin. Other text stays as is.
func Transliterate(s string) string {
	runesIn := []rune(s)
	var b strings.Builder
	b.Grow(len(s))
	for i, r := range runesIn {
		lower := unicode.ToLower(r)
		lat, ok := cyrillic[lower]
		if !ok {
			b.WriteRune(r)
			continue
		}
		if lower == r {
			b.WriteString(lat)
			continue
		}
		// Upper case letter.
		if len([]rune(lat)) == 1 {
			b.WriteString(strings.ToUpper(lat))
			continue
		}
		// Digraph: "Lj", or "LJ" when the next letter is upper case too.
		if i+1 < len(runesIn) && unicode.IsUpper(runesIn[i+1]) {
			b.WriteString(strings.ToUpper(lat))
		} else {
			b.WriteString(strings.ToUpper(lat[:1]) + lat[1:])
		}
	}
	return b.String()
}

// Fold lowercases text and removes diacritics. The letter đ becomes "dj".
func Fold(s string) string {
	s = strings.ToLower(s)
	s = strings.NewReplacer("đ", "dj").Replace(s)
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, s)
	if err != nil {
		return s
	}
	return out
}

// NormalizeQuery transliterates Cyrillic, trims the text and collapses spaces.
func NormalizeQuery(q string) string {
	return strings.Join(strings.Fields(Transliterate(q)), " ")
}

// ErrNoPrice means the text has no number.
var ErrNoPrice = errors.New("textnorm: no price in text")

// ParsePrice parses a shop price text into para (RSD x 100).
//
// Supported forms: "59.990,00", "59.990", "64,990" (comma as thousands),
// "64.694,00 RSD", "59990", "VIP cena: 57.990 00" (trailing two digits after a
// space are para).
func ParsePrice(s string) (int64, error) {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9', r == '.', r == ',':
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteByte(' ')
		}
	}
	text := strings.Join(strings.Fields(b.String()), " ")
	if text == "" || !strings.ContainsAny(text, "0123456789") {
		return 0, fmt.Errorf("%w: %q", ErrNoPrice, s)
	}

	frac := ""
	if i := strings.LastIndexByte(text, ' '); i >= 0 {
		left, right := text[:i], text[i+1:]
		if !strings.Contains(left, " ") && len(right) <= 2 && isDigits(right) {
			text, frac = left, right
		}
	}
	text = strings.ReplaceAll(text, " ", "")
	text = strings.Trim(text, ".,")

	whole, decimals := splitDecimal(text)
	if frac != "" {
		decimals = frac
	}
	if whole == "" {
		whole = "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: %q", ErrNoPrice, s)
	}
	for len(decimals) < 2 {
		decimals += "0"
	}
	f, _ := strconv.ParseInt(decimals[:2], 10, 64)
	return w*100 + f, nil
}

// splitDecimal splits "59.990,50" into whole digits and decimal digits.
func splitDecimal(text string) (whole, decimals string) {
	lastDot, lastComma := strings.LastIndexByte(text, '.'), strings.LastIndexByte(text, ',')
	sep := -1
	switch {
	case lastDot >= 0 && lastComma >= 0:
		sep = max(lastDot, lastComma)
	case lastDot >= 0 || lastComma >= 0:
		idx := max(lastDot, lastComma)
		ch := text[idx]
		count := strings.Count(text, string(ch))
		after := len(text) - idx - 1
		// One separator followed by 3 digits is a thousands separator.
		if count == 1 && after != 3 {
			sep = idx
		}
	}
	if sep < 0 {
		return stripSeparators(text), ""
	}
	return stripSeparators(text[:sep]), stripSeparators(text[sep+1:])
}

func stripSeparators(s string) string {
	return strings.NewReplacer(".", "", ",", "").Replace(s)
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// FormatPrice formats para as "59.990,00 RSD".
func FormatPrice(para int64) string {
	sign := ""
	if para < 0 {
		sign, para = "-", -para
	}
	whole := strconv.FormatInt(para/100, 10)
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	return fmt.Sprintf("%s%s,%02d RSD", sign, b.String(), para%100)
}

// SKUFromURL returns the trailing digits after the last '-' of the last path
// segment. The URL can be encoded or decoded. It returns "" when none.
func SKUFromURL(raw string) string {
	p := raw
	if u, err := url.Parse(raw); err == nil {
		p = u.Path
	} else if i := strings.IndexAny(raw, "?#"); i >= 0 {
		p = raw[:i]
	}
	if dec, err := url.PathUnescape(p); err == nil {
		p = dec
	}
	p = strings.TrimRight(p, "/")
	seg := p[strings.LastIndexByte(p, '/')+1:]
	i := strings.LastIndexByte(seg, '-')
	if i < 0 || !isDigits(seg[i+1:]) {
		return ""
	}
	return seg[i+1:]
}

// Tokens splits folded text into alphanumeric tokens.
func Tokens(s string) []string {
	return strings.FieldsFunc(Fold(Transliterate(s)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// Levenshtein returns the edit distance between two strings, counted in runes.
func Levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 {
		return len(rb)
	}
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// MatchScore scores how well a query matches a label (a category or facet
// name). It returns 0 for no match, and up to 1 for an exact match.
//
// Every query token must match a label token. A token matches when it equals
// the label token (1.0), the label token starts with it (0.9), the label token
// contains it (0.8), or, for query tokens of 5 or more letters, the
// Levenshtein distance is 2 or less (0.7 for distance 1, 0.5 for distance 2).
// The score is the mean of the token scores.
func MatchScore(query, label string) float64 {
	qt, lt := Tokens(query), Tokens(label)
	if len(qt) == 0 || len(lt) == 0 {
		return 0
	}
	var sum float64
	for _, q := range qt {
		best := 0.0
		for _, l := range lt {
			best = max(best, tokenScore(q, l))
		}
		if best == 0 {
			return 0
		}
		sum += best
	}
	return sum / float64(len(qt))
}

func tokenScore(q, l string) float64 {
	switch {
	case q == l:
		return 1
	case strings.HasPrefix(l, q):
		return 0.9
	case strings.Contains(l, q):
		return 0.8
	}
	if len([]rune(q)) >= 5 {
		switch Levenshtein(q, l) {
		case 1:
			return 0.7
		case 2:
			return 0.5
		}
	}
	return 0
}
