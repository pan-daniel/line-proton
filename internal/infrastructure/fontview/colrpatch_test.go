package fontview_test

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/pan-daniel/line-proton/internal/infrastructure/fontview"
)

func buildMinimalCOLRv0Font(emptyBase bool) []byte {
	head := make([]byte, 54)
	binary.BigEndian.PutUint16(head[18:20], 512)
	binary.BigEndian.PutUint16(head[50:52], 1)

	maxp := make([]byte, 32)
	binary.BigEndian.PutUint32(maxp[0:4], 0x00010000)
	binary.BigEndian.PutUint16(maxp[4:6], 3)

	layerOne := simpleGlyphBox(10, 20, 100, 120)
	layerTwo := simpleGlyphBox(50, -10, 200, 180)
	baseBytes := []byte{}
	if !emptyBase {
		baseBytes = simpleGlyphBox(0, 0, 50, 50)
	}

	glyf := append(append([]byte{}, baseBytes...), layerOne...)
	glyf = append(glyf, layerTwo...)

	loca := make([]byte, 4*4)
	offsetOne := uint32(len(baseBytes))
	offsetTwo := offsetOne + uint32(len(layerOne))
	offsetEnd := offsetTwo + uint32(len(layerTwo))
	binary.BigEndian.PutUint32(loca[0:4], 0)
	binary.BigEndian.PutUint32(loca[4:8], offsetOne)
	binary.BigEndian.PutUint32(loca[8:12], offsetTwo)
	binary.BigEndian.PutUint32(loca[12:16], offsetEnd)

	colr := make([]byte, 14+6+8)
	binary.BigEndian.PutUint16(colr[0:2], 0)
	binary.BigEndian.PutUint16(colr[2:4], 1)
	binary.BigEndian.PutUint32(colr[4:8], 14)
	binary.BigEndian.PutUint32(colr[8:12], 20)
	binary.BigEndian.PutUint16(colr[12:14], 2)
	binary.BigEndian.PutUint16(colr[14:16], 0)
	binary.BigEndian.PutUint16(colr[16:18], 0)
	binary.BigEndian.PutUint16(colr[18:20], 2)
	binary.BigEndian.PutUint16(colr[20:22], 1)
	binary.BigEndian.PutUint16(colr[22:24], 0)
	binary.BigEndian.PutUint16(colr[24:26], 2)
	binary.BigEndian.PutUint16(colr[26:28], 1)

	cpal := make([]byte, 12)
	return buildSFNTWithTables(
		tableSpec{"COLR", colr},
		tableSpec{"CPAL", cpal},
		tableSpec{"glyf", glyf},
		tableSpec{"head", head},
		tableSpec{"loca", loca},
		tableSpec{"maxp", maxp},
		tableSpec{"name", buildNameTable("Test Emoji")},
	)
}

func simpleGlyphBox(minX, minY, maxX, maxY int16) []byte {
	glyph := make([]byte, 16)
	binary.BigEndian.PutUint16(glyph[0:2], 1)
	binary.BigEndian.PutUint16(glyph[2:4], uint16(minX))
	binary.BigEndian.PutUint16(glyph[4:6], uint16(minY))
	binary.BigEndian.PutUint16(glyph[6:8], uint16(maxX))
	binary.BigEndian.PutUint16(glyph[8:10], uint16(maxY))
	binary.BigEndian.PutUint16(glyph[10:12], 3)
	return glyph
}

func TestSynthesizeBaseOutlinesPopulatesEmptyCOLRv0BaseGlyphs(test *testing.T) {
	original := buildMinimalCOLRv0Font(true)
	patched, changed, err := fontview.SynthesizeBaseOutlines(original)
	if err != nil {
		test.Fatal(err)
	}
	if !changed {
		test.Fatal("expected empty COLRv0 base glyph to be synthesized")
	}

	directory := test.TempDir()
	originalFile := filepath.Join(directory, "original.ttf")
	patchedFile := filepath.Join(directory, "patched.ttf")
	if err := os.WriteFile(originalFile, original, 0o644); err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(patchedFile, patched, 0o644); err != nil {
		test.Fatal(err)
	}
	if !fontview.NeedsColorFontPreparation(originalFile) {
		test.Error("original font should need color font preparation")
	}
	if fontview.NeedsColorFontPreparation(patchedFile) {
		test.Error("patched font should not need further preparation")
	}
	if fontview.InspectColorFormat(patchedFile) != fontview.COLRv0 {
		test.Error("patched font should remain valid COLRv0")
	}
	if name := fontview.ReadFamilyName(patchedFile); name != "Test Emoji" {
		test.Errorf("ReadFamilyName = %q, want Test Emoji", name)
	}
}

func TestSynthesizeBaseOutlinesSkipsFontsWithExistingOutlines(test *testing.T) {
	original := buildMinimalCOLRv0Font(false)
	patched, changed, err := fontview.SynthesizeBaseOutlines(original)
	if err != nil {
		test.Fatal(err)
	}
	if !changed {
		test.Fatal("compact 512-UPM emoji font should be scaled")
	}
	_, changedAgain, err := fontview.SynthesizeBaseOutlines(patched)
	if err != nil {
		test.Fatal(err)
	}
	if changedAgain {
		test.Error("already prepared font should not be rewritten")
	}
}
