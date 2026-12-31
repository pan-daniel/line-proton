package emojifont_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/pan-daniel/line-proton/internal/domain/emojifont"
	"github.com/pan-daniel/line-proton/internal/domain/winreg"
)

func TestPatchRegistersTheColorEmojiFont(test *testing.T) {
	patch := emojifont.Patch(emojifont.Color("Twemoji Mozilla", "/usr/lib/firefox/fonts/TwemojiMozilla.ttf"))
	paths := make([]string, 0, len(patch.Keys()))
	for _, key := range patch.Keys() {
		paths = append(paths, key.Path())
	}
	expected := []string{
		`HKEY_CURRENT_USER\Software\Wine\Fonts\Replacements`,
		`HKEY_LOCAL_MACHINE\Software\Microsoft\Windows NT\CurrentVersion\FontSubstitutes`,
		`HKEY_LOCAL_MACHINE\Software\Microsoft\Windows NT\CurrentVersion\Fonts`,
	}
	for _, want := range expected {
		test.Run(want, func(test *testing.T) {
			if !slices.Contains(paths, want) {
				test.Errorf("missing key %s in %v", want, paths)
			}
		})
	}
}

func TestPatchOmitsEmojiReplacementWhenEmpty(test *testing.T) {
	patch := emojifont.Patch(emojifont.Font{})
	hasEmoji := slices.ContainsFunc(patch.Keys(), func(key winreg.Key) bool {
		return strings.Contains(key.Path(), `Fonts\Replacements`)
	})
	if hasEmoji {
		test.Error("empty emoji family should not emit Fonts\\Replacements")
	}
}

func fullUserRegistry(emoji string) string {
	lines := []string{
		`[Software\\Wine\\Fonts\\Replacements] 1794776272`,
		`"Segoe UI Emoji"="` + emoji + `"`,
	}
	return strings.Join(lines, "\n") + "\n"
}

func fullSystemRegistry(emoji string) string {
	lines := []string{
		`[Software\\Microsoft\\Windows NT\\CurrentVersion\\FontSubstitutes] 1794776272`,
		`"Segoe UI Emoji"="` + emoji + `"`,
	}
	return strings.Join(lines, "\n") + "\n"
}

func TestAppliedInVerifiesBothRegistries(test *testing.T) {
	examples := []struct {
		name   string
		user   string
		system string
		emoji  string
		want   bool
	}{
		{"all applied with color emoji", fullUserRegistry("Twemoji Mozilla"), fullSystemRegistry("Twemoji Mozilla"), "Twemoji Mozilla", true},
		{"all applied without emoji", fullUserRegistry(""), fullSystemRegistry(""), "", true},
		{"missing font substitute", fullUserRegistry("Twemoji Mozilla"), "", "Twemoji Mozilla", false},
		{"wrong emoji family", fullUserRegistry("DejaVu Sans"), fullSystemRegistry("Twemoji Mozilla"), "Twemoji Mozilla", false},
	}
	for _, example := range examples {
		test.Run(example.name, func(test *testing.T) {
			if got := emojifont.AppliedIn(example.user, example.system, example.emoji); got != example.want {
				test.Errorf("AppliedIn = %v, want %v", got, example.want)
			}
		})
	}
}

func TestSelectEmojiFontPrefersColorCOLRv0OverMonochrome(test *testing.T) {
	examples := []struct {
		name       string
		candidates []emojifont.Font
		wantFamily string
		wantColor  bool
	}{
		{
			"prefers COLRv0 Twemoji Mozilla over Symbola",
			[]emojifont.Font{
				emojifont.Monochrome("Symbola"),
				emojifont.Color("Twemoji Mozilla", "/usr/lib/firefox/fonts/TwemojiMozilla.ttf"),
			},
			"Twemoji Mozilla",
			true,
		},
		{
			"prefers Segoe UI Emoji over Twemoji Mozilla",
			[]emojifont.Font{
				emojifont.Color("Twemoji Mozilla", "/a.ttf"),
				emojifont.Color("Segoe UI Emoji", "/b.ttf"),
			},
			"Segoe UI Emoji",
			true,
		},
		{
			"falls back to monochrome Symbola when no color font",
			[]emojifont.Font{
				emojifont.Monochrome("DejaVu Sans"),
				emojifont.Monochrome("Symbola"),
			},
			"Symbola",
			false,
		},
		{
			"empty when none available",
			nil,
			"",
			false,
		},
	}
	for _, example := range examples {
		test.Run(example.name, func(test *testing.T) {
			got := emojifont.Select(example.candidates)
			if got.Family() != example.wantFamily || got.Color() != example.wantColor {
				test.Errorf("SelectEmojiFont = (%q, color=%v), want (%q, color=%v)", got.Family(), got.Color(), example.wantFamily, example.wantColor)
			}
		})
	}
}

func TestInstallHintNeverSuggestsAHiddenBitmapFont(test *testing.T) {
	if strings.Contains(strings.ToLower(emojifont.InstallHint), "noto") {
		test.Errorf("InstallHint = %q, but Noto Color Emoji is hidden from LINE", emojifont.InstallHint)
	}
	if !strings.Contains(emojifont.InstallHint, "Twemoji") {
		test.Errorf("InstallHint = %q, want a font LINE can use", emojifont.InstallHint)
	}
}
