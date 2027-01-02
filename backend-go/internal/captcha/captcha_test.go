package captcha

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestAlphabetIsUnambiguousAndLength26(t *testing.T) {
	if len(Alphabet) != 26 {
		t.Fatalf("expected 26-char alphabet, got %d (%q)", len(Alphabet), Alphabet)
	}
	for _, forbidden := range []rune{'0', 'O', '1', 'I', 'l', 'B', '8', 'S', '5', 'Z', '2'} {
		if strings.ContainsRune(Alphabet, forbidden) {
			t.Fatalf("forbidden ambiguous rune %q present in Alphabet %q", forbidden, Alphabet)
		}
	}
}

func TestCreateVerifyCaseInsensitiveAndSingleUse(t *testing.T) {
	s := NewStore(0, 0)
	ch, err := s.Create()
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if len(ch.ID) != 32 {
		t.Fatalf("expected 32-char hex ID, got %d", len(ch.ID))
	}
	if ch.Length != CodeLength {
		t.Fatalf("expected length %d, got %d", CodeLength, ch.Length)
	}
	for _, want := range []string{`width="240"`, `height="64"`, `aria-label="CAPTCHA image"`, `<linearGradient`, `<path `, `<g transform=`} {
		if !strings.Contains(ch.SVG, want) {
			t.Fatalf("expected %q in SVG: %s", want, ch.SVG)
		}
	}
	if strings.Contains(ch.SVG, "<text") {
		t.Fatalf("SVG must not contain plaintext <text> elements: %s", ch.SVG)
	}

	s.mu.Lock()
	answer := s.entries[ch.ID].answer
	s.mu.Unlock()
	if len(answer) != CodeLength {
		t.Fatalf("expected 8-char answer, got %q", answer)
	}
	for _, r := range answer {
		if !strings.ContainsRune(Alphabet, r) {
			t.Fatalf("answer rune %q not in Alphabet", r)
		}
	}

	rawJSON, err := json.Marshal(ch)
	if err != nil {
		t.Fatalf("marshal challenge: %v", err)
	}
	if strings.Contains(strings.ToUpper(string(rawJSON)), strings.ToUpper(answer)) {
		t.Fatalf("challenge JSON leaked answer: %s", string(rawJSON))
	}

	// Case-insensitive + whitespace-trimmed verify succeeds once.
	if !s.Verify(ch.ID, "  "+strings.ToLower(answer)+" ") {
		t.Fatal("expected lowercase trimmed answer to verify")
	}
	// Replay must fail because entry was deleted on first lookup.
	if s.Verify(ch.ID, answer) {
		t.Fatal("expected replay verify to fail")
	}
}

func TestVerifyRejectsWrongExpiredAndEmpty(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s := NewStore(2*time.Minute, 2)
	s.now = func() time.Time { return now }

	if s.Verify("", "ABCDEFGH") {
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
