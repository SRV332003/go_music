package handler

import (
	"reflect"
	"testing"
)

func TestFromPrefixFillsInWhileTyping(t *testing.T) {
	old := suggestAnswers
	defer func() { suggestAnswers = old }()
	suggestAnswers = map[string][]string{
		"ari":        {"arijit singh", "ariana grande", "arijit"},
		"arijit sin": {"never shown"},
	}
	if got, want := fromPrefix("arijit"), []string{"arijit singh"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q (the query itself is left out)", got, want)
	}
	if got := fromPrefix("zz"); got != nil {
		t.Fatalf("no cached prefix: got %q", got)
	}
	if suggestKey("  Arijit   SINGH ") != "arijit singh" {
		t.Fatal("suggestKey should ignore case and spacing")
	}
}
