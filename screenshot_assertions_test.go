package playwright

import (
	"bytes"
	"errors"
	"flag"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func init() {
	if flag.Lookup("update") != nil {
		panic("playwright registered -update; tests define that flag themselves")
	}
}

func TestToHaveScreenshotIsAnAssertionMethod(t *testing.T) {
	var page PageAssertions = (*pageAssertionsImpl)(nil)
	var locator LocatorAssertions = (*locatorAssertionsImpl)(nil)
	_ = page.ToHaveScreenshot
	_ = locator.ToHaveScreenshot
}

func TestCompareImagesIdenticalAndThreshold(t *testing.T) {
	base := solidPNG(20, 20, color.RGBA{255, 255, 255, 255})
	changed := paintRect(base, image.Rect(4, 4, 12, 12), color.RGBA{0, 0, 0, 255})

	same, err := comparePNG(base, base, screenshotConfig{}, false)
	require.NoError(t, err)
	require.Equal(t, 0, same.diffPixels)
	require.True(t, same.pass(screenshotConfig{}))

	strict := screenshotConfig{Threshold: Float(0)}
	diff, err := comparePNG(changed, base, strict, true)
	require.NoError(t, err)
	require.False(t, diff.sizeMismatch)
	require.Greater(t, diff.diffPixels, 0)
	require.NotNil(t, diff.diff)
	require.False(t, diff.pass(strict))

	loose := screenshotConfig{Threshold: Float(1)}
	ignored, err := comparePNG(changed, base, loose, false)
	require.NoError(t, err)
	require.Equal(t, 0, ignored.diffPixels)
	require.True(t, ignored.pass(loose))
}

func TestCompareImagesTolerances(t *testing.T) {
	base := solidPNG(20, 20, color.RGBA{255, 255, 255, 255})
	changed := paintRect(base, image.Rect(4, 4, 12, 12), color.RGBA{0, 0, 0, 255})
	strict := screenshotConfig{Threshold: Float(0)}
	diff, err := comparePNG(changed, base, strict, false)
	require.NoError(t, err)
	n := diff.diffPixels
	require.Greater(t, n, 1)

	withinPixels := strict
	withinPixels.MaxDiffPixels = Int(n)
	ok, err := comparePNG(changed, base, withinPixels, false)
	require.NoError(t, err)
	require.True(t, ok.pass(withinPixels))

	tooFew := strict
	tooFew.MaxDiffPixels = Int(n - 1)
	bad, err := comparePNG(changed, base, tooFew, false)
	require.NoError(t, err)
	require.False(t, bad.pass(tooFew))

	ratio := float64(n) / float64(diff.total)
	withinRatio := strict
	withinRatio.MaxDiffPixelRatio = Float(ratio)
	ok, err = comparePNG(changed, base, withinRatio, false)
	require.NoError(t, err)
	require.True(t, ok.pass(withinRatio))

	tooSmall := strict
	tooSmall.MaxDiffPixelRatio = Float(ratio / 2)
	bad, err = comparePNG(changed, base, tooSmall, false)
	require.NoError(t, err)
	require.False(t, bad.pass(tooSmall))

	// Both limits apply. A generous pixel cap does not override a tight ratio.
	both := strict
	both.MaxDiffPixels = Int(n * 2)
	both.MaxDiffPixelRatio = Float(ratio / 2)
	bad, err = comparePNG(changed, base, both, false)
	require.NoError(t, err)
	require.False(t, bad.pass(both))

	both.MaxDiffPixels = Int(n - 1)
	both.MaxDiffPixelRatio = Float(1)
	bad, err = comparePNG(changed, base, both, false)
	require.NoError(t, err)
	require.False(t, bad.pass(both))
}

func TestCompareImagesSizeMismatch(t *testing.T) {
	cmp, err := comparePNG(solidPNG(2, 2, color.RGBA{255, 0, 0, 255}), solidPNG(3, 2, color.RGBA{255, 0, 0, 255}), screenshotConfig{}, true)
	require.NoError(t, err)
	require.True(t, cmp.sizeMismatch)
	require.Equal(t, 2, cmp.actualW)
	require.Equal(t, 3, cmp.expectedW)
	require.Nil(t, cmp.diff)
	require.False(t, cmp.pass(screenshotConfig{}))
}

func TestCompareImagesRejectsNonPNG(t *testing.T) {
	_, err := comparePNG([]byte("not a png"), solidPNG(1, 1, color.RGBA{0, 0, 0, 255}), screenshotConfig{}, false)
	require.Error(t, err)
}

func TestResolveSnapshotPath(t *testing.T) {
	dir := t.TempDir()
	cfg := screenshotConfig{
		callerFile: filepath.Join(dir, "page_test.go"),
		callerFunc: "TestLanding",
		goos:       "linux",
	}

	path, err := resolveSnapshotPath("box.png", "chromium", cfg)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(dir, "page-snapshots", "box-chromium-linux.png"), path)

	path, err = resolveSnapshotPath("nested/box", "chromium", cfg)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(dir, "page-snapshots", "nested", "box-chromium-linux.png"), path)

	path, err = resolveSnapshotPath("box.png", "", cfg)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(dir, "page-snapshots", "box-linux.png"), path)

	cfg.Platform = String("checkout/ci")
	path, err = resolveSnapshotPath("box.png", "chromium", cfg)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(dir, "page-snapshots", "box-checkout-ci.png"), path)
	cfg.Platform = nil

	cfg.OmitPlatformSuffix = Bool(true)
	path, err = resolveSnapshotPath("", "chromium", cfg)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(dir, "page-snapshots", "TestLanding.png"), path)

	custom := filepath.Join(dir, "exact.png")
	cfg.SnapshotPath = &custom
	path, err = resolveSnapshotPath("ignored.png", "chromium", cfg)
	require.NoError(t, err)
	require.Equal(t, custom, path)
	cfg.SnapshotPath = nil

	snapDir := filepath.Join(dir, "snaps")
	cfg.SnapshotDir = &snapDir
	path, err = resolveSnapshotPath("box.png", "chromium", cfg)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(snapDir, "box.png"), path)

	_, err = resolveSnapshotPath("../secret.png", "chromium", cfg)
	require.Error(t, err)
	_, err = resolveSnapshotPath("box.jpg", "chromium", cfg)
	require.Error(t, err)

	cfg.SnapshotDir = nil
	cfg.callerFile = ""
	cfg.callerFunc = ""
	cfg.OmitPlatformSuffix = nil
	_, err = resolveSnapshotPath("box.png", "chromium", cfg)
	require.Error(t, err)
	_, err = resolveSnapshotPath("", "chromium", cfg)
	require.Error(t, err)

	empty := ""
	cfg.SnapshotPath = &empty
	_, err = resolveSnapshotPath("box.png", "chromium", cfg)
	require.Error(t, err)
}

func TestParseUpdateEnv(t *testing.T) {
	cases := []struct {
		in      string
		want    SnapshotUpdate
		wantErr bool
	}{
		{in: "", want: SnapshotUpdateMissing},
		{in: "missing", want: SnapshotUpdateMissing},
		{in: "1", want: SnapshotUpdateAll},
		{in: "true", want: SnapshotUpdateAll},
		{in: " ALL ", want: SnapshotUpdateAll},
		{in: "changed", want: SnapshotUpdateAll},
		{in: "0", want: SnapshotUpdateNone},
		{in: "false", want: SnapshotUpdateNone},
		{in: "none", want: SnapshotUpdateNone},
		{in: "yes", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got, err := parseUpdateEnv(tc.in)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestResolveUpdateModeFlagAndOption(t *testing.T) {
	t.Setenv(updateSnapshotsEnv, "none")
	if flag.Lookup("update") == nil {
		flag.Bool("update", false, "rewrite screenshot baselines")
	}
	require.NoError(t, flag.Set("update", "true"))
	t.Cleanup(func() { _ = flag.Set("update", "false") })

	mode, err := resolveUpdateMode(nil)
	require.NoError(t, err)
	require.Equal(t, SnapshotUpdateAll, mode)

	chosen := SnapshotUpdateNone
	mode, err = resolveUpdateMode(&chosen)
	require.NoError(t, err)
	require.Equal(t, SnapshotUpdateNone, mode)

	bad := SnapshotUpdate("sometimes")
	_, err = resolveUpdateMode(&bad)
	require.Error(t, err)
}

func TestScreenshotOptionsDefaults(t *testing.T) {
	style := "body{margin:0}"
	clip := &Rect{X: 1, Y: 2, Width: 3, Height: 4}
	pageOpts := pageScreenshotOptions(screenshotConfig{
		Clip:     clip,
		FullPage: Bool(true),
		Style:    &style,
	}, Float(25), &style)
	require.Equal(t, ScreenshotAnimationsDisabled, pageOpts.Animations)
	require.Equal(t, ScreenshotCaretHide, pageOpts.Caret)
	require.Equal(t, ScreenshotTypePng, pageOpts.Type)
	require.Equal(t, clip, pageOpts.Clip)
	require.NotNil(t, pageOpts.FullPage)
	require.True(t, *pageOpts.FullPage)
	require.Equal(t, style, *pageOpts.Style)
	require.Equal(t, 25.0, *pageOpts.Timeout)

	pageOpts = pageScreenshotOptions(screenshotConfig{
		Animations: ScreenshotAnimationsAllow,
		Caret:      ScreenshotCaretInitial,
	}, nil, nil)
	require.Equal(t, ScreenshotAnimationsAllow, pageOpts.Animations)
	require.Equal(t, ScreenshotCaretInitial, pageOpts.Caret)

	locatorOpts := locatorScreenshotOptions(screenshotConfig{MaskColor: String("#000")}, nil, nil)
	require.Equal(t, ScreenshotAnimationsDisabled, locatorOpts.Animations)
	require.Equal(t, "#000", *locatorOpts.MaskColor)
	require.Equal(t, ScreenshotTypePng, locatorOpts.Type)
}

func TestToHaveScreenshotWritesMissingBaseline(t *testing.T) {
	dir := t.TempDir()
	cfg := baseShotCfg(dir)
	pngBytes := solidPNG(4, 4, color.RGBA{255, 0, 0, 255})
	cap := &scriptedShots{shots: [][]byte{pngBytes, pngBytes}}
	cfg.Timeout = Float(1000)
	cfg.poll = 100 * time.Millisecond
	cfg = useClock(cfg)

	err := runScreenshotAssertion(false, "box.png", "chromium", cfg, cap.call)
	require.NoError(t, err)
	require.Equal(t, 2, cap.calls)
	got, err := os.ReadFile(filepath.Join(dir, "example-snapshots", "box.png"))
	require.NoError(t, err)
	require.Equal(t, pngBytes, got)

	cap.shots = [][]byte{pngBytes}
	cap.calls = 0
	cfg.Timeout = Float(0)
	err = runScreenshotAssertion(false, "box.png", "chromium", cfg, cap.call)
	require.NoError(t, err)
	require.Equal(t, 1, cap.calls)
	_, statErr := os.Stat(filepath.Join(dir, "example-snapshots", "box-expected.png"))
	require.True(t, os.IsNotExist(statErr))
}

func TestToHaveScreenshotMismatchWritesArtifacts(t *testing.T) {
	dir := t.TempDir()
	cfg := baseShotCfg(dir)
	expected := solidPNG(6, 4, color.RGBA{0, 0, 255, 255})
	actual := solidPNG(6, 4, color.RGBA{255, 0, 0, 255})
	baseline := filepath.Join(dir, "example-snapshots", "box.png")
	require.NoError(t, writeFileAtomic(baseline, expected))

	diffDir := filepath.Join(dir, "diffs")
	cfg.DiffDir = &diffDir
	cap := &scriptedShots{shots: [][]byte{actual}}
	err := runScreenshotAssertion(false, "box.png", "chromium", cfg, cap.call)
	var mismatch *ScreenshotMismatchError
	require.ErrorAs(t, err, &mismatch)
	require.Equal(t, baseline, mismatch.Baseline)
	require.Greater(t, mismatch.DiffPixels, 0)
	require.Equal(t, 6*4, mismatch.TotalPixels)
	require.FileExists(t, filepath.Join(diffDir, "box-expected.png"))
	require.FileExists(t, filepath.Join(diffDir, "box-actual.png"))
	require.FileExists(t, filepath.Join(diffDir, "box-diff.png"))
	require.Equal(t, filepath.Join(diffDir, "box-diff.png"), mismatch.Diff)

	diffPNG, err := os.ReadFile(mismatch.Diff)
	require.NoError(t, err)
	img, err := png.Decode(bytes.NewReader(diffPNG))
	require.NoError(t, err)
	require.Equal(t, image.Pt(6, 4), img.Bounds().Size())

	// The baseline itself stays put, and a later match removes the artifacts.
	kept, err := os.ReadFile(baseline)
	require.NoError(t, err)
	require.Equal(t, expected, kept)

	cap.shots = [][]byte{expected}
	cap.calls = 0
	err = runScreenshotAssertion(false, "box.png", "chromium", cfg, cap.call)
	require.NoError(t, err)
	require.NoFileExists(t, filepath.Join(diffDir, "box-diff.png"))
	require.NoFileExists(t, filepath.Join(diffDir, "box-actual.png"))
	require.NoFileExists(t, filepath.Join(diffDir, "box-expected.png"))
}

func TestToHaveScreenshotSizeMismatch(t *testing.T) {
	dir := t.TempDir()
	cfg := baseShotCfg(dir)
	baseline := filepath.Join(dir, "example-snapshots", "box.png")
	require.NoError(t, writeFileAtomic(baseline, solidPNG(2, 2, color.RGBA{0, 0, 0, 255})))
	cap := &scriptedShots{shots: [][]byte{solidPNG(3, 2, color.RGBA{0, 0, 0, 255})}}
	err := runScreenshotAssertion(false, "box.png", "chromium", cfg, cap.call)
	var mismatch *ScreenshotMismatchError
	require.ErrorAs(t, err, &mismatch)
	require.Equal(t, 2, mismatch.ExpectedWidth)
	require.Equal(t, 3, mismatch.ActualWidth)
	require.Empty(t, mismatch.Diff)
	require.FileExists(t, filepath.Join(dir, "example-snapshots", "box-actual.png"))
	require.NoFileExists(t, filepath.Join(dir, "example-snapshots", "box-diff.png"))
	require.Contains(t, err.Error(), "expected 2x2, got 3x2")
}

func TestToHaveScreenshotMissingBaselineNone(t *testing.T) {
	dir := t.TempDir()
	cfg := baseShotCfg(dir)
	mode := SnapshotUpdateNone
	cfg.UpdateSnapshots = &mode
	pngBytes := solidPNG(2, 2, color.RGBA{1, 2, 3, 255})
	cap := &scriptedShots{shots: [][]byte{pngBytes}}
	err := runScreenshotAssertion(false, "box.png", "chromium", cfg, cap.call)
	var missing *ScreenshotBaselineError
	require.ErrorAs(t, err, &missing)
	require.Equal(t, filepath.Join(dir, "example-snapshots", "box.png"), missing.Path)
	require.NoFileExists(t, missing.Path)
	got, readErr := os.ReadFile(missing.Actual)
	require.NoError(t, readErr)
	require.Equal(t, pngBytes, got)
}

func TestToHaveScreenshotUpdateRewritesBaseline(t *testing.T) {
	dir := t.TempDir()
	cfg := baseShotCfg(dir)
	mode := SnapshotUpdateAll
	cfg.UpdateSnapshots = &mode
	cfg.Timeout = Float(1000)
	cfg.poll = 100 * time.Millisecond
	cfg = useClock(cfg)

	red := solidPNG(3, 3, color.RGBA{255, 0, 0, 255})
	blue := solidPNG(3, 3, color.RGBA{0, 0, 255, 255})
	baseline := filepath.Join(dir, "example-snapshots", "box.png")
	require.NoError(t, writeFileAtomic(baseline, red))

	// red, blue, blue: the baseline becomes the first stable pair, which is blue.
	cap := &scriptedShots{shots: [][]byte{red, blue, blue}}
	err := runScreenshotAssertion(false, "box.png", "chromium", cfg, cap.call)
	require.NoError(t, err)
	got, err := os.ReadFile(baseline)
	require.NoError(t, err)
	require.Equal(t, blue, got)
	require.Equal(t, 3, cap.calls)
}

func TestToHaveScreenshotUpdateWritesLastFrameAtTimeout(t *testing.T) {
	dir := t.TempDir()
	cfg := baseShotCfg(dir)
	mode := SnapshotUpdateAll
	cfg.UpdateSnapshots = &mode
	cfg.Timeout = Float(150)
	cfg.poll = 100 * time.Millisecond
	cfg = useClock(cfg)

	red := solidPNG(2, 2, color.RGBA{255, 0, 0, 255})
	blue := solidPNG(2, 2, color.RGBA{0, 0, 255, 255})
	green := solidPNG(2, 2, color.RGBA{0, 255, 0, 255})
	cap := &scriptedShots{shots: [][]byte{red, blue, green}}
	err := runScreenshotAssertion(false, "box.png", "chromium", cfg, cap.call)
	require.NoError(t, err)
	got, err := os.ReadFile(filepath.Join(dir, "example-snapshots", "box.png"))
	require.NoError(t, err)
	require.Equal(t, blue, got)
	require.Equal(t, 2, cap.calls)
}

func TestToHaveScreenshotRetriesUntilMatch(t *testing.T) {
	dir := t.TempDir()
	cfg := baseShotCfg(dir)
	cfg.Timeout = Float(500)
	cfg.poll = 100 * time.Millisecond
	cfg = useClock(cfg)
	blue := solidPNG(2, 2, color.RGBA{0, 0, 255, 255})
	red := solidPNG(2, 2, color.RGBA{255, 0, 0, 255})
	require.NoError(t, writeFileAtomic(filepath.Join(dir, "example-snapshots", "box.png"), blue))
	cap := &scriptedShots{shots: [][]byte{red, red, blue}}
	err := runScreenshotAssertion(false, "box.png", "chromium", cfg, cap.call)
	require.NoError(t, err)
	require.Equal(t, 3, cap.calls)
	require.NoFileExists(t, filepath.Join(dir, "example-snapshots", "box-diff.png"))
}

func TestToHaveScreenshotNot(t *testing.T) {
	dir := t.TempDir()
	cfg := baseShotCfg(dir)
	red := solidPNG(2, 2, color.RGBA{255, 0, 0, 255})
	blue := solidPNG(2, 2, color.RGBA{0, 0, 255, 255})
	baseline := filepath.Join(dir, "example-snapshots", "box.png")
	require.NoError(t, writeFileAtomic(baseline, red))

	err := runScreenshotAssertion(true, "box.png", "chromium", cfg, (&scriptedShots{shots: [][]byte{blue}}).call)
	require.NoError(t, err)

	cfg.Timeout = Float(200)
	cfg.poll = 100 * time.Millisecond
	cfg = useClock(cfg)
	cap := &scriptedShots{shots: [][]byte{red}}
	err = runScreenshotAssertion(true, "box.png", "chromium", cfg, cap.call)
	require.Error(t, err)
	require.Contains(t, err.Error(), "expected it not to")
	require.Greater(t, cap.calls, 1)

	mode := SnapshotUpdateAll
	cfg.UpdateSnapshots = &mode
	err = runScreenshotAssertion(true, "box.png", "chromium", cfg, cap.call)
	require.EqualError(t, err, "cannot update a screenshot baseline with Not()")

	mode = SnapshotUpdateMissing
	cfg.UpdateSnapshots = &mode
	cfg.Timeout = Float(0)
	require.NoError(t, os.Remove(baseline))
	err = runScreenshotAssertion(true, "box.png", "chromium", cfg, (&scriptedShots{shots: [][]byte{red}}).call)
	require.ErrorAs(t, err, new(*ScreenshotBaselineError))
}

func TestToHaveScreenshotRetriesCaptureErrors(t *testing.T) {
	dir := t.TempDir()
	cfg := baseShotCfg(dir)
	cfg.Timeout = Float(300)
	cfg.poll = 100 * time.Millisecond
	cfg = useClock(cfg)
	pngBytes := solidPNG(2, 2, color.RGBA{9, 9, 9, 255})
	require.NoError(t, writeFileAtomic(filepath.Join(dir, "example-snapshots", "box.png"), pngBytes))
	cap := &scriptedShots{
		shots: [][]byte{pngBytes},
		errAt: map[int]error{1: errors.New("detached")},
	}
	err := runScreenshotAssertion(false, "box.png", "chromium", cfg, cap.call)
	require.NoError(t, err)
	require.GreaterOrEqual(t, cap.calls, 2)

	cap = &scriptedShots{errAt: map[int]error{1: errors.New("still detached")}}
	cfg.Timeout = Float(0)
	err = runScreenshotAssertion(false, "box.png", "chromium", cfg, cap.call)
	require.EqualError(t, err, "still detached")
}

func TestToHaveScreenshotStylePathAndInvalidOptions(t *testing.T) {
	dir := t.TempDir()
	css := filepath.Join(dir, "hide.css")
	require.NoError(t, os.WriteFile(css, []byte("div{opacity:0}"), 0o644))
	cfg := baseShotCfg(dir)
	cfg.Style = String("body{margin:0}")
	cfg.StylePath = []string{css}
	pngBytes := solidPNG(2, 2, color.RGBA{4, 4, 4, 255})
	cap := &scriptedShots{shots: [][]byte{pngBytes, pngBytes}}
	cfg.Timeout = Float(500)
	cfg.poll = 100 * time.Millisecond
	cfg = useClock(cfg)
	err := runScreenshotAssertion(false, "box.png", "chromium", cfg, cap.call)
	require.NoError(t, err)
	require.NotNil(t, cap.style)
	require.Equal(t, "body{margin:0}\ndiv{opacity:0}", *cap.style)

	cfg.StylePath = []string{filepath.Join(dir, "missing.css")}
	err = runScreenshotAssertion(false, "box.png", "chromium", cfg, cap.call)
	require.Error(t, err)
	require.Contains(t, err.Error(), "missing.css")

	cfg.StylePath = nil
	cfg.Threshold = Float(2)
	err = runScreenshotAssertion(false, "box.png", "chromium", cfg, cap.call)
	require.Error(t, err)
	cfg.Threshold = nil
	cfg.MaxDiffPixels = Int(-1)
	err = runScreenshotAssertion(false, "box.png", "chromium", cfg, cap.call)
	require.Error(t, err)
	cfg.MaxDiffPixels = nil
	cfg.MaxDiffPixelRatio = Float(-0.1)
	err = runScreenshotAssertion(false, "box.png", "chromium", cfg, cap.call)
	require.Error(t, err)
	cfg.MaxDiffPixelRatio = nil
	cfg.Timeout = Float(-5)
	err = runScreenshotAssertion(false, "box.png", "chromium", cfg, cap.call)
	require.Error(t, err)
}

func TestToHaveScreenshotRejectsDirectoryBaseline(t *testing.T) {
	dir := t.TempDir()
	cfg := baseShotCfg(dir)
	baseline := filepath.Join(dir, "example-snapshots", "box.png")
	require.NoError(t, os.MkdirAll(baseline, 0o755))
	cap := &scriptedShots{shots: [][]byte{solidPNG(1, 1, color.RGBA{0, 0, 0, 255})}}
	err := runScreenshotAssertion(false, "box.png", "chromium", cfg, cap.call)
	require.Error(t, err)
	require.Contains(t, err.Error(), "directory")
}

func TestPageOptionsConfigCopiesClip(t *testing.T) {
	clip := &Rect{Width: 8, Height: 9}
	mode := SnapshotUpdateNone
	cfg := PageAssertionsToHaveScreenshotOptions{
		Clip:            clip,
		FullPage:        Bool(true),
		MaxDiffPixels:   Int(4),
		UpdateSnapshots: &mode,
		StylePath:       []string{"a.css"},
	}.config()
	require.Equal(t, clip, cfg.Clip)
	require.NotNil(t, cfg.FullPage)
	require.True(t, *cfg.FullPage)
	require.Equal(t, 4, *cfg.MaxDiffPixels)
	require.Equal(t, SnapshotUpdateNone, *cfg.UpdateSnapshots)
	require.Equal(t, []string{"a.css"}, cfg.StylePath)

	locatorCfg := LocatorAssertionsToHaveScreenshotOptions{MaskColor: String("#fff")}.config()
	require.Nil(t, locatorCfg.Clip)
	require.Nil(t, locatorCfg.FullPage)
	require.Equal(t, "#fff", *locatorCfg.MaskColor)
}

type scriptedShots struct {
	shots [][]byte
	errAt map[int]error
	calls int
	style *string
}

func (s *scriptedShots) call(timeout *float64, style *string) ([]byte, error) {
	s.calls++
	s.style = style
	if err, ok := s.errAt[s.calls]; ok {
		return nil, err
	}
	if len(s.shots) == 0 {
		return nil, errors.New("no screenshot")
	}
	idx := s.calls - 1
	if idx >= len(s.shots) {
		idx = len(s.shots) - 1
	}
	return s.shots[idx], nil
}

type fakeClock struct {
	t time.Time
}

func (c *fakeClock) Now() time.Time { return c.t }

func (c *fakeClock) Sleep(d time.Duration) { c.t = c.t.Add(d) }

func useClock(cfg screenshotConfig) screenshotConfig {
	clk := &fakeClock{t: time.Unix(0, 0)}
	cfg.nowFn = clk.Now
	cfg.sleepFn = clk.Sleep
	return cfg
}

func baseShotCfg(dir string) screenshotConfig {
	mode := SnapshotUpdateMissing
	return screenshotConfig{
		UpdateSnapshots:    &mode,
		callerFile:         filepath.Join(dir, "example_test.go"),
		callerFunc:         "TestExample",
		goos:               "linux",
		Timeout:            Float(0),
		OmitPlatformSuffix: Bool(true),
	}
}

func solidPNG(w, h int, c color.RGBA) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: c}, image.Point{}, draw.Src)
	return mustPNG(img)
}

func paintRect(raw []byte, r image.Rectangle, c color.RGBA) []byte {
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		panic(err)
	}
	dst := image.NewRGBA(image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy()))
	draw.Draw(dst, dst.Bounds(), img, img.Bounds().Min, draw.Src)
	draw.Draw(dst, r, &image.Uniform{C: c}, image.Point{}, draw.Src)
	return mustPNG(dst)
}

func mustPNG(img image.Image) []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}
