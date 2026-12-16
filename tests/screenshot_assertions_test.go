package playwright_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestPageAndLocatorToHaveScreenshot(t *testing.T) {
	BeforeEach(t)
	require.NoError(t, page.SetViewportSize(320, 240))
	require.NoError(t, page.SetContent(`<!DOCTYPE html>
<style>
  html, body { margin: 0; background: #fff; }
  #box { width: 120px; height: 60px; background: #ff0000; }
</style>
<div id="box"></div>`))

	dir := t.TempDir()
	mode := playwright.SnapshotUpdateMissing
	pageOpts := playwright.PageAssertionsToHaveScreenshotOptions{
		SnapshotDir:        &dir,
		OmitPlatformSuffix: playwright.Bool(true),
		Timeout:            playwright.Float(4000),
		UpdateSnapshots:    &mode,
	}
	require.NoError(t, expect.Page(page).ToHaveScreenshot("page.png", pageOpts))
	require.FileExists(t, filepath.Join(dir, "page.png"))

	// A second capture of the same page matches the baseline just written.
	require.NoError(t, expect.Page(page).ToHaveScreenshot("page.png", pageOpts))

	locatorOpts := playwright.LocatorAssertionsToHaveScreenshotOptions{
		SnapshotDir:        &dir,
		OmitPlatformSuffix: playwright.Bool(true),
		Timeout:            playwright.Float(4000),
		UpdateSnapshots:    &mode,
	}
	box := page.Locator("#box")
	require.NoError(t, expect.Locator(box).ToHaveScreenshot("box.png", locatorOpts))
	require.NoError(t, expect.Locator(box).ToHaveScreenshot("box.png", locatorOpts))

	require.NoError(t, page.SetContent(`<!DOCTYPE html>
<style>
  html, body { margin: 0; background: #fff; }
  #box { width: 120px; height: 60px; background: #0000ff; }
</style>
<div id="box"></div>`))

	err := expect.Page(page).ToHaveScreenshot("page.png", pageOpts)
	var mismatch *playwright.ScreenshotMismatchError
	require.ErrorAs(t, err, &mismatch)
	require.Greater(t, mismatch.DiffPixels, 0)
	require.FileExists(t, filepath.Join(dir, "page-expected.png"))
	require.FileExists(t, filepath.Join(dir, "page-actual.png"))
	require.FileExists(t, filepath.Join(dir, "page-diff.png"))

	// The element changed color, so the negated assertion passes.
	require.NoError(t, expect.Locator(page.Locator("#box")).Not().ToHaveScreenshot("box.png", locatorOpts))

	update := playwright.SnapshotUpdateAll
	pageOpts.UpdateSnapshots = &update
	require.NoError(t, expect.Page(page).ToHaveScreenshot("page.png", pageOpts))
	pageOpts.UpdateSnapshots = &mode
	require.NoError(t, expect.Page(page).ToHaveScreenshot("page.png", pageOpts))
	require.NoFileExists(t, filepath.Join(dir, "page-diff.png"))

	none := playwright.SnapshotUpdateNone
	pageOpts.UpdateSnapshots = &none
	err = expect.Page(page).ToHaveScreenshot("missing.png", pageOpts)
	var missing *playwright.ScreenshotBaselineError
	require.ErrorAs(t, err, &missing)
	require.NoFileExists(t, filepath.Join(dir, "missing.png"))
	require.FileExists(t, missing.Actual)

	info, statErr := os.Stat(filepath.Join(dir, "page.png"))
	require.NoError(t, statErr)
	require.False(t, info.IsDir())
}
