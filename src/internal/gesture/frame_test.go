package gesture

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestFrames(t *testing.T) {
	for _, tc := range []struct {
		format uint32
		data   []byte
		valid  bool
	}{
		{0, []byte{255, 255, 255, 0, 0, 0}, true},
		{1, []byte{255, 128, 0, 128}, true},
		{0, []byte{1}, false}, {1, nil, false}, {2, []byte{1, 2, 3}, false}, {3, []byte{0}, false},
	} {
		var b bytes.Buffer
		binary.Write(&b, binary.LittleEndian, [4]uint32{2, 1, tc.format, uint32(len(tc.data))})
		b.Write(tc.data)
		img, err := ReadFrame(&b)
		if (err == nil) != tc.valid {
			t.Fatalf("format %v: %v", tc, err)
		}
		if tc.valid && !bytes.Equal(img.Pix, []byte{255, 255, 255, 255, 0, 0, 0, 255}) {
			t.Fatal(img.Pix)
		}
	}
}
