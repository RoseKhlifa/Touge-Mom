package main

import (
	"fmt"
	"os"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestRegistryZeroReadsOnlyAZero(t *testing.T) {
	path := fmt.Sprintf(`Software\TougeMomTest%d`, os.Getpid())
	k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = registry.DeleteKey(registry.CURRENT_USER, path) })
	for name, value := range map[string]uint32{"Off": 0, "On": 1} {
		if err := k.SetDWordValue(name, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := k.SetStringValue("Text", "0"); err != nil {
		t.Fatal(err)
	}
	k.Close()
	for name, want := range map[string]bool{"Off": true, "On": false, "Text": false, "Missing": false} {
		if got := registryZero(path, name); got != want {
			t.Errorf("%s: got %v", name, got)
		}
	}
	if registryZero(path+`\Missing`, "Off") {
		t.Error("a missing key reads as 0")
	}
}
