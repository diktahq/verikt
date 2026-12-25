package rules

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"unicode/utf16"
	"unicode/utf8"
)

// headSize is how much of a file says whether it is binary.
const headSize = 8000

// readText reads a file as text. text is false for a binary file.
//
// The engine reads files in the same way (sources::read), and a test holds the two to
// each other: a zero byte alone does not make a file binary, UTF-16 is read by its byte
// order mark, and text in an old encoding is read with its odd bytes replaced.
func readText(path string) (data []byte, text bool, err error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = file.Close() }()
	head, err := io.ReadAll(io.LimitReader(file, headSize))
	if err != nil {
		return nil, false, err
	}
	if isBinary(head) {
		return nil, false, nil
	}
	rest, err := io.ReadAll(file)
	if err != nil {
		return nil, false, err
	}
	return decode(append(head, rest...)), true, nil
}

func decode(data []byte) []byte {
	switch {
	case bytes.HasPrefix(data, []byte("\xff\xfe")):
		return decodeUTF16(data[2:], binary.LittleEndian)
	case bytes.HasPrefix(data, []byte("\xfe\xff")):
		return decodeUTF16(data[2:], binary.BigEndian)
	default:
		return bytes.ToValidUTF8(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), []byte("\ufffd"))
	}
}

func decodeUTF16(data []byte, order binary.ByteOrder) []byte {
	units := make([]uint16, 0, len(data)/2)
	for ; len(data) >= 2; data = data[2:] {
		units = append(units, order.Uint16(data))
	}
	return []byte(string(utf16.Decode(units)))
}

// isBinary reports whether the start of a file is that of a binary one: it is no UTF-8
// and holds control characters that no text has. A script is always text.
func isBinary(head []byte) bool {
	if bytes.HasPrefix(head, []byte("%PDF-")) {
		return true
	}
	for _, text := range []string{"#!", "\xff\xfe", "\xfe\xff"} {
		if bytes.HasPrefix(head, []byte(text)) {
			return false
		}
	}
	return !isUTF8(head) && bytes.ContainsFunc(head, func(r rune) bool {
		return r <= 8 || r >= 14 && r <= 26 || r >= 28 && r <= 31
	})
}

// isUTF8 is true as well for text that ends in the middle of a character.
func isUTF8(data []byte) bool {
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		if r == utf8.RuneError && size == 1 {
			return !utf8.FullRune(data)
		}
		data = data[size:]
	}
	return true
}
