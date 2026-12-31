package emojifont

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/pan-daniel/line-proton/internal/domain/winreg"
)

const (
	fontReplacementsKey = `HKEY_CURRENT_USER\Software\Wine\Fonts\Replacements`
	fontSubstitutesKey  = `HKEY_LOCAL_MACHINE\Software\Microsoft\Windows NT\CurrentVersion\FontSubstitutes`
	installedFontsKey   = `HKEY_LOCAL_MACHINE\Software\Microsoft\Windows NT\CurrentVersion\Fonts`
)

var (
	preferredColorNames = []string{"Noto Color Emoji", "Segoe UI Emoji", "OpenMoji", "EmojiTwo", "Fluent Emoji", "Twemoji Mozilla", "Twemoji"}
	preferredMonochrome = []string{"Symbola", "Noto Emoji", "DejaVu Sans"}
)

type Font struct {
	family string
	path   string
	color  bool
}

func Color(family, path string) Font {
	return Font{family: family, path: path, color: true}
}

func Monochrome(family string) Font {
	return Font{family: family}
}

func (font Font) Family() string {
	return font.family
}

func (font Font) Path() string {
	return font.path
}

func (font Font) Color() bool {
	return font.color
}

func Select(candidates []Font) Font {
	if colorFont, found := pickColorEmoji(candidates); found {
		return colorFont
	}
	if monochrome, found := pickMonochromeEmoji(candidates); found {
		return monochrome
	}
	return Font{}
}

func pickColorEmoji(candidates []Font) (Font, bool) {
	colorOnly := filterEmoji(candidates, true)
	if len(colorOnly) == 0 {
		return Font{}, false
	}
	if preferred, found := matchPreferredFamily(colorOnly, preferredColorNames); found {
		return preferred, true
	}
	if named, found := matchFamilyFragment(colorOnly, "twemoji"); found {
		return named, true
	}
	if named, found := matchFamilyFragment(colorOnly, "emoji"); found {
		return named, true
	}
	return colorOnly[0], true
}

func pickMonochromeEmoji(candidates []Font) (Font, bool) {
	return matchPreferredFamily(filterEmoji(candidates, false), preferredMonochrome)
}

func filterEmoji(candidates []Font, color bool) []Font {
	filtered := []Font{}
	for _, candidate := range candidates {
		filtered = appendIf(filtered, candidate.color == color && candidate.family != "", candidate)
	}
	return filtered
}

func matchPreferredFamily(candidates []Font, preferences []string) (Font, bool) {
	if len(preferences) == 0 {
		return Font{}, false
	}
	index := slices.IndexFunc(candidates, func(candidate Font) bool {
		return strings.EqualFold(candidate.family, preferences[0])
	})
	if index >= 0 {
		return candidates[index], true
	}
	return matchPreferredFamily(candidates, preferences[1:])
}

func matchFamilyFragment(candidates []Font, fragment string) (Font, bool) {
	index := slices.IndexFunc(candidates, func(candidate Font) bool {
		return strings.Contains(strings.ToLower(candidate.family), fragment)
	})
	if index < 0 {
		return Font{}, false
	}
	return candidates[index], true
}

type emojiHint struct {
	families []string
	command  string
}

var emojiHints = []emojiHint{
	{families: []string{"arch"}, command: "sudo pacman -S noto-fonts-emoji"},
	{families: []string{"debian", "ubuntu"}, command: "sudo apt install fonts-noto-color-emoji"},
	{families: []string{"fedora", "rhel"}, command: "sudo dnf install google-noto-emoji-color-fonts"},
	{families: []string{"opensuse", "suse"}, command: "sudo zypper install google-noto-coloremoji-fonts"},
}

func InstallHint(identifiers []string) string {
	index := slices.IndexFunc(emojiHints, func(candidate emojiHint) bool {
		return candidate.matches(identifiers)
	})
	if index < 0 {
		return "install a COLRv0 color emoji font such as Twemoji Mozilla (bundled with Firefox)"
	}
	return emojiHints[index].command
}

func (candidate emojiHint) matches(identifiers []string) bool {
	return slices.ContainsFunc(identifiers, func(identifier string) bool {
		return slices.Contains(candidate.families, identifier)
	})
}

func Patch(emoji Font) winreg.Patch {
	if emoji.family == "" {
		return winreg.NewPatch()
	}
	keys := []winreg.Key{
		winreg.NewKey(fontReplacementsKey, winreg.StringValue("Segoe UI Emoji", emoji.family)),
		winreg.NewKey(fontSubstitutesKey, winreg.StringValue("Segoe UI Emoji", emoji.family)),
	}
	if emoji.color && emoji.path != "" {
		keys = append(keys, winreg.NewKey(installedFontsKey, winreg.StringValue(emoji.family+" (TrueType)", filepath.Base(emoji.path))))
	}
	return winreg.NewPatch(keys...)
}

func AppliedIn(userRegistry, systemRegistry, emojiFamily string) bool {
	if emojiFamily == "" {
		return true
	}
	entry := `"Segoe UI Emoji"="` + emojiFamily + `"`
	return sectionHasValue(userRegistry, `[Software\\Wine\\Fonts\\Replacements]`, entry) &&
		sectionHasValue(systemRegistry, `[Software\\Microsoft\\Windows NT\\CurrentVersion\\FontSubstitutes]`, entry)
}

func sectionHasValue(registryContent, sectionHeader, valueFragment string) bool {
	lines := strings.Split(registryContent, "\n")
	start := slices.IndexFunc(lines, func(line string) bool {
		return strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), strings.ToLower(sectionHeader))
	})
	if start < 0 {
		return false
	}
	return sectionContains(lines[start+1:], strings.ToLower(valueFragment))
}

func sectionContains(lines []string, needle string) bool {
	if len(lines) == 0 {
		return false
	}
	trimmed := strings.TrimSpace(lines[0])
	if strings.HasPrefix(trimmed, "[") {
		return false
	}
	if strings.Contains(strings.ToLower(trimmed), needle) {
		return true
	}
	return sectionContains(lines[1:], needle)
}

func appendIf[Item any](items []Item, condition bool, item Item) []Item {
	if !condition {
		return items
	}
	return append(items, item)
}
