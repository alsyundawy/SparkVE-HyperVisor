package captcha

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestAlphabetIsUnambiguousAndLength23(t *testing.T) {
	if len(UpperAlphabet) != 9 || len(LowerAlphabet) != 9 || len(DigitAlphabet) != 5 {
		t.Fatalf("unexpected sub-alphabet lengths: upper=%d lower=%d digit=%d", len(UpperAlphabet), len(LowerAlphabet), len(DigitAlphabet))
	}
	if len(Alphabet) != 23 {
		t.Fatalf("expected 23-char alphabet, got %d (%q)", len(Alphabet), Alphabet)
	}
	if Alphabet != UpperAlphabet+LowerAlphabet+DigitAlphabet {
		t.Fatalf("Alphabet must equal UpperAlphabet+LowerAlphabet+DigitAlphabet, got %q", Alphabet)
	}
	for _, forbidden := range []rune{'0', 'O', 'o', '1', 'I', 'i', 'l', 'L', '2', 'Z', 'z', '5', 'S', 's', '8', 'B', 'g', 'q'} {
		if strings.ContainsRune(Alphabet, forbidden) {
			t.Fatalf("forbidden ambiguous rune %q present in Alphabet %q", forbidden, Alphabet)
		}
	}
	for i := range len(UpperAlphabet) {
		u := rune(UpperAlphabet[i])
		l := rune(LowerAlphabet[i])
		if strings.ToLower(string(u)) != string(l) {
			t.Fatalf("expected uppercase/lowercase pair mismatch at %d: %q vs %q", i, u, l)
		}
		if glyphVectorPaths[byte(u)] == glyphVectorPaths[byte(l)] {
			t.Fatalf("uppercase %q and lowercase %q must use distinct vector stroke paths", u, l)
		}
	}
}

func countClasses(code string) (upper, lower, digit int) {
	for i := range len(code) {
		ch := code[i]
		switch {
		case strings.IndexByte(UpperAlphabet, ch) >= 0:
			upper++
		case strings.IndexByte(LowerAlphabet, ch) >= 0:
			lower++
		case strings.IndexByte(DigitAlphabet, ch) >= 0:
			digit++
		}
	}
	return upper, lower, digit
}

func flipCase(code string) string {
	var b strings.Builder
	b.Grow(len(code))
	for i := range len(code) {
		ch := code[i]
		switch {
		case ch >= 'A' && ch <= 'Z':
			b.WriteByte(ch + ('a' - 'A'))
		case ch >= 'a' && ch <= 'z':
			b.WriteByte(ch - ('a' - 'A'))
		default:
			b.WriteByte(ch)
		}
	}
	return b.String()
}

func TestCreateVerifyCaseSensitiveAndSingleUse(t *testing.T) {
	s := NewStore(0, 0)

	// Verify 50 generated challenges contain 2 uppercase, 2 lowercase, and 2 digits.
	for range 50 {
		ch, err := s.Create()
		if err != nil {
			t.Fatalf("Create failed: %v", err)
		}
		s.mu.Lock()
		ans := s.entries[ch.ID].answer
		s.mu.Unlock()
		u, l, d := countClasses(ans)
		if len(ans) != CodeLength || u != 2 || l != 2 || d != 2 {
			t.Fatalf("expected 6-char 2U/2L/2D code, got %q (u=%d l=%d d=%d)", ans, u, l, d)
		}
	}

	ch1, err := s.Create()
	if err != nil {
		t.Fatalf("Create ch1 failed: %v", err)
	}
	if len(ch1.ID) != 32 {
		t.Fatalf("expected 32-char hex ID, got %d", len(ch1.ID))
	}
	if ch1.Length != CodeLength || CodeLength != 6 {
		t.Fatalf("expected length 6, got CodeLength=%d ch.Length=%d", CodeLength, ch1.Length)
	}
	for _, want := range []string{`width="240"`, `height="64"`, `aria-label="CAPTCHA image"`, `<linearGradient`, `<path `, `<g transform=`} {
		if !strings.Contains(ch1.SVG, want) {
			t.Fatalf("expected %q in SVG: %s", want, ch1.SVG)
		}
	}
	if strings.Contains(ch1.SVG, "<text") {
		t.Fatalf("SVG must not contain plaintext <text> elements: %s", ch1.SVG)
	}
	if got := strings.Count(ch1.SVG, "<g transform="); got != 6 {
		t.Fatalf("expected 6 vector glyph groups, got %d", got)
	}

	s.mu.Lock()
	ans1 := s.entries[ch1.ID].answer
	s.mu.Unlock()

	rawJSON, err := json.Marshal(ch1)
	if err != nil {
		t.Fatalf("marshal challenge: %v", err)
	}
	if strings.Contains(strings.ToUpper(string(rawJSON)), strings.ToUpper(ans1)) {
		t.Fatalf("challenge JSON leaked answer: %s", string(rawJSON))
	}

	// Wrong-case answer MUST be rejected (case-sensitive) and consume the challenge.
	flipped := flipCase(ans1)
	if flipped == ans1 {
		t.Fatalf("expected flipped case to differ for %q", ans1)
	}
	if s.Verify(ch1.ID, flipped) {
		t.Fatalf("expected wrong-case answer %q for %q to be rejected", flipped, ans1)
	}
	if s.Verify(ch1.ID, ans1) {
		t.Fatal("expected challenge consumed after wrong-case attempt")
	}

	// Exact-case trimmed verify succeeds once, then replay fails.
	ch2, err := s.Create()
	if err != nil {
		t.Fatalf("Create ch2 failed: %v", err)
	}
	s.mu.Lock()
	ans2 := s.entries[ch2.ID].answer
	s.mu.Unlock()
	if !s.Verify(ch2.ID, "  "+ans2+" ") {
		t.Fatal("expected exact-case trimmed answer to verify")
	}
	if s.Verify(ch2.ID, ans2) {
		t.Fatal("expected replay verify to fail")
	}
}

func TestVerifyRejectsWrongExpiredAndEmpty(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s := NewStore(2*time.Minute, 2)
	s.now = func() time.Time { return now }

	if s.Verify("", "AdEf34") {
		t.Fatal("expected empty ID to fail")
	}

	ch1, err := s.Create()
	if err != nil {
		t.Fatal(err)
	}
	if s.Verify(ch1.ID, "WRONG") {
		t.Fatal("expected wrong-length answer to fail")
	}
	// Wrong attempt must also consume the challenge.
	s.mu.Lock()
	_, stillPresent := s.entries[ch1.ID]
	s.mu.Unlock()
	if stillPresent {
		t.Fatal("expected failed verify to consume challenge")
	}

	ch2, err := s.Create()
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	ans2 := s.entries[ch2.ID].answer
	s.mu.Unlock()

	now = now.Add(3 * time.Minute)
	if s.Verify(ch2.ID, ans2) {
		t.Fatal("expected expired challenge to fail")
	}
}

func TestStoreEvictsOldestAtMaxEntries(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s := NewStore(5*time.Minute, 2)
	s.now = func() time.Time { return now }

	ch1, err := s.Create()
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Second)
	ch2, err := s.Create()
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Second)
	ch3, err := s.Create()
	if err != nil {
		t.Fatal(err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(s.entries))
	}
	if _, ok := s.entries[ch1.ID]; ok {
		t.Fatal("expected oldest entry ch1 to be evicted")
	}
	if _, ok := s.entries[ch2.ID]; !ok {
		t.Fatal("expected ch2 to remain")
	}
	if _, ok := s.entries[ch3.ID]; !ok {
		t.Fatal("expected ch3 to remain")
	}
}
