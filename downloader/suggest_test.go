package downloader

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestParseSuggest(t *testing.T) {
	body := []byte(`["arijit sin",["arijit singh songs","Arijit Sin","","arijit singh","arijit singh songs","arijit singh sad song"],[],{"google:suggestsubtypes":[]}]`)
	got, err := parseSuggest(body, "arijit sin", 2)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"arijit singh songs", "arijit singh"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	for _, bad := range []string{``, `{}`, `["q"]`, `["q", 3]`, `<html>`} {
		if _, err := parseSuggest([]byte(bad), "q", 5); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
}

func TestSuggestOverHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query().Get("q"); q != "lo-fi & chill" {
			t.Errorf("query sent as %q", q)
		}
		w.Write([]byte(`["lo-fi & chill",["lo-fi & chill beats","lofi chill mix"]]`))
	}))
	defer srv.Close()
	old := suggestURL
	suggestURL = srv.URL + "/?q="
	defer func() { suggestURL = old }()

	got, err := Suggest(context.Background(), "lo-fi & chill", 8)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"lo-fi & chill beats", "lofi chill mix"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Suggest(ctx, "x", 8); err != ErrCanceled {
		t.Fatalf("canceled: got %v, want ErrCanceled", err)
	}
}
