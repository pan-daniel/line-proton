package fontview

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pan-daniel/line-proton/internal/domain/emojifont"
)

const (
	configFileName = "fontconfig.conf"
	viewFolderName = "fonts"
	stampFileName  = ".stamp"
	userConfigName = "50-user.conf"
)

var browserColorEmojiDirectories = []string{
	"/usr/lib/firefox/fonts",
	"/usr/lib64/firefox/fonts",
	"/usr/lib/firefox-esr/fonts",
	"/usr/lib/firefox-developer-edition/fonts",
	"/usr/lib/librewolf/fonts",
	"/usr/lib/waterfox/fonts",
	"/usr/lib/thunderbird/fonts",
	"/usr/lib64/thunderbird/fonts",
	"/usr/lib/zen-browser/fonts",
	"/opt/zen-browser-bin/fonts",
}

func StandardExtraEmojiDirectories() []string {
	return slices.Clone(browserColorEmojiDirectories)
}

type View struct {
	dataDirectory     string
	cacheDirectory    string
	sourceDirectories []string
	extraEmojiDirs    []string
	confDirectory     string
}

func New(dataDirectory, cacheDirectory string, sourceDirectories, extraEmojiDirectories []string, confDirectory string) View {
	return View{
		dataDirectory:     dataDirectory,
		cacheDirectory:    cacheDirectory,
		sourceDirectories: slices.Clone(sourceDirectories),
		extraEmojiDirs:    slices.Clone(extraEmojiDirectories),
		confDirectory:     confDirectory,
	}
}

func (view View) ConfigFile() string {
	return filepath.Join(view.dataDirectory, configFileName)
}

func (view View) FontsDirectory() string {
	return filepath.Join(view.dataDirectory, viewFolderName)
}

func (view View) CacheDirectory() string {
	return filepath.Join(view.cacheDirectory, "fontconfig")
}

func (view View) Current() bool {
	if !regularFileExists(view.ConfigFile()) {
		return false
	}
	stampDetails, err := os.Stat(filepath.Join(view.FontsDirectory(), stampFileName))
	if err != nil {
		return false
	}
	return !view.anySourceNewerThan(stampDetails.ModTime()) && view.emojiFontLinked()
}

func (view View) emojiFontLinked() bool {
	emoji := view.selectedEmojiFont()
	if !emoji.Color() || emoji.Path() == "" {
		return true
	}
	expected := filepath.Join(view.FontsDirectory(), "emoji", filepath.Base(emoji.Path()))
	return regularFileExists(expected) && !NeedsColorFontPreparation(expected)
}

func (view View) Ensure() error {
	if view.Current() {
		return nil
	}
	return view.Rebuild()
}

func (view View) Rebuild() error {
	if err := os.MkdirAll(view.dataDirectory, 0o755); err != nil {
		return err
	}
	staging := view.FontsDirectory() + ".new"
	if err := os.RemoveAll(staging); err != nil {
		return err
	}
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return err
	}
	linked, err := view.populateLinks(staging)
	if err != nil {
		return errors.Join(err, os.RemoveAll(staging))
	}
	if linked == 0 {
		return errors.Join(errors.New("no compatible system fonts found"), os.RemoveAll(staging))
	}
	if err := os.WriteFile(filepath.Join(staging, stampFileName), nil, 0o644); err != nil {
		return errors.Join(err, os.RemoveAll(staging))
	}
	if err := replaceDirectory(staging, view.FontsDirectory()); err != nil {
		return errors.Join(err, os.RemoveAll(staging))
	}
	return view.writeConfig()
}

func (view View) EmojiFont() emojifont.Font {
	selected := view.selectedEmojiFont()
	if !selected.Color() || selected.Path() == "" {
		return selected
	}
	prepared := filepath.Join(view.FontsDirectory(), "emoji", filepath.Base(selected.Path()))
	if regularFileExists(prepared) {
		return emojifont.Color(selected.Family(), prepared)
	}
	return selected
}

func (view View) selectedEmojiFont() emojifont.Font {
	candidates := view.discoverColorEmojiFonts()
	if len(candidates) > 0 {
		return emojifont.Select(candidates)
	}
	return emojifont.Select(view.discoverMonochromeEmojiFonts())
}

func (view View) discoverColorEmojiFonts() []emojifont.Font {
	installed := colrEmojiFontsInAll(view.sourceDirectories)
	if len(installed) > 0 {
		return installed
	}
	return colrEmojiFontsInAll(view.extraEmojiDirs)
}

func colrEmojiFontsInAll(directories []string) []emojifont.Font {
	found := []emojifont.Font{}
	for _, directory := range directories {
		found = append(found, colrEmojiFontsIn(directory)...)
	}
	return found
}

func (view View) discoverMonochromeEmojiFonts() []emojifont.Font {
	found := []emojifont.Font{}
	for _, directory := range view.sourceDirectories {
		found = append(found, monochromeEmojiFontsIn(directory)...)
	}
	return found
}

func (view View) Remove() error {
	return errors.Join(
		removeIfExists(view.ConfigFile()),
		os.RemoveAll(view.FontsDirectory()),
		os.RemoveAll(view.FontsDirectory()+".new"),
		os.RemoveAll(view.FontsDirectory()+".old"),
		os.RemoveAll(view.CacheDirectory()),
	)
}

func (view View) anySourceNewerThan(stamp time.Time) bool {
	return slices.ContainsFunc(view.sourceDirectories, func(directory string) bool {
		return directoryNewerThan(directory, stamp)
	})
}

func directoryNewerThan(root string, stamp time.Time) bool {
	newer := false
	_ = filepath.WalkDir(root, func(_ string, entry fs.DirEntry, err error) error {
		return recordNewerDirectory(entry, err, stamp, &newer)
	})
	return newer
}

func recordNewerDirectory(entry fs.DirEntry, err error, stamp time.Time, newer *bool) error {
	if err != nil || !entry.IsDir() {
		return nil
	}
	details, statErr := entry.Info()
	if statErr == nil && details.ModTime().After(stamp) {
		*newer = true
		return fs.SkipAll
	}
	return nil
}

func (view View) populateLinks(staging string) (int, error) {
	count := 0
	var failures []error
	for _, source := range view.sourceDirectories {
		added, err := linkCompatibleFonts(source, staging)
		count += added
		failures = append(failures, err)
	}
	extraAdded, extraErr := view.linkExtraEmojiFont(staging)
	return count + extraAdded, errors.Join(append(failures, extraErr)...)
}

func (view View) linkExtraEmojiFont(staging string) (int, error) {
	emoji := view.selectedEmojiFont()
	if !emoji.Color() || emoji.Path() == "" {
		return 0, nil
	}
	target := filepath.Join(staging, "emoji", filepath.Base(emoji.Path()))
	if err := PrepareColorFont(emoji.Path(), target); err != nil {
		return 0, err
	}
	return 1, nil
}

func linkCompatibleFonts(source, staging string) (int, error) {
	if !directoryExists(source) {
		return 0, nil
	}
	count := 0
	err := filepath.WalkDir(source, func(path string, entry fs.DirEntry, walkErr error) error {
		return maybeLinkFont(path, entry, walkErr, staging, &count)
	})
	return count, err
}

func maybeLinkFont(path string, entry fs.DirEntry, walkErr error, staging string, count *int) error {
	if walkErr != nil || entry.IsDir() || !IsFontFile(entry.Name()) || IsUnsafeColorFont(path) {
		return nil
	}
	if err := linkSingleFont(path, staging); err != nil {
		return err
	}
	*count++
	return nil
}

func linkSingleFont(path, staging string) error {
	cleaned := filepath.Clean(path)
	if err := symlinkInto(cleaned, filepath.Join(staging, strings.TrimPrefix(cleaned, string(filepath.Separator)))); err != nil {
		return err
	}
	return linkPressureVesselAlias(cleaned, staging)
}

func linkPressureVesselAlias(path, staging string) error {
	if relative, prefixed := strings.CutPrefix(path, "/usr/share/fonts/"); prefixed {
		return symlinkInto(filepath.Join("/run/host/fonts", relative), filepath.Join(staging, "run-host-fonts", relative))
	}
	if relative, prefixed := strings.CutPrefix(path, "/usr/local/share/fonts/"); prefixed {
		return symlinkInto(filepath.Join("/run/host/local-fonts", relative), filepath.Join(staging, "run-host-local-fonts", relative))
	}
	return nil
}

func symlinkInto(source, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	_ = os.Remove(target)
	return os.Symlink(source, target)
}

func (view View) writeConfig() error {
	content := renderFontConfig(view.FontsDirectory(), view.CacheDirectory(), systemConfIncludes(view.confDirectory))
	temporary := view.ConfigFile() + ".new"
	if err := os.WriteFile(temporary, []byte(content), 0o644); err != nil {
		return err
	}
	return os.Rename(temporary, view.ConfigFile())
}

func systemConfIncludes(confDirectory string) []string {
	entries, err := os.ReadDir(confDirectory)
	if err != nil {
		return nil
	}
	includes := []string{}
	for _, entry := range entries {
		includes = appendIf(includes, isIncludedConf(entry.Name()), filepath.Join(confDirectory, entry.Name()))
	}
	return includes
}

func isIncludedConf(name string) bool {
	return strings.HasSuffix(name, ".conf") && name != userConfigName
}

func renderFontConfig(fontsDirectory, cacheDirectory string, includes []string) string {
	var builder strings.Builder
	builder.WriteString("<?xml version=\"1.0\"?>\n")
	builder.WriteString("<!DOCTYPE fontconfig SYSTEM \"urn:fontconfig:fonts.dtd\">\n")
	builder.WriteString("<fontconfig>\n")
	builder.WriteString(fmt.Sprintf("  <dir>%s</dir>\n", escapeXML(fontsDirectory)))
	builder.WriteString(fmt.Sprintf("  <cachedir>%s</cachedir>\n", escapeXML(cacheDirectory)))
	for _, include := range includes {
		builder.WriteString(fmt.Sprintf("  <include ignore_missing=\"yes\">%s</include>\n", escapeXML(include)))
	}
	builder.WriteString("</fontconfig>\n")
	return builder.String()
}

func escapeXML(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&quot;", "'", "&apos;").Replace(text)
}

func colrEmojiFontsIn(directory string) []emojifont.Font {
	if !directoryExists(directory) {
		return nil
	}
	found := []emojifont.Font{}
	_ = filepath.WalkDir(directory, func(path string, entry fs.DirEntry, err error) error {
		return collectCOLREmoji(path, entry, err, &found)
	})
	return found
}

func collectCOLREmoji(path string, entry fs.DirEntry, err error, found *[]emojifont.Font) error {
	if err != nil || entry.IsDir() || !IsFontFile(entry.Name()) {
		return nil
	}
	if InspectColorFormat(path) != COLRv0 {
		return nil
	}
	family := ReadFamilyName(path)
	if isEmojiFamily(family) {
		*found = append(*found, emojifont.Color(family, path))
	}
	return nil
}

func isEmojiFamily(family string) bool {
	lower := strings.ToLower(family)
	return strings.Contains(lower, "emoji") || strings.Contains(lower, "moji") || strings.Contains(lower, "joypixels")
}

func monochromeEmojiFontsIn(directory string) []emojifont.Font {
	if !directoryExists(directory) {
		return nil
	}
	found := []emojifont.Font{}
	_ = filepath.WalkDir(directory, func(path string, entry fs.DirEntry, err error) error {
		return collectMonochromeEmoji(path, entry, err, &found)
	})
	return found
}

func collectMonochromeEmoji(path string, entry fs.DirEntry, err error, found *[]emojifont.Font) error {
	if err != nil || entry.IsDir() || !IsFontFile(entry.Name()) {
		return nil
	}
	family := KnownMonochromeEmojiFamily(path)
	if family != "" {
		*found = append(*found, emojifont.Monochrome(family))
	}
	return nil
}

func replaceDirectory(staging, target string) error {
	backup := target + ".old"
	_ = os.RemoveAll(backup)
	if err := moveAsideIfPresent(target, backup); err != nil {
		return err
	}
	if err := os.Rename(staging, target); err != nil {
		return err
	}
	return os.RemoveAll(backup)
}

func moveAsideIfPresent(target, backup string) error {
	if !directoryExists(target) {
		return nil
	}
	return os.Rename(target, backup)
}

func regularFileExists(path string) bool {
	details, err := os.Stat(path)
	return err == nil && details.Mode().IsRegular()
}

func directoryExists(path string) bool {
	details, err := os.Stat(path)
	return err == nil && details.IsDir()
}

func removeIfExists(path string) error {
	err := os.Remove(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func appendIf[Item any](items []Item, condition bool, item Item) []Item {
	if !condition {
		return items
	}
	return append(items, item)
}
