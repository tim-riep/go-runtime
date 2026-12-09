// Copyright 2026 The go-runtime Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package model

import (
	"errors"
	"unicode/utf8"
)

// ErrLoneSurrogate is returned by CheckJSONText for a JSON string with an
// escape of a UTF-16 surrogate that is not part of a valid pair, such as
// "\ud800".
var ErrLoneSurrogate = errors.New("value contains a lone surrogate escape, which is not a character")

// CheckJSONText reports whether the strings of a JSON text can be decoded
// without loss: raw must be valid UTF-8 (ErrInvalidUTF8), and every \u
// escape of a high surrogate (D800 to DBFF) must be followed by an escape
// of a low surrogate (DC00 to DFFF), and no low surrogate may stand alone
// (ErrLoneSurrogate). encoding/json replaces both with U+FFFD, so the
// decoded value would not be the one that was sent. It does not check the
// JSON syntax and is safe on malformed input.
func CheckJSONText(raw []byte) error {
	if !utf8.Valid(raw) {
		return ErrInvalidUTF8
	}
	inString := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if !inString {
			if c == '"' {
				inString = true
			}
			continue
		}
		switch c {
		case '"':
			inString = false
		case '\\':
			if i+1 >= len(raw) {
				return nil
			}
			if raw[i+1] != 'u' {
				i++
				continue
			}
			r, ok := hex4(raw, i+2)
			if !ok {
				i++
				continue
			}
			i += 5
			switch {
			case r >= 0xDC00 && r <= 0xDFFF:
				return ErrLoneSurrogate
			case r >= 0xD800 && r <= 0xDBFF:
				if i+2 >= len(raw) || raw[i+1] != '\\' || raw[i+2] != 'u' {
					return ErrLoneSurrogate
				}
				lo, ok := hex4(raw, i+3)
				if !ok || lo < 0xDC00 || lo > 0xDFFF {
					return ErrLoneSurrogate
				}
				i += 6
			}
		}
	}
	return nil
}

// hex4 parses four hexadecimal digits at raw[i:].
func hex4(raw []byte, i int) (rune, bool) {
	if i+4 > len(raw) {
		return 0, false
	}
	var r rune
	for _, c := range raw[i : i+4] {
		switch {
		case c >= '0' && c <= '9':
			r = r<<4 | rune(c-'0')
		case c >= 'a' && c <= 'f':
			r = r<<4 | rune(c-'a'+10)
		case c >= 'A' && c <= 'F':
			r = r<<4 | rune(c-'A'+10)
		default:
			return 0, false
		}
	}
	return r, true
}
