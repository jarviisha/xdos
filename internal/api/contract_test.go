package api

import (
	"os"
	"regexp"
	"strconv"
	"testing"
)

// The console page sends the number it was built with, and the api answers
// with its own; a mismatch tells the operator to reload. That only works
// while the two are changed together, and the failure when they are not is a
// form missing a box — which looks exactly like a working page.
//
// The page's number lives in its build configuration, so this reads it there
// rather than trusting anybody to remember.
func TestTheConsoleBundleIsBuiltAgainstThisContract(t *testing.T) {
	const path = "../../console/vite.config.ts"
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	found := regexp.MustCompile(`(?m)^const CONTRACT = (\d+)`).FindSubmatch(body)
	if found == nil {
		t.Fatalf("%s declares no CONTRACT", path)
	}
	built, err := strconv.Atoi(string(found[1]))
	if err != nil {
		t.Fatalf("CONTRACT in %s: %v", path, err)
	}
	if built != ConsoleContract {
		t.Fatalf("the page is built against contract %d and the api answers %d: bump both in the same commit", built, ConsoleContract)
	}
}
