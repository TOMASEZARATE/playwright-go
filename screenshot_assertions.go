package playwright

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/orisano/pixelmatch"
)

const (
	// updateSnapshotsEnv rewrites or creates screenshot baselines when set.
	// Accepted values: "missing" (default when unset), "all"/"1"/"true",
	// "none"/"0"/"false". "changed" is treated as "all".
	updateSnapshotsEnv = "UPDATE_SNAPSHOTS"

	// defaultScreenshotThreshold matches Playwright's toHaveScreenshot default.
	defaultScreenshotThreshold = 0.2

	// screenshotAssertInterval is how long ToHaveScreenshot waits between captures.
	screenshotAssertInterval = 100 * time.Millisecond

	// minFinalShotTimeout gives the last capture enough time to finish when the
	// assertion budget is almost spent.
	minFinalShotTimeout = 500 * time.Millisecond
)

// SnapshotUpdate controls whether ToHaveScreenshot writes baseline images.
type SnapshotUpdate string

const (
	// SnapshotUpdateMissing writes a baseline that is not on disk yet and
	// compares against it afterwards. This is the default.
	SnapshotUpdateMissing SnapshotUpdate = "missing"
	// SnapshotUpdateAll replaces the baseline with the current screenshot.
	SnapshotUpdateAll SnapshotUpdate = "all"
	// SnapshotUpdateNone never writes a baseline. A missing file fails the assertion.
	SnapshotUpdateNone SnapshotUpdate = "none"
)

// ScreenshotMismatchError is returned when a screenshot still does not match
// its baseline at the end of the timeout. Expected, Actual and Diff are files
// written for inspection. Diff is empty when the two images differ in size.
type ScreenshotMismatchError struct {
	Baseline       string
	Expected       string
	Actual         string
	Diff           string
	DiffPixels     int
	TotalPixels    int
	ExpectedWidth  int
	ExpectedHeight int
	ActualWidth    int
	ActualHeight   int
}

func (e *ScreenshotMismatchError) Error() string {
	if e.ExpectedWidth != e.ActualWidth || e.ExpectedHeight != e.ActualHeight {
		return fmt.Sprintf("screenshot %s expected %dx%d, got %dx%d\nexpected: %s\nactual: %s",
			e.Baseline, e.ExpectedWidth, e.ExpectedHeight, e.ActualWidth, e.ActualHeight, e.Expected, e.Actual)
	}
	ratio := 0.0
	if e.TotalPixels > 0 {
		ratio = float64(e.DiffPixels) / float64(e.TotalPixels)
	}
	msg := fmt.Sprintf("screenshot %s differs by %d pixels (%.4f of %d)", e.Baseline, e.DiffPixels, ratio, e.TotalPixels)
	if e.Expected != "" {
		msg += "\nexpected: " + e.Expected + "\nactual: " + e.Actual
		if e.Diff != "" {
			msg += "\ndiff: " + e.Diff
		}
	}
	return msg
}

// ScreenshotBaselineError is returned when the baseline does not exist and
// update mode is SnapshotUpdateNone.
type ScreenshotBaselineError struct {
	Path   string
	Actual string
}

func (e *ScreenshotBaselineError) Error() string {
	msg := fmt.Sprintf("screenshot baseline %s does not exist", e.Path)
	if e.Actual != "" {
		msg += "\nactual: " + e.Actual
	}
	return msg + "\nset UPDATE_SNAPSHOTS=1 to write it"
}

// PageAssertionsToHaveScreenshotOptions configures Expect(page).ToHaveScreenshot.
type PageAssertionsToHaveScreenshotOptions struct {
	// When set to "disabled", stops CSS animations, CSS transitions and Web
	// Animations before the screenshot. Defaults to "disabled".
	Animations *ScreenshotAnimations
	// When set to "hide", the text caret is not drawn. Defaults to "hide".
	Caret *ScreenshotCaret
	// Clip restricts the screenshot to a rectangle in CSS pixels.
	Clip *Rect
	// FullPage captures the full scrollable page instead of the viewport.
	FullPage *bool
	// Mask is painted over with MaskColor (default pink) before the screenshot.
	Mask []Locator
	// MaskColor is a CSS color for Mask. Defaults to pink "#FF00FF".
	MaskColor *string
	// OmitBackground hides the default white background so the PNG can be transparent.
	OmitBackground *bool
	// Scale is "css" or "device". Defaults to the screenshot default ("device").
	Scale *ScreenshotScale
	// Style is CSS applied while taking the screenshot. StylePath files are appended after it.
	Style *string
	// StylePath lists CSS files applied while taking the screenshot.
	StylePath []string
	// Timeout is the total time to retry, in milliseconds. Defaults to the
	// assertion timeout (5000). Zero captures once and does not retry.
	Timeout *float64
	// MaxDiffPixels is how many pixels may differ and still pass. When both
	// MaxDiffPixels and MaxDiffPixelRatio are unset, any counted difference fails.
	MaxDiffPixels *int
	// MaxDiffPixelRatio is the fraction of pixels that may differ, from 0 to 1.
	// When both tolerances are set, the screenshot must satisfy each of them.
	MaxDiffPixelRatio *float64
	// Threshold is the per-pixel color sensitivity, from 0 to 1. Higher values
	// tolerate larger color differences. Defaults to 0.2.
	Threshold *float64
	// SnapshotPath is the baseline file. When set, name and the platform suffix are ignored.
	SnapshotPath *string
	// SnapshotDir is the directory for a relative name. Defaults to a
	// "<file>-snapshots" directory next to the calling test file.
	SnapshotDir *string
	// Platform replaces the default "<browser>-<GOOS>" suffix. An empty value omits it.
	Platform *string
	// OmitPlatformSuffix stores the snapshot under name as given.
	OmitPlatformSuffix *bool
	// UpdateSnapshots overrides UPDATE_SNAPSHOTS and a user-defined -update flag for this call.
	UpdateSnapshots *SnapshotUpdate
	// DiffDir is where -expected, -actual and -diff images are written.
	// Defaults to the baseline's directory.
	DiffDir *string
}

// LocatorAssertionsToHaveScreenshotOptions configures Expect(locator).ToHaveScreenshot.
type LocatorAssertionsToHaveScreenshotOptions struct {
	// When set to "disabled", stops CSS animations, CSS transitions and Web
	// Animations before the screenshot. Defaults to "disabled".
	Animations *ScreenshotAnimations
	// When set to "hide", the text caret is not drawn. Defaults to "hide".
	Caret *ScreenshotCaret
	// Mask is painted over with MaskColor (default pink) before the screenshot.
	Mask []Locator
	// MaskColor is a CSS color for Mask. Defaults to pink "#FF00FF".
	MaskColor *string
	// OmitBackground hides the default white background so the PNG can be transparent.
	OmitBackground *bool
	// Scale is "css" or "device". Defaults to the screenshot default ("device").
	Scale *ScreenshotScale
	// Style is CSS applied while taking the screenshot. StylePath files are appended after it.
	Style *string
	// StylePath lists CSS files applied while taking the screenshot.
	StylePath []string
	// Timeout is the total time to retry, in milliseconds. Defaults to the
	// assertion timeout (5000). Zero captures once and does not retry.
	Timeout *float64
	// MaxDiffPixels is how many pixels may differ and still pass. When both
	// MaxDiffPixels and MaxDiffPixelRatio are unset, any counted difference fails.
	MaxDiffPixels *int
	// MaxDiffPixelRatio is the fraction of pixels that may differ, from 0 to 1.
	// When both tolerances are set, the screenshot must satisfy each of them.
	MaxDiffPixelRatio *float64
	// Threshold is the per-pixel color sensitivity, from 0 to 1. Higher values
	// tolerate larger color differences. Defaults to 0.2.
	Threshold *float64
	// SnapshotPath is the baseline file. When set, name and the platform suffix are ignored.
	SnapshotPath *string
	// SnapshotDir is the directory for a relative name. Defaults to a
	// "<file>-snapshots" directory next to the calling test file.
	SnapshotDir *string
	// Platform replaces the default "<browser>-<GOOS>" suffix. An empty value omits it.
	Platform *string
	// OmitPlatformSuffix stores the snapshot under name as given.
	OmitPlatformSuffix *bool
	// UpdateSnapshots overrides UPDATE_SNAPSHOTS and a user-defined -update flag for this call.
	UpdateSnapshots *SnapshotUpdate
	// DiffDir is where -expected, -actual and -diff images are written.
	// Defaults to the baseline's directory.
	DiffDir *string
}

type screenshotConfig struct {
	Animations         *ScreenshotAnimations
	Caret              *ScreenshotCaret
	Clip               *Rect
	FullPage           *bool
	Mask               []Locator
	MaskColor          *string
	OmitBackground     *bool
	Scale              *ScreenshotScale
	Style              *string
	StylePath          []string
	Timeout            *float64
	MaxDiffPixels      *int
	MaxDiffPixelRatio  *float64
	Threshold          *float64
	SnapshotPath       *string
	SnapshotDir        *string
	Platform           *string
	OmitPlatformSuffix *bool
	UpdateSnapshots    *SnapshotUpdate
	DiffDir            *string

	defaultTimeout *float64
	goos           string
	callerFile     string
	callerFunc     string
	poll           time.Duration
	nowFn          func() time.Time
	sleepFn        func(time.Duration)
}

func (o PageAssertionsToHaveScreenshotOptions) config() screenshotConfig {
	return screenshotConfig{
		Animations:         o.Animations,
		Caret:              o.Caret,
		Clip:               o.Clip,
		FullPage:           o.FullPage,
		Mask:               o.Mask,
		MaskColor:          o.MaskColor,
		OmitBackground:     o.OmitBackground,
		Scale:              o.Scale,
		Style:              o.Style,
		StylePath:          o.StylePath,
		Timeout:            o.Timeout,
		MaxDiffPixels:      o.MaxDiffPixels,
		MaxDiffPixelRatio:  o.MaxDiffPixelRatio,
		Threshold:          o.Threshold,
		SnapshotPath:       o.SnapshotPath,
		SnapshotDir:        o.SnapshotDir,
		Platform:           o.Platform,
		OmitPlatformSuffix: o.OmitPlatformSuffix,
		UpdateSnapshots:    o.UpdateSnapshots,
		DiffDir:            o.DiffDir,
	}
}

func (o LocatorAssertionsToHaveScreenshotOptions) config() screenshotConfig {
	return screenshotConfig{
		Animations:         o.Animations,
		Caret:              o.Caret,
		Mask:               o.Mask,
		MaskColor:          o.MaskColor,
		OmitBackground:     o.OmitBackground,
		Scale:              o.Scale,
		Style:              o.Style,
		StylePath:          o.StylePath,
		Timeout:            o.Timeout,
		MaxDiffPixels:      o.MaxDiffPixels,
		MaxDiffPixelRatio:  o.MaxDiffPixelRatio,
		Threshold:          o.Threshold,
		SnapshotPath:       o.SnapshotPath,
		SnapshotDir:        o.SnapshotDir,
		Platform:           o.Platform,
		OmitPlatformSuffix: o.OmitPlatformSuffix,
		UpdateSnapshots:    o.UpdateSnapshots,
		DiffDir:            o.DiffDir,
	}
}

type shotCapture func(timeout *float64, style *string) ([]byte, error)

func (pa *pageAssertionsImpl) ToHaveScreenshot(name string, options ...PageAssertionsToHaveScreenshotOptions) error {
	var opt PageAssertionsToHaveScreenshotOptions
	if len(options) == 1 {
		opt = options[0]
	}
	return pa.runToHaveScreenshot(name, browserNameFromPage(pa.actualPage), opt.config(), func(timeout *float64, style *string) ([]byte, error) {
		return pa.actualPage.Screenshot(pageScreenshotOptions(opt.config(), timeout, style))
	})
}

func (la *locatorAssertionsImpl) ToHaveScreenshot(name string, options ...LocatorAssertionsToHaveScreenshotOptions) error {
	if err := la.actualLocator.Err(); err != nil {
		return err
	}
	page, err := la.actualLocator.Page()
	if err != nil {
		return err
	}
	opt := LocatorAssertionsToHaveScreenshotOptions{}
	if len(options) == 1 {
		opt = options[0]
	}
	cfg := opt.config()
	return la.runToHaveScreenshot(name, browserNameFromPage(page), cfg, func(timeout *float64, style *string) ([]byte, error) {
		return la.actualLocator.Screenshot(locatorScreenshotOptions(cfg, timeout, style))
	})
}

func (b *assertionsBase) runToHaveScreenshot(name, browser string, cfg screenshotConfig, capture shotCapture) error {
	cfg.defaultTimeout = b.defaultTimeout
	if cfg.goos == "" {
		cfg.goos = runtime.GOOS
	}
	return runScreenshotAssertion(b.isNot, name, browser, cfg, capture)
}

func pageScreenshotOptions(cfg screenshotConfig, timeout *float64, style *string) PageScreenshotOptions {
	animations := cfg.Animations
	if animations == nil {
		animations = ScreenshotAnimationsDisabled
	}
	caret := cfg.Caret
	if caret == nil {
		caret = ScreenshotCaretHide
	}
	return PageScreenshotOptions{
		Animations:     animations,
		Caret:          caret,
		Clip:           cfg.Clip,
		FullPage:       cfg.FullPage,
		Mask:           cfg.Mask,
		MaskColor:      cfg.MaskColor,
		OmitBackground: cfg.OmitBackground,
		Scale:          cfg.Scale,
		Style:          style,
		Timeout:        timeout,
		Type:           ScreenshotTypePng,
	}
}

func locatorScreenshotOptions(cfg screenshotConfig, timeout *float64, style *string) LocatorScreenshotOptions {
	animations := cfg.Animations
	if animations == nil {
		animations = ScreenshotAnimationsDisabled
	}
	caret := cfg.Caret
	if caret == nil {
		caret = ScreenshotCaretHide
	}
	return LocatorScreenshotOptions{
		Animations:     animations,
		Caret:          caret,
		Mask:           cfg.Mask,
		MaskColor:      cfg.MaskColor,
		OmitBackground: cfg.OmitBackground,
		Scale:          cfg.Scale,
		Style:          style,
		Timeout:        timeout,
		Type:           ScreenshotTypePng,
	}
}

func browserNameFromPage(page Page) string {
	p, ok := page.(*pageImpl)
	if !ok || p == nil || p.browserContext == nil || p.browserContext.browser == nil {
		return ""
	}
	bt := p.browserContext.browser.BrowserType()
	if bt == nil {
		return ""
	}
	return bt.Name()
}

func runScreenshotAssertion(isNot bool, name, browser string, cfg screenshotConfig, capture shotCapture) error {
	if err := cfg.validate(); err != nil {
		return err
	}
	mode, err := resolveUpdateMode(cfg.UpdateSnapshots)
	if err != nil {
		return err
	}
	if isNot && mode == SnapshotUpdateAll {
		return errors.New("cannot update a screenshot baseline with Not()")
	}
	if cfg.callerFile == "" && cfg.callerFunc == "" {
		cfg.callerFile, cfg.callerFunc = callerTestFrame()
	}
	baseline, err := resolveSnapshotPath(name, browser, cfg)
	if err != nil {
		return err
	}
	style, err := mergeStyles(cfg.Style, cfg.StylePath)
	if err != nil {
		return err
	}

	budget, once := cfg.budget()
	start := cfg.now()
	deadline := start.Add(budget)
	poll := cfg.poll
	if poll <= 0 {
		poll = screenshotAssertInterval
	}

	var previous []byte
	var lastMismatch *ScreenshotMismatchError

	for {
		remaining := deadline.Sub(cfg.now())
		final := once || remaining <= poll
		shot, shotErr := capture(cfg.screenshotTimeout(deadline, once, final), style)
		if shotErr != nil {
			if final {
				if lastMismatch != nil {
					return lastMismatch
				}
				return shotErr
			}
			cfg.pause(deadline, poll)
			continue
		}

		missing, statErr := baselineMissing(baseline)
		if statErr != nil {
			return statErr
		}
		writing := !isNot && (mode == SnapshotUpdateAll || (missing && mode == SnapshotUpdateMissing))
		if writing {
			writeNow := final || once
			if !writeNow && previous != nil {
				same, sameErr := shotsWithinTolerance(previous, shot, cfg)
				if sameErr != nil {
					return sameErr
				}
				writeNow = same
			}
			previous = shot
			if !writeNow {
				cfg.pause(deadline, poll)
				continue
			}
			if err := writeFileAtomic(baseline, shot); err != nil {
				return err
			}
			if err := removeArtifacts(artifactPaths(baseline, diffDir(cfg))); err != nil {
				return err
			}
			return nil
		}
		if missing {
			paths := artifactPaths(baseline, diffDir(cfg))
			if err := writeFileAtomic(paths.actual, shot); err != nil {
				return err
			}
			return &ScreenshotBaselineError{Path: baseline, Actual: paths.actual}
		}

		expected, err := os.ReadFile(baseline)
		if err != nil {
			return fmt.Errorf("read screenshot baseline %s: %w", baseline, err)
		}
		cmp, err := comparePNG(shot, expected, cfg, final && !isNot)
		if err != nil {
			return err
		}
		if cmp.pass(cfg) != isNot {
			if err := removeArtifacts(artifactPaths(baseline, diffDir(cfg))); err != nil {
				return err
			}
			return nil
		}
		if !isNot {
			paths := artifactPaths(baseline, diffDir(cfg))
			mismatch := cmp.mismatch(baseline, paths)
			lastMismatch = mismatch
			if final {
				if err := writeDiffArtifacts(paths, expected, shot, cmp); err != nil {
					return err
				}
				return mismatch
			}
		} else if final {
			return fmt.Errorf("screenshot %s matched the baseline, expected it not to", baseline)
		}
		cfg.pause(deadline, poll)
	}
}

func (c screenshotConfig) validate() error {
	if c.Threshold != nil && (*c.Threshold < 0 || *c.Threshold > 1) {
		return fmt.Errorf("screenshot threshold %v is outside 0..1", *c.Threshold)
	}
	if c.MaxDiffPixelRatio != nil && (*c.MaxDiffPixelRatio < 0 || *c.MaxDiffPixelRatio > 1) {
		return fmt.Errorf("screenshot maxDiffPixelRatio %v is outside 0..1", *c.MaxDiffPixelRatio)
	}
	if c.MaxDiffPixels != nil && *c.MaxDiffPixels < 0 {
		return fmt.Errorf("screenshot maxDiffPixels %d is negative", *c.MaxDiffPixels)
	}
	if c.Timeout != nil && *c.Timeout < 0 {
		return fmt.Errorf("screenshot assertion timeout %v is negative", *c.Timeout)
	}
	return nil
}

func (c screenshotConfig) budget() (time.Duration, bool) {
	ms := c.Timeout
	if ms == nil {
		ms = c.defaultTimeout
	}
	if ms == nil {
		v := float64(assertionsDefaultTimeout)
		ms = &v
	}
	if *ms == 0 {
		return 0, true
	}
	return time.Duration(*ms) * time.Millisecond, false
}

func (c screenshotConfig) now() time.Time {
	if c.nowFn != nil {
		return c.nowFn()
	}
	return time.Now()
}

func (c screenshotConfig) wait(d time.Duration) {
	if d <= 0 {
		return
	}
	if c.sleepFn != nil {
		c.sleepFn(d)
		return
	}
	time.Sleep(d)
}

func (c screenshotConfig) pause(deadline time.Time, poll time.Duration) {
	remaining := deadline.Sub(c.now())
	if remaining <= 0 {
		return
	}
	if poll > 0 && poll < remaining {
		remaining = poll
	}
	c.wait(remaining)
}

func (c screenshotConfig) screenshotTimeout(deadline time.Time, once, final bool) *float64 {
	if once {
		return nil
	}
	budget := deadline.Sub(c.now())
	if final && budget < minFinalShotTimeout {
		budget = minFinalShotTimeout
	}
	if budget < time.Millisecond {
		budget = time.Millisecond
	}
	ms := float64(budget / time.Millisecond)
	return &ms
}

func (c screenshotConfig) threshold() float64 {
	if c.Threshold == nil {
		return defaultScreenshotThreshold
	}
	return *c.Threshold
}

func resolveUpdateMode(explicit *SnapshotUpdate) (SnapshotUpdate, error) {
	if explicit != nil {
		switch *explicit {
		case SnapshotUpdateMissing, SnapshotUpdateAll, SnapshotUpdateNone:
			return *explicit, nil
		default:
			return "", fmt.Errorf("invalid screenshot update mode %q", *explicit)
		}
	}
	if updateFlagSet() {
		return SnapshotUpdateAll, nil
	}
	return parseUpdateEnv(os.Getenv(updateSnapshotsEnv))
}

func updateFlagSet() bool {
	f := flag.Lookup("update")
	return f != nil && f.Value.String() == "true"
}

func parseUpdateEnv(v string) (SnapshotUpdate, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "missing":
		return SnapshotUpdateMissing, nil
	case "1", "true", "all", "changed":
		return SnapshotUpdateAll, nil
	case "0", "false", "none":
		return SnapshotUpdateNone, nil
	default:
		return "", fmt.Errorf("invalid %s value %q (use missing, all, 1, true, changed, none, 0, or false)", updateSnapshotsEnv, v)
	}
}

func callerTestFrame() (string, string) {
	var pcs [64]uintptr
	n := runtime.Callers(2, pcs[:])
	frames := runtime.CallersFrames(pcs[:n])
	for {
		frame, more := frames.Next()
		if strings.HasSuffix(frame.File, "_test.go") {
			return frame.File, funcBaseName(frame.Function)
		}
		if !more {
			return "", ""
		}
	}
}

func funcBaseName(full string) string {
	if i := strings.LastIndex(full, "."); i >= 0 {
		full = full[i+1:]
	}
	return strings.ReplaceAll(full, string(filepath.Separator), "_")
}

func resolveSnapshotPath(name, browser string, cfg screenshotConfig) (string, error) {
	if cfg.SnapshotPath != nil {
		if strings.TrimSpace(*cfg.SnapshotPath) == "" {
			return "", errors.New("screenshot SnapshotPath is empty")
		}
		path, err := ensurePNGExt(filepath.Clean(*cfg.SnapshotPath))
		if err != nil {
			return "", err
		}
		return path, nil
	}
	if strings.TrimSpace(name) == "" {
		if cfg.callerFunc == "" {
			return "", errors.New("screenshot name is empty; pass a name or call ToHaveScreenshot from a test")
		}
		name = cfg.callerFunc + ".png"
	}
	absolute := filepath.IsAbs(name)
	var rel string
	var err error
	if absolute {
		rel = filepath.Clean(name)
	} else {
		rel, err = cleanRelativeSnapshot(name)
		if err != nil {
			return "", err
		}
	}
	rel, err = ensurePNGExt(rel)
	if err != nil {
		return "", err
	}
	if absolute {
		return rel, nil
	}
	rel = withPlatformSuffix(rel, browser, cfg.platformOS(), cfg.Platform, cfg.OmitPlatformSuffix)
	dir, err := snapshotDirectory(cfg)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, rel), nil
}

func (c screenshotConfig) platformOS() string {
	if c.goos != "" {
		return c.goos
	}
	return runtime.GOOS
}

func snapshotDirectory(cfg screenshotConfig) (string, error) {
	if cfg.SnapshotDir != nil && strings.TrimSpace(*cfg.SnapshotDir) != "" {
		return *cfg.SnapshotDir, nil
	}
	if cfg.callerFile == "" {
		return "", errors.New("relative screenshot name needs SnapshotDir, SnapshotPath, or a test caller")
	}
	return snapshotDirNearTest(cfg.callerFile), nil
}

func snapshotDirNearTest(testFile string) string {
	const suffix = "_test.go"
	if strings.HasSuffix(testFile, suffix) {
		return strings.TrimSuffix(testFile, suffix) + "-snapshots"
	}
	return filepath.Join(filepath.Dir(testFile), "snapshots")
}

func cleanRelativeSnapshot(name string) (string, error) {
	clean := filepath.Clean(name)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("screenshot name %q escapes the snapshot directory", name)
	}
	return clean, nil
}

func ensurePNGExt(name string) (string, error) {
	ext := filepath.Ext(name)
	if ext == "" {
		return name + ".png", nil
	}
	if err := ensurePNGName(name); err != nil {
		return "", err
	}
	return name, nil
}

func ensurePNGName(name string) error {
	ext := filepath.Ext(name)
	if ext == "" || strings.EqualFold(ext, ".png") {
		return nil
	}
	return fmt.Errorf("screenshot baseline %q must be a .png file", name)
}

func withPlatformSuffix(name, browser, goos string, platform *string, omit *bool) string {
	suffix := platformSuffix(browser, goos, platform, omit)
	if suffix == "" {
		return name
	}
	ext := filepath.Ext(name)
	return strings.TrimSuffix(name, ext) + suffix + ext
}

func platformSuffix(browser, goos string, platform *string, omit *bool) string {
	if omit != nil && *omit {
		return ""
	}
	token := ""
	if platform != nil {
		token = sanitizeToken(*platform)
	} else {
		parts := make([]string, 0, 2)
		if b := sanitizeToken(browser); b != "" {
			parts = append(parts, b)
		}
		if g := sanitizeToken(goos); g != "" {
			parts = append(parts, g)
		}
		token = strings.Join(parts, "-")
	}
	if token == "" {
		return ""
	}
	return "-" + token
}

func sanitizeToken(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

func mergeStyles(style *string, paths []string) (*string, error) {
	var b strings.Builder
	if style != nil {
		b.WriteString(*style)
	}
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("read screenshot style %s: %w", p, err)
		}
		if b.Len() > 0 && len(data) > 0 {
			b.WriteByte('\n')
		}
		b.Write(data)
	}
	if b.Len() == 0 {
		return nil, nil
	}
	s := b.String()
	return &s, nil
}

func diffDir(cfg screenshotConfig) string {
	if cfg.DiffDir == nil {
		return ""
	}
	return *cfg.DiffDir
}

type shotArtifacts struct {
	expected string
	actual   string
	diff     string
}

func artifactPaths(baseline, diffDirectory string) shotArtifacts {
	ext := filepath.Ext(baseline)
	stem := strings.TrimSuffix(filepath.Base(baseline), ext)
	dir := filepath.Dir(baseline)
	if diffDirectory != "" {
		dir = diffDirectory
	}
	return shotArtifacts{
		expected: filepath.Join(dir, stem+"-expected"+ext),
		actual:   filepath.Join(dir, stem+"-actual"+ext),
		diff:     filepath.Join(dir, stem+"-diff"+ext),
	}
}

func removeArtifacts(paths shotArtifacts) error {
	var err error
	for _, path := range []string{paths.expected, paths.actual, paths.diff} {
		err = errors.Join(err, removeFile(path))
	}
	return err
}

func removeFile(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func writeDiffArtifacts(paths shotArtifacts, expected, actual []byte, cmp imageCompare) error {
	if err := writeFileAtomic(paths.expected, expected); err != nil {
		return err
	}
	if err := writeFileAtomic(paths.actual, actual); err != nil {
		return err
	}
	if cmp.sizeMismatch || cmp.diff == nil {
		return removeFile(paths.diff)
	}
	diffPNG, err := encodePNG(cmp.diff)
	if err != nil {
		return err
	}
	return writeFileAtomic(paths.diff, diffPNG)
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	tmp, err := os.CreateTemp(dir, ".tmp-screenshot-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	_, writeErr := tmp.Write(data)
	closeErr := tmp.Close()
	if writeErr != nil {
		return discardTemp(tmpName, writeErr)
	}
	if closeErr != nil {
		return discardTemp(tmpName, closeErr)
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return discardTemp(tmpName, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		if rmErr := removeFile(path); rmErr != nil {
			return discardTemp(tmpName, err)
		}
		if err2 := os.Rename(tmpName, path); err2 != nil {
			return discardTemp(tmpName, err2)
		}
	}
	return nil
}

func discardTemp(path string, cause error) error {
	if rmErr := removeFile(path); rmErr != nil {
		return fmt.Errorf("%w (removing %s: %v)", cause, path, rmErr)
	}
	return cause
}

func baselineMissing(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return true, nil
		}
		return false, err
	}
	if info.IsDir() {
		return false, fmt.Errorf("screenshot baseline %s is a directory", path)
	}
	return false, nil
}

type imageCompare struct {
	diffPixels   int
	total        int
	actualW      int
	actualH      int
	expectedW    int
	expectedH    int
	sizeMismatch bool
	diff         image.Image
}

func (c imageCompare) pass(cfg screenshotConfig) bool {
	if c.sizeMismatch {
		return false
	}
	return withinTolerance(c.diffPixels, c.total, cfg.MaxDiffPixels, cfg.MaxDiffPixelRatio)
}

func (c imageCompare) mismatch(baseline string, paths shotArtifacts) *ScreenshotMismatchError {
	diff := ""
	if !c.sizeMismatch && c.diff != nil {
		diff = paths.diff
	}
	return &ScreenshotMismatchError{
		Baseline:       baseline,
		Expected:       paths.expected,
		Actual:         paths.actual,
		Diff:           diff,
		DiffPixels:     c.diffPixels,
		TotalPixels:    c.total,
		ExpectedWidth:  c.expectedW,
		ExpectedHeight: c.expectedH,
		ActualWidth:    c.actualW,
		ActualHeight:   c.actualH,
	}
}

func withinTolerance(diffPixels, total int, maxPixels *int, maxRatio *float64) bool {
	if maxPixels == nil && maxRatio == nil {
		return diffPixels == 0
	}
	if maxPixels != nil && diffPixels > *maxPixels {
		return false
	}
	if maxRatio != nil {
		if total <= 0 {
			return diffPixels == 0
		}
		if float64(diffPixels)/float64(total) > *maxRatio {
			return false
		}
	}
	return true
}

func shotsWithinTolerance(a, b []byte, cfg screenshotConfig) (bool, error) {
	cmp, err := comparePNG(a, b, cfg, false)
	if err != nil {
		return false, err
	}
	return cmp.pass(cfg), nil
}

func comparePNG(actualPNG, expectedPNG []byte, cfg screenshotConfig, withDiff bool) (imageCompare, error) {
	actual, err := decodePNG(actualPNG)
	if err != nil {
		return imageCompare{}, fmt.Errorf("decode screenshot: %w", err)
	}
	expected, err := decodePNG(expectedPNG)
	if err != nil {
		return imageCompare{}, fmt.Errorf("decode screenshot baseline: %w", err)
	}
	actual = normalizeImage(actual)
	expected = normalizeImage(expected)
	cmp := imageCompare{
		actualW:   actual.Bounds().Dx(),
		actualH:   actual.Bounds().Dy(),
		expectedW: expected.Bounds().Dx(),
		expectedH: expected.Bounds().Dy(),
		total:     expected.Bounds().Dx() * expected.Bounds().Dy(),
	}
	if cmp.actualW != cmp.expectedW || cmp.actualH != cmp.expectedH {
		cmp.sizeMismatch = true
		return cmp, nil
	}
	opts := []pixelmatch.MatchOption{pixelmatch.Threshold(cfg.threshold())}
	var diff image.Image
	if withDiff {
		opts = append(opts, pixelmatch.WriteTo(&diff))
	}
	n, err := pixelmatch.MatchPixel(actual, expected, opts...)
	if err != nil {
		if errors.Is(err, pixelmatch.ErrImageSizesNotMatch) {
			cmp.sizeMismatch = true
			return cmp, nil
		}
		return imageCompare{}, err
	}
	cmp.diffPixels = n
	if withDiff && !cmp.pass(cfg) {
		cmp.diff = diff
	}
	return cmp, nil
}

func decodePNG(data []byte) (image.Image, error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return img, nil
}

func normalizeImage(img image.Image) *image.RGBA {
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	return dst
}

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
