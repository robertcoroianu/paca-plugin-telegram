package main

import (
	"os"
	"testing"
)

func manifest(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
