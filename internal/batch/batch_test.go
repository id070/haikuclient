package batch

import "testing"

func TestParseBasic(t *testing.T) {
	got := Parse("a@web.de:pw1\r\n\r\n  b@GMX.de : p:w 2 \r\n", nil)
	if len(got) != 2 {
		t.Fatalf("len=%d %+v", len(got), got)
	}
	if g := got[0]; g.N != 1 || g.Email != "a@web.de" || g.Password != "pw1" || g.Status != LineOK {
		t.Errorf("0: %+v", g)
	}
	if g := got[1]; g.N != 3 || g.Email != "b@gmx.de" || g.Password != "p:w 2" || g.Status != LineOK {
		t.Errorf("1: %+v", g)
	}
}

func TestParseSeparators(t *testing.T) {
	got := Parse("a@x.de;pw\na2@x.de\tpw", nil)
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	for _, g := range got {
		if g.Status != LineOK || g.Password != "pw" {
			t.Errorf("%+v", g)
		}
	}
	g := Parse("a@x.de;p:w", nil)[0]
	if g.Password != "p:w" || g.Status != LineOK {
		t.Errorf("%+v", g)
	}
}

func TestParseBOM(t *testing.T) {
	g := Parse("\xef\xbb\xbfa@x.de:pw", nil)[0]
	if g.Email != "a@x.de" || g.Status != LineOK {
		t.Errorf("%+v", g)
	}
}

func TestParseInvalid(t *testing.T) {
	for _, s := range []string{"nope", "a@x.de", "a@x.de:", ":pw", "a b@x.de:pw"} {
		got := Parse(s, nil)
		if len(got) != 1 || got[0].Status != LineInvalid {
			t.Errorf("%q: %+v", s, got)
		}
	}
}

func TestParseDuplicates(t *testing.T) {
	got := Parse("a@x.de:1\nA@x.de:2", nil)
	if got[0].Status != LineOK || got[1].Status != LineDupInList {
		t.Errorf("%+v", got)
	}
	got = Parse("c@x.de:3", []string{"C@x.de"})
	if got[0].Status != LineDupExisting {
		t.Errorf("%+v", got)
	}
}
