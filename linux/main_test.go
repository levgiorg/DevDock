package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestTerminalAndCLI(t *testing.T) {
	var out, errs bytes.Buffer
	if err := run([]string{"--version"}, strings.NewReader(""), &out, &errs); err != nil || !strings.Contains(out.String(), "DevDock") {
		t.Fatal(err)
	}
	if err := run([]string{"--help"}, strings.NewReader(""), &out, &errs); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"docker", "stop", "../wrong"}, strings.NewReader(""), &out, &errs); err == nil {
		t.Fatal("invalid identity accepted")
	}
	if err := run([]string{"docker", "stop"}, strings.NewReader(""), &out, &errs); err == nil {
		t.Fatal("missing args accepted")
	}
	if err := run([]string{"extra-arg"}, strings.NewReader(""), &out, &errs); err == nil {
		t.Fatal("unexpected arg accepted")
	}
}
