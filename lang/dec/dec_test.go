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

package dec

import (
	"errors"
	"math/big"
	"strings"
	"testing"
)

func TestArithmetic(t *testing.T) {
	p := func(s string, scale int) Dec {
		d, err := Parse(s, scale)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	for _, c := range []struct {
		got  func() (Dec, error)
		want string
		s    int
	}{
		{func() (Dec, error) { return Add(p("1.25", 2), p("-3.50", 2)) }, "-2.25", 2},
		{func() (Dec, error) { return Mul(p("1.5", 1), p("2.25", 2)) }, "3.375", 3},
		{func() (Dec, error) { return Div(p("10", 0), 0, p("3", 0), 0, 6) }, "3.333333", 6},
		{func() (Dec, error) { return Div(p("2", 0), 0, p("3", 0), 0, 2) }, "0.67", 2},
		{func() (Dec, error) { return Rescale(p("2.345", 3), 3, 2) }, "2.35", 2},
		{func() (Dec, error) { return Rescale(p("-2.345", 3), 3, 2) }, "-2.35", 2},
		{func() (Dec, error) { return Rescale(p("2.344", 3), 3, 2) }, "2.34", 2},
		{func() (Dec, error) { return Mod(p("-7", 0), p("3", 0)) }, "-1", 0},
		{func() (Dec, error) { return p("0.05", 1), nil }, "0.1", 1},
	} {
		d, err := c.got()
		if err != nil || String(d, c.s) != c.want {
			t.Errorf("got %s %v, want %s", String(d, c.s), err, c.want)
		}
	}
	big := p(strings.Repeat("9", 38), 0)
	if _, err := Add(big, p("1", 0)); !errors.Is(err, ErrOverflow) {
		t.Fatalf("overflow: %v", err)
	}
	if _, err := Div(big, 0, Dec{}, 0, 0); !errors.Is(err, ErrDivisionByZero) {
		t.Fatalf("division by zero: %v", err)
	}
	if !Fits(p("999.99", 2), 5, 2) || Fits(p("1000.00", 2), 5, 2) {
		t.Fatal("fits")
	}
	if String(Negate(p("1.50", 2)), 2) != "-1.50" || Cmp(p("-1", 0), p("1", 0)) != -1 {
		t.Fatal("negate or compare")
	}
}

func TestParse(t *testing.T) {
	zeros := strings.Repeat("0", 80)
	for _, c := range []struct {
		in    string
		scale int
		want  string // "" for an error
	}{
		{"+5", 0, "5"},
		{"-0.00", 2, "0.00"},
		{".5", 1, "0.5"},
		{"5.", 0, "5"},
		{"1_000", 0, "1000"},
		{"  12.5 ", 1, "12.5"},
		{"\t-3\n", 0, "-3"},
		{"0", 3, "0.000"},
		{"007", 0, "7"},
		// More decimals than the scale round half away from zero.
		{"1.005", 2, "1.01"},
		{"-1.005", 2, "-1.01"},
		{"1.004", 2, "1.00"},
		{"-1.004", 2, "-1.00"},
		{"0.5", 0, "1"},
		{"-0.5", 0, "-1"},
		{"0.49", 0, "0"},
		{"9.999", 2, "10.00"},
		// Fractions longer than the table of powers of ten.
		{"1." + zeros, 0, "1"},
		{"1." + zeros, 2, "1.00"},
		{"0.5" + zeros, 0, "1"},
		{"-0.5" + zeros, 0, "-1"},
		{"0.4" + strings.Repeat("9", 90), 0, "0"},
		{"12.345" + zeros + "1", 2, "12.35"},
		{"0." + zeros + "5", 2, "0.00"},
		// Digits.
		{strings.Repeat("9", 38), 0, strings.Repeat("9", 38)},
		{strings.Repeat("9", 36) + ".99", 2, strings.Repeat("9", 36) + ".99"},
		{strings.Repeat("9", 39), 0, ""},
		{strings.Repeat("9", 37) + ".9", 0, "1" + strings.Repeat("0", 37)},
		{strings.Repeat("9", 38) + ".9", 0, ""},
		{"1" + zeros, 0, ""},
		// Not a number.
		{"", 0, ""},
		{" ", 0, ""},
		{"-", 0, ""},
		{"+", 0, ""},
		{".", 0, ""},
		{"-.", 0, ""},
		{"1e5", 0, ""},
		{"--5", 0, ""},
		{"+-5", 0, ""},
		{"-+5", 0, ""},
		{"++5", 0, ""},
		{"1.2.3", 0, ""},
		{"1 0", 0, ""},
		{"1,5", 0, ""},
		{"0x10", 0, ""},
		{"١٢", 0, ""},
		{"１", 0, ""},
		{"NaN", 0, ""},
	} {
		d, err := Parse(c.in, c.scale)
		switch {
		case c.want == "" && err == nil:
			t.Errorf("Parse(%q, %d) = %s, want an error", c.in, c.scale, String(d, c.scale))
		case c.want != "" && err != nil:
			t.Errorf("Parse(%q, %d): %v", c.in, c.scale, err)
		case c.want != "" && String(d, c.scale) != c.want:
			t.Errorf("Parse(%q, %d) = %s, want %s", c.in, c.scale, String(d, c.scale), c.want)
		}
	}
}

func TestString(t *testing.T) {
	for _, c := range []struct {
		n     int64
		scale int
		want  string
	}{
		{0, 0, "0"},
		{0, 2, "0.00"},
		{5, 2, "0.05"},
		{-5, 2, "-0.05"},
		{-5, 0, "-5"},
		{123, 1, "12.3"},
		{-123, 3, "-0.123"},
		{100, 2, "1.00"},
	} {
		if got := String(FromInt64(c.n), c.scale); got != c.want {
			t.Errorf("String(%d, %d) = %s, want %s", c.n, c.scale, got, c.want)
		}
	}
}

func TestOperations(t *testing.T) {
	p := func(s string, scale int) Dec {
		t.Helper()
		d, err := Parse(s, scale)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	max := strings.Repeat("9", 38)
	for _, c := range []struct {
		name string
		got  func() (Dec, error)
		want string // "" when err is set
		s    int
		err  error
	}{
		{"div negative dividend", func() (Dec, error) { return Div(p("-10", 0), 0, p("3", 0), 0, 2) }, "-3.33", 2, nil},
		{"div negative divisor", func() (Dec, error) { return Div(p("10", 0), 0, p("-3", 0), 0, 2) }, "-3.33", 2, nil},
		{"div both negative", func() (Dec, error) { return Div(p("-2", 0), 0, p("-3", 0), 0, 2) }, "0.67", 2, nil},
		{"div half up", func() (Dec, error) { return Div(p("1", 0), 0, p("8", 0), 0, 2) }, "0.13", 2, nil},
		{"div half negative", func() (Dec, error) { return Div(p("-1", 0), 0, p("8", 0), 0, 2) }, "-0.13", 2, nil},
		{"div exp below zero", func() (Dec, error) { return Div(p("1.234", 3), 3, p("2", 0), 0, 1) }, "0.6", 1, nil},
		{"div by fraction", func() (Dec, error) { return Div(p("1", 0), 0, p("0.25", 2), 2, 0) }, "4", 0, nil},
		{"div overflow", func() (Dec, error) { return Div(p(max, 0), 0, p("0.1", 1), 1, 0) }, "", 0, ErrOverflow},
		{"div zero", func() (Dec, error) { return Div(p("1", 0), 0, p("0.00", 2), 2, 2) }, "", 0, ErrDivisionByZero},
		{"mod zero", func() (Dec, error) { return Mod(p("1", 0), p("0", 0)) }, "", 0, ErrDivisionByZero},
		{"mod positive", func() (Dec, error) { return Mod(p("7", 0), p("3", 0)) }, "1", 0, nil},
		{"mod negative divisor", func() (Dec, error) { return Mod(p("7", 0), p("-3", 0)) }, "1", 0, nil},
		{"mod both negative", func() (Dec, error) { return Mod(p("-7", 0), p("-3", 0)) }, "-1", 0, nil},
		{"mod fraction", func() (Dec, error) { return Mod(p("-7.5", 1), p("2.0", 1)) }, "-1.5", 1, nil},
		{"sub overflow", func() (Dec, error) { return Sub(Negate(p(max, 0)), p("1", 0)) }, "", 0, ErrOverflow},
		{"add big path", func() (Dec, error) { return Add(p("9223372036854775807", 0), p("1", 0)) }, "9223372036854775808", 0, nil},
		{"sub big path", func() (Dec, error) { return Sub(p("-9223372036854775808", 0), p("1", 0)) }, "-9223372036854775809", 0, nil},
		{"mul overflow", func() (Dec, error) { return Mul(p("1"+strings.Repeat("0", 20), 0), p("1"+strings.Repeat("0", 18), 0)) }, "", 0, ErrOverflow},
		{"mul negative", func() (Dec, error) { return Mul(p("-1.5", 1), p("2", 0)) }, "-3.0", 1, nil},
		{"rescale up", func() (Dec, error) { return Rescale(p("-1.5", 1), 1, 4) }, "-1.5000", 4, nil},
		{"rescale same", func() (Dec, error) { return Rescale(p("1.5", 1), 1, 1) }, "1.5", 1, nil},
		{"rescale half negative", func() (Dec, error) { return Rescale(p("-0.005", 3), 3, 2) }, "-0.01", 2, nil},
		{"rescale up overflow", func() (Dec, error) { return Rescale(p(max, 0), 0, 1) }, "", 0, ErrOverflow},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, err := c.got()
			if c.err != nil {
				if !errors.Is(err, c.err) {
					t.Fatalf("got %s, %v; want %v", String(d, c.s), err, c.err)
				}
				return
			}
			if err != nil || String(d, c.s) != c.want {
				t.Fatalf("got %s, %v; want %s", String(d, c.s), err, c.want)
			}
		})
	}
}

func TestHelpers(t *testing.T) {
	p := func(s string) Dec {
		t.Helper()
		d, err := Parse(s, 0)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	big1 := p("1" + strings.Repeat("0", 30))
	big2 := p("2" + strings.Repeat("0", 30))
	if Cmp(big1, big2) != -1 || Cmp(big2, big1) != 1 || Cmp(big1, big1) != 0 {
		t.Error("Cmp on the big path")
	}
	if Cmp(Negate(big1), p("1")) != -1 || Cmp(p("1"), Negate(big1)) != 1 {
		t.Error("Cmp of mixed sizes")
	}
	if Cmp(p("3"), p("3")) != 0 || Cmp(p("4"), p("3")) != 1 {
		t.Error("Cmp on the fast path")
	}
	if Digits(Dec{}) != 1 || Digits(p("-123")) != 3 || Digits(big1) != 31 {
		t.Error("Digits")
	}
	if !Fits(Dec{}, 0, 0) || !Fits(p("-999"), 3, 0) || Fits(p("-1000"), 3, 0) {
		t.Error("Fits of negative values")
	}
	if !Fits(p(strings.Repeat("9", 38)), 38, 0) {
		t.Error("Fits at the limit")
	}
	limit := new(big.Int).Exp(big.NewInt(10), big.NewInt(38), nil)
	if _, err := FromBig(limit); !errors.Is(err, ErrOverflow) {
		t.Error("FromBig of 10^38")
	}
	if _, err := FromBig(new(big.Int).Neg(limit)); !errors.Is(err, ErrOverflow) {
		t.Error("FromBig of -10^38")
	}
	if _, ok := big1.Int64(); ok {
		t.Error("Int64 out of range")
	}
	if n, ok := p("-9223372036854775808").Int64(); !ok || n != -9223372036854775808 {
		t.Error("Int64 at the limit")
	}
	if _, ok := p("9223372036854775808").Int64(); ok {
		t.Error("Int64 above the limit")
	}
	for _, s := range []string{"0", "1", "-1", strings.Repeat("9", 38), "-" + strings.Repeat("9", 38), "18446744073709551616", "-18446744073709551617"} {
		d := p(s)
		back, err := FromBig(d.Big())
		if err != nil || back != d || d.Big().String() != s {
			t.Errorf("Big/FromBig of %s: %s, %v", s, d.Big(), err)
		}
	}
}

// FuzzParse requires that a formatted number reads back unchanged.
func FuzzParse(f *testing.F) {
	f.Add(int64(0), uint64(0), 0)
	f.Add(int64(-5), uint64(1), 2)
	f.Add(int64(123456789), uint64(99), 38)
	f.Add(int64(-1), uint64(1)<<40, 10)
	f.Fuzz(func(t *testing.T, lo int64, hi uint64, s int) {
		s = ((s % 39) + 39) % 39
		b := new(big.Int).Lsh(new(big.Int).SetUint64(hi%(1<<60)), 64)
		b.Add(b, big.NewInt(lo))
		d, err := FromBig(b)
		if err != nil {
			return
		}
		back, err := Parse(String(d, s), s)
		if err != nil || back != d {
			t.Fatalf("%s with scale %d reads back as %s, %v", b, s, String(back, s), err)
		}
	})
}
