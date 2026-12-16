// Command inject-screenshot-api adds ToHaveScreenshot to the generated
// assertion interfaces. The method is implemented in this module; the upstream
// doc generator does not emit it.
package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	path := "generated-interfaces.go"
	if len(os.Args) == 2 {
		path = os.Args[1]
	}
	src, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "inject screenshot api: %v\n", err)
		os.Exit(1)
	}
	updated, err := inject(string(src))
	if err != nil {
		fmt.Fprintf(os.Stderr, "inject screenshot api: %v\n", err)
		os.Exit(1)
	}
	if updated == string(src) {
		return
	}
	if err := os.WriteFile(path, []byte(updated), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "inject screenshot api: %v\n", err)
		os.Exit(1)
	}
}

func inject(src string) (string, error) {
	var err error
	src, err = insertMethod(src, "LocatorAssertions", locatorMethod)
	if err != nil {
		return "", err
	}
	src, err = insertMethod(src, "PageAssertions", pageMethod)
	if err != nil {
		return "", err
	}
	return src, nil
}

func insertMethod(src, iface, method string) (string, error) {
	header := "type " + iface + " interface {"
	start := strings.Index(src, header)
	if start < 0 {
		return "", fmt.Errorf("could not find %s", iface)
	}
	rest := src[start:]
	closeRel := strings.Index(rest, "\n}\n")
	if closeRel < 0 {
		return "", fmt.Errorf("could not find the end of %s", iface)
	}
	bodyEnd := start + closeRel // index of the newline before '}'
	body := src[start:bodyEnd]
	if strings.Contains(body, "ToHaveScreenshot(") {
		return src, nil
	}
	// bodyEnd points at the newline that precedes the closing brace. Keep that
	// newline, then the new method, then the brace.
	insertAt := bodyEnd + 1
	return src[:insertAt] + method + src[insertAt:], nil
}

const locatorMethod = `
	// Compares a screenshot of the element with a baseline PNG and retries until
	// the images match or the timeout runs out.
	//
	// name is the baseline file ("button.png"). A relative name is stored next to
	// the calling test file, in a "<file>-snapshots" directory, with the browser and
	// GOOS added before the extension ("button-chromium-linux.png"). An absolute
	// name, or SnapshotPath, selects the file directly. An empty name uses the
	// calling function.
	//
	// A missing baseline is written and the assertion passes. UPDATE_SNAPSHOTS=1
	// rewrites an existing baseline; UPDATE_SNAPSHOTS=none fails instead of creating
	// one. UpdateSnapshots on the options overrides the environment. If the test
	// binary defines an -update flag, passing it also rewrites baselines. This
	// package does not register that flag.
	//
	// A mismatch writes "<stem>-expected.png", "<stem>-actual.png" and
	// "<stem>-diff.png" next to the baseline, or under DiffDir. Not() retries until
	// the screenshot differs from the baseline.
	ToHaveScreenshot(name string, options ...LocatorAssertionsToHaveScreenshotOptions) error
`

const pageMethod = `
	// Compares a screenshot of the page with a baseline PNG and retries until the
	// images match or the timeout runs out.
	//
	// name is the baseline file ("landing.png"). A relative name is stored next to
	// the calling test file, in a "<file>-snapshots" directory, with the browser and
	// GOOS added before the extension ("landing-chromium-linux.png"). An absolute
	// name, or SnapshotPath, selects the file directly. An empty name uses the
	// calling function.
	//
	// A missing baseline is written and the assertion passes. UPDATE_SNAPSHOTS=1
	// rewrites an existing baseline; UPDATE_SNAPSHOTS=none fails instead of creating
	// one. UpdateSnapshots on the options overrides the environment. If the test
	// binary defines an -update flag, passing it also rewrites baselines. This
	// package does not register that flag.
	//
	// A mismatch writes "<stem>-expected.png", "<stem>-actual.png" and
	// "<stem>-diff.png" next to the baseline, or under DiffDir. Not() retries until
	// the screenshot differs from the baseline.
	ToHaveScreenshot(name string, options ...PageAssertionsToHaveScreenshotOptions) error
`
