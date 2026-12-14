package device

import "testing"

func TestIDHex(t *testing.T) {
	cases := map[int64]string{
		0x3a8b1c2d4e5f6071: "3a8b1c2d4e5f6071",
		255:                "ff",
		-1:                 "ffffffffffffffff",
	}
	for in, want := range cases {
		if got := IDHex(in); got != want {
			t.Errorf("IDHex(%d) = %q, want %q", in, got, want)
		}
	}
}
