package location

import (
	"bytes"
	"math"
	"testing"
)

func TestFenceAccuracyAndEncryption(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	f := Fence{id, "Biblioteca", 0, 179.9999, 100}
	for _, test := range []struct {
		lon, accuracy     float64
		inside, confident bool
	}{
		{-179.9999, 5, true, true},
		{179.9999, 100, false, false},
		{179.99895, 20, false, false},
		{179.99, 1, false, true},
		{179.9999, 5000, false, false},
		{math.NaN(), 1, false, false},
	} {
		in, ok := f.Classify(Sample{id, now, 0, test.lon, test.accuracy})
		if in != test.inside || ok != test.confident {
			t.Fatalf("got %v %v", in, ok)
		}
	}
	v, err := NewVault(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	scope := Scope{id, id, id, id}
	data, err := v.SealFence(scope, f)
	if err != nil || bytes.Contains(data, []byte(f.Name)) {
		t.Fatal("plaintext fence")
	}
	if got, err := v.OpenFence(scope, id, data); err != nil || got != f {
		t.Fatal("round trip")
	}
	scope.ConsentID = "22222222-2222-4222-8222-222222222222"
	if _, err := v.OpenFence(scope, id, data); err == nil {
		t.Fatal("wrong grant accepted")
	}
	for _, name := range []string{"", " A", "A\nB", "test\u202e"} {
		f.Name = name
		if f.Valid() {
			t.Fatal("bad name accepted")
		}
	}
}
