package secret

import (
	"bytes"
	"runtime"
	"testing"
)

func TestBoxRoundTrip(t *testing.T) {
	b := New()
	plain := []byte("geheim:1")
	sealed, err := b.Seal(plain)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" && bytes.Equal(sealed, plain) {
		t.Error("sealed equals plain")
	}
	got, err := b.Open(sealed)
	if err != nil || string(got) != "geheim:1" {
		t.Errorf("got %q err %v", got, err)
	}
}
