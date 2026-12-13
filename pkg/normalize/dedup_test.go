package normalize

import (
	"strings"
	"testing"
)

func TestDedupKeyIgnoresCaseAndPunctuation(t *testing.T) {
	a := DedupKey("c1", "Software Engineer - Intern", []string{"London"})
	b := DedupKey("c1", "software engineer intern", []string{"london "})
	if a != b {
		t.Fatal("expected equal keys")
	}
	if a == DedupKey("c1", "software engineer intern", []string{"Manchester"}) {
		t.Fatal("different place must give a different key")
	}
	if len(a) != 64 {
		t.Fatalf("want sha256 hex, got %d chars", len(a))
	}
}

func TestSimHashNearDuplicates(t *testing.T) {
	base := strings.Repeat("We are looking for a curious student to join our platform team in London. ", 8)
	repost := base + "Applications close on 1 December."
	other := strings.Repeat("Our investment banking division offers a ten week summer analyst programme. ", 8)

	if d := Hamming(SimHash(base), SimHash(repost)); d > 3 {
		t.Errorf("repost distance %d, want <= 3", d)
	}
	if d := Hamming(SimHash(base), SimHash(other)); d <= 3 {
		t.Errorf("unrelated distance %d, want > 3", d)
	}
}
