package ops

import "testing"

func TestCursorRoundTrip(t *testing.T) {
	type key struct {
		ID int64 `json:"id"`
	}
	c, err := EncodeCursor(key{ID: 42})
	if err != nil {
		t.Fatal(err)
	}
	var got key
	ok, err := DecodeCursor(*c, &got)
	if err != nil || !ok || got.ID != 42 {
		t.Fatalf("decode = %+v %v %v", got, ok, err)
	}
	if ok, err := DecodeCursor("", &got); ok || err != nil {
		t.Fatalf("empty = %v %v", ok, err)
	}
	if _, err := DecodeCursor("!!!", &got); err == nil {
		t.Fatal("bad cursor accepted")
	}
}
