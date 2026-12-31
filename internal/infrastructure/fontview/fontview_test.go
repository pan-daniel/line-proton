package fontview_test

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/pan-daniel/line-proton/internal/infrastructure/fontview"
)

type tableSpec struct {
	tag  string
	data []byte
}

func buildSFNTWithTables(tables ...tableSpec) []byte {
	headerSize := 12 + len(tables)*16
	header := make([]byte, headerSize)
	copy(header[0:4], []byte{0x00, 0x01, 0x00, 0x00})
	binary.BigEndian.PutUint16(header[4:6], uint16(len(tables)))
	body := []byte{}
	offset := uint32(headerSize)
	for index, spec := range tables {
		copy(header[12+index*16:12+index*16+4], []byte(spec.tag))
		binary.BigEndian.PutUint32(header[12+index*16+8:12+index*16+12], offset)
		binary.BigEndian.PutUint32(header[12+index*16+12:12+index*16+16], uint32(len(spec.data)))
		body = append(body, spec.data...)
		offset += uint32(len(spec.data))
	}
	return append(header, body...)
}

func buildNameTable(family string) []byte {
	units := utf16.Encode([]rune(family))
	encoded := make([]byte, 0, len(units)*2)
	for _, unit := range units {
		encoded = append(encoded, byte(unit>>8), byte(unit))
	}
	table := make([]byte, 6+12+len(encoded))
	binary.BigEndian.PutUint16(table[2:4], 1)
	binary.BigEndian.PutUint16(table[4:6], 18)
	binary.BigEndian.PutUint16(table[6:8], 3)
	binary.BigEndian.PutUint16(table[12:14], 1)
	binary.BigEndian.PutUint16(table[14:16], uint16(len(encoded)))
	copy(table[18:], encoded)
	return table
}

func TestInspectColorFormatDistinguishesCOLRv0FromBitmapAndCOLRv1(test *testing.T) {
	directory := test.TempDir()
	regular := filepath.Join(directory, "NotoSans.ttf")
	bitmapColor := filepath.Join(directory, "NotoColorEmoji.ttf")
	colrV0 := filepath.Join(directory, "TwemojiMozilla.ttf")
	colrV1 := filepath.Join(directory, "ModernCOLRv1.ttf")
	if err := os.WriteFile(regular, buildSFNTWithTables(tableSpec{"cmap", []byte{0, 0}}, tableSpec{"glyf", []byte{0, 0}}), 0o644); err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(bitmapColor, buildSFNTWithTables(tableSpec{"CBDT", []byte{0, 0}}, tableSpec{"CBLC", []byte{0, 0}}), 0o644); err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(colrV0, buildSFNTWithTables(
		tableSpec{"COLR", []byte{0x00, 0x00, 0x00, 0x00}},
		tableSpec{"CPAL", []byte{0x00, 0x00}},
		tableSpec{"name", buildNameTable("Twemoji Mozilla")},
	), 0o644); err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(colrV1, buildSFNTWithTables(
		tableSpec{"COLR", []byte{0x00, 0x01, 0x00, 0x00}},
		tableSpec{"CPAL", []byte{0x00, 0x00}},
	), 0o644); err != nil {
		test.Fatal(err)
	}

	if fontview.InspectColorFormat(regular) != fontview.NoColor {
		test.Error("regular TTF should be NoColor")
	}
	if fontview.InspectColorFormat(bitmapColor) != fontview.BitmapColor {
		test.Error("CBDT TTF should be BitmapColor")
	}
	if fontview.InspectColorFormat(colrV0) != fontview.COLRv0 {
		test.Error("COLRv0+CPAL TTF should be COLRv0")
	}
	if fontview.InspectColorFormat(colrV1) != fontview.IncompatibleColor {
		test.Error("COLRv1 TTF should be IncompatibleColor")
	}
	if name := fontview.ReadFamilyName(colrV0); name != "Twemoji Mozilla" {
		test.Errorf("ReadFamilyName = %q, want Twemoji Mozilla", name)
	}
}

func TestRebuildKeepsCOLRv0LinksExtraColorEmojiAndHidesBitmapColor(test *testing.T) {
	root := test.TempDir()
	fontsSource := filepath.Join(root, "sysfonts")
	browserFonts := filepath.Join(root, "firefox-fonts")
	confDirectory := filepath.Join(root, "conf.d")
	dataDirectory := filepath.Join(root, "data")
	cacheDirectory := filepath.Join(root, "cache")
	if err := os.MkdirAll(fontsSource, 0o755); err != nil {
		test.Fatal(err)
	}
	if err := os.MkdirAll(browserFonts, 0o755); err != nil {
		test.Fatal(err)
	}
	if err := os.MkdirAll(confDirectory, 0o755); err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fontsSource, "DejaVuSans.ttf"), buildSFNTWithTables(tableSpec{"cmap", []byte{0, 0}}), 0o644); err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fontsSource, "NotoColorEmoji.ttf"), buildSFNTWithTables(
		tableSpec{"CBDT", []byte{0, 0}},
		tableSpec{"name", buildNameTable("Noto Color Emoji")},
	), 0o644); err != nil {
		test.Fatal(err)
	}
	twemojiPath := filepath.Join(browserFonts, "TwemojiMozilla.ttf")
	if err := os.WriteFile(twemojiPath, buildSFNTWithTables(
		tableSpec{"COLR", []byte{0x00, 0x00}},
		tableSpec{"CPAL", []byte{0x00, 0x00}},
		tableSpec{"name", buildNameTable("Twemoji Mozilla")},
	), 0o644); err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(confDirectory, "10-hinting.conf"), nil, 0o644); err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(confDirectory, "50-user.conf"), nil, 0o644); err != nil {
		test.Fatal(err)
	}

	view := fontview.New(dataDirectory, cacheDirectory, []string{fontsSource}, []string{browserFonts}, confDirectory)
	if err := view.Ensure(); err != nil {
		test.Fatal(err)
	}
	emoji := view.EmojiFont()
	if !emoji.Color() || emoji.Family() != "Twemoji Mozilla" {
		test.Errorf("EmojiFont = %+v, want color Twemoji Mozilla", emoji)
	}
	linkedEmoji := filepath.Join(view.FontsDirectory(), "emoji", "TwemojiMozilla.ttf")
	if emoji.Path() != linkedEmoji {
		test.Errorf("EmojiFont path = %q, want %q", emoji.Path(), linkedEmoji)
	}
	linkedBitmap := filepath.Join(view.FontsDirectory(), strings.TrimPrefix(filepath.Join(fontsSource, "NotoColorEmoji.ttf"), "/"))
	if _, err := os.Lstat(linkedBitmap); err == nil {
		test.Error("CBDT bitmap color font must stay hidden from Wine fontconfig")
	}
	if !view.Current() {
		test.Error("view should be current after Ensure")
	}
}

func TestUserInstalledCOLRv0FontOverridesBrowserTwemoji(test *testing.T) {
	root := test.TempDir()
	userFonts := filepath.Join(root, "user-fonts")
	browserFonts := filepath.Join(root, "firefox-fonts")
	if err := os.MkdirAll(userFonts, 0o755); err != nil {
		test.Fatal(err)
	}
	if err := os.MkdirAll(browserFonts, 0o755); err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userFonts, "OpenMojiCOLRv0.ttf"), buildSFNTWithTables(
		tableSpec{"COLR", []byte{0x00, 0x00}},
		tableSpec{"CPAL", []byte{0x00, 0x00}},
		tableSpec{"name", buildNameTable("OpenMoji")},
	), 0o644); err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(browserFonts, "TwemojiMozilla.ttf"), buildSFNTWithTables(
		tableSpec{"COLR", []byte{0x00, 0x00}},
		tableSpec{"CPAL", []byte{0x00, 0x00}},
		tableSpec{"name", buildNameTable("Twemoji Mozilla")},
	), 0o644); err != nil {
		test.Fatal(err)
	}

	view := fontview.New(filepath.Join(root, "data"), filepath.Join(root, "cache"), []string{userFonts}, []string{browserFonts}, filepath.Join(root, "conf.d"))
	emoji := view.EmojiFont()
	if !emoji.Color() || emoji.Family() != "OpenMoji" {
		test.Errorf("EmojiFont = %+v, want user-installed OpenMoji", emoji)
	}
}

func TestNonEmojiCOLRv0FontIsIgnored(test *testing.T) {
	root := test.TempDir()
	systemFonts := filepath.Join(root, "system-fonts")
	browserFonts := filepath.Join(root, "firefox-fonts")
	if err := os.MkdirAll(systemFonts, 0o755); err != nil {
		test.Fatal(err)
	}
	if err := os.MkdirAll(browserFonts, 0o755); err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(systemFonts, "NotoZnamennyMusicalNotation-Regular.ttf"), buildSFNTWithTables(
		tableSpec{"COLR", []byte{0x00, 0x00}},
		tableSpec{"CPAL", []byte{0x00, 0x00}},
		tableSpec{"name", buildNameTable("Noto Znamenny Musical Notation")},
	), 0o644); err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(browserFonts, "TwemojiMozilla.ttf"), buildSFNTWithTables(
		tableSpec{"COLR", []byte{0x00, 0x00}},
		tableSpec{"CPAL", []byte{0x00, 0x00}},
		tableSpec{"name", buildNameTable("Twemoji Mozilla")},
	), 0o644); err != nil {
		test.Fatal(err)
	}

	view := fontview.New(filepath.Join(root, "data"), filepath.Join(root, "cache"), []string{systemFonts}, []string{browserFonts}, filepath.Join(root, "conf.d"))
	emoji := view.EmojiFont()
	if !emoji.Color() || emoji.Family() != "Twemoji Mozilla" {
		test.Errorf("EmojiFont = %+v, want Twemoji Mozilla", emoji)
	}
}
