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

package main

import (
	"bufio"
	"errors"
	"io"
	"os"
	"strings"
)

// input is standard input; tests replace it.
var input io.Reader = os.Stdin

// readSecret reads a password from standard input: its first line.
func (c *cli) readSecret() (string, error) {
	line, err := readLine()
	if err != nil {
		return "", errors.New("no password on standard input")
	}
	return line, nil
}

// lines reads standard input line by line; it is made again when tests
// replace input.
var lines struct {
	r    *bufio.Reader
	from io.Reader
}

// readLine reads a line of standard input without its end.
func readLine() (string, error) {
	if lines.r == nil || lines.from != input {
		lines.r, lines.from = bufio.NewReader(input), input
	}
	line, err := lines.r.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
