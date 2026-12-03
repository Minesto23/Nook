package ui

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/Minesto23/Nook/internal/doctor"
	"github.com/Minesto23/Nook/internal/profile"
)

func TestPrintProfileTable(t *testing.T) {
	var out, errBuf bytes.Buffer
	p := &Printer{Out: &out, Err: &errBuf, Color: false}

	p.PrintProfileTable([]profile.ListEntry{
		{Name: "python", Source: "builtin", Image: "python:3-slim", Description: "Python 3"},
		{Name: "go", Source: "project", Image: "golang:1.22", Description: "Project Go", Shadowed: true},
	})

	text := out.String()
	assert.Contains(t, text, "NAME")
	assert.Contains(t, text, "python")
	assert.Contains(t, text, "go*")
	assert.Contains(t, text, "* shadows a profile")
}

func TestPrintDoctorReport(t *testing.T) {
	var out, errBuf bytes.Buffer
	p := &Printer{Out: &out, Err: &errBuf, Color: false}

	p.PrintDoctorReport([]doctor.Check{
		{Name: "Docker CLI found", Passed: true, Detail: "/usr/bin/docker"},
		{Name: "Docker daemon reachable", Passed: false, Detail: "not running", Hint: "Start Docker"},
	})

	text := out.String()
	assert.Contains(t, text, "[PASS] Docker CLI found")
	assert.Contains(t, text, "[FAIL] Docker daemon reachable")
	assert.Contains(t, text, "hint: Start Docker")
}

func TestPromptYesNo(t *testing.T) {
	var out bytes.Buffer
	assert.True(t, PromptYesNo(strings.NewReader("\n"), &out, "Save?", true))
	assert.False(t, PromptYesNo(strings.NewReader("n\n"), &out, "Save?", true))
	assert.True(t, PromptYesNo(strings.NewReader("yes\n"), &out, "Save?", false))
}
