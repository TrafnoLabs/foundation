package pdfread

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
)

// packedMost is the most a packed Doc may hold once unpacked.
const packedMost = 256 << 20

// Pack is a Doc made small, to keep in a file or send in a message: where
// each word is takes several times the room of the words.
func (d Doc) Pack() ([]byte, error) {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	if err := json.NewEncoder(z).Encode(d); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Unpack is the Doc that was packed.
func Unpack(packed []byte) (d Doc, err error) {
	z, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return Doc{}, err
	}
	in := &io.LimitedReader{R: z, N: packedMost}
	if err := json.NewDecoder(in).Decode(&d); err != nil {
		if in.N <= 0 {
			err = errors.New("the packed document is too large")
		}
		return Doc{}, err
	}
	return d, nil
}
