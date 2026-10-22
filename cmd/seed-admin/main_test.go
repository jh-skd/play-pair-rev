package main

import (
	"bytes"
	"io"
	"log/slog"
	"strings"
	"testing"
)

func TestReadPassword(t *testing.T) {
	for _, test := range []struct {
		name  string
		input string
		want  string
		valid bool
	}{
		{name: "newline", input: "long-secret-password\n", want: "long-secret-password", valid: true},
		{name: "crlf", input: "long-secret-password\r\n", want: "long-secret-password", valid: true},
		{name: "eof", input: "long-secret-password", want: "long-secret-password", valid: true},
		{name: "spaces", input: " long-secret-password \n", want: " long-secret-password ", valid: true},
		{name: "empty", input: "\n"},
		{name: "too long", input: strings.Repeat("x", 73) + "\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := readPassword(strings.NewReader(test.input))
			if (err == nil) != test.valid || got != test.want {
				t.Fatalf("readPassword() = %q, %v", got, err)
			}
		})
	}
}

func TestRunRequiresEmailAndActorBeforeReadingPassword(t *testing.T) {
	input := bytes.NewBufferString("long-secret-password\n")
	err := run([]string{"--email", "admin@example.com"}, input, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err == nil || !strings.Contains(err.Error(), "usage:") || input.Len() != len("long-secret-password\n") {
		t.Fatalf("run error = %v, stdin remaining = %q", err, input.String())
	}
}
