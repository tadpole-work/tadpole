package notify

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestLogNotifierWritesEveryItem(t *testing.T) {
	var buf bytes.Buffer
	n := Log{Logger: slog.New(slog.NewTextHandler(&buf, nil))}
	d := Digest{Recipient: "telegram:1", Date: time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC),
		New: []Item{{JobID: "j_new", Title: "Spring Week"}}, ClosingSoon: []Item{{JobID: "j_soon", Title: "Summer Intern"}}}
	if err := n.Send(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"j_new", "j_soon", "new=1", "closingSoon=1"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("log is missing %q:\n%s", want, buf.String())
		}
	}
	if len(d.Items()) != 2 {
		t.Error("Items should list new roles then closing ones")
	}
}

func TestActionValid(t *testing.T) {
	if !ActionNotForMe.Valid() || Action("delete").Valid() {
		t.Error("Valid is wrong")
	}
}
