package fontview

import (
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf16"
)

type ColorFormat int

const (
	NoColor ColorFormat = iota
	BitmapColor
	COLRv0
	IncompatibleColor
)

var (
	bitmapColorTags       = []string{"CBDT", "CBLC"}
	incompatibleColorTags = []string{"sbix", "SVG "}
	fontExtensions        = []string{".ttf", ".otf", ".ttc", ".otc", ".pfb", ".pfa", ".pcf", ".bdf", ".woff", ".woff2"}
)

func IsFontFile(name string) bool {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".pcf.gz") {
		return true
	}
	return slices.Contains(fontExtensions, filepath.Ext(lower))
}

func IsUnsafeColorFont(path string) bool {
	format := InspectColorFormat(path)
	return format == BitmapColor || format == IncompatibleColor
}

func IsBitmapColorFont(path string) bool {
	return InspectColorFormat(path) == BitmapColor
}

func IsCOLRv0Font(path string) bool {
	return InspectColorFormat(path) == COLRv0
}

func InspectColorFormat(path string) ColorFormat {
	file, err := os.Open(path)
	if err != nil {
		return NoColor
	}
	defer file.Close()
	return readerColorFormat(file)
}

func readerColorFormat(reader io.ReadSeeker) ColorFormat {
	header := make([]byte, 12)
	if _, err := io.ReadFull(reader, header); err != nil {
		return NoColor
	}
	if string(header[:4]) == "ttcf" {
		return collectionColorFormat(reader, binary.BigEndian.Uint32(header[8:12]))
	}
	return sfntColorFormat(reader, 0)
}

func collectionColorFormat(reader io.ReadSeeker, fontCount uint32) ColorFormat {
	if fontCount == 0 || fontCount > 512 {
		return NoColor
	}
	offsets := make([]byte, int(fontCount)*4)
	if _, err := io.ReadFull(reader, offsets); err != nil {
		return NoColor
	}
	return combinedCollectionFormat(reader, offsets, 0, NoColor)
}

func combinedCollectionFormat(reader io.ReadSeeker, offsets []byte, position int, best ColorFormat) ColorFormat {
	if position+4 > len(offsets) {
		return best
	}
	offset := int64(binary.BigEndian.Uint32(offsets[position : position+4]))
	found := sfntColorFormat(reader, offset)
	if found == IncompatibleColor {
		return IncompatibleColor
	}
	if found == BitmapColor {
		best = BitmapColor
	}
	if found == COLRv0 && best == NoColor {
		best = COLRv0
	}
	return combinedCollectionFormat(reader, offsets, position+4, best)
}

type tableEntry struct {
	tag    string
	offset uint32
	length uint32
}

func sfntColorFormat(reader io.ReadSeeker, offset int64) ColorFormat {
	entries, valid := readSFNTTables(reader, offset)
	if !valid {
		return NoColor
	}
	if hasAnyTable(entries, incompatibleColorTags) {
		return IncompatibleColor
	}
	if hasAnyTable(entries, bitmapColorTags) {
		return BitmapColor
	}
	colr, hasCOLR := findTable(entries, "COLR")
	_, hasCPAL := findTable(entries, "CPAL")
	if !hasCOLR || !hasCPAL {
		return NoColor
	}
	return colrTableFormat(reader, colr.offset)
}

func colrTableFormat(reader io.ReadSeeker, tableOffset uint32) ColorFormat {
	if _, err := reader.Seek(int64(tableOffset), io.SeekStart); err != nil {
		return IncompatibleColor
	}
	versionBytes := make([]byte, 2)
	if _, err := io.ReadFull(reader, versionBytes); err != nil {
		return IncompatibleColor
	}
	if binary.BigEndian.Uint16(versionBytes) == 0 {
		return COLRv0
	}
	return IncompatibleColor
}

func readSFNTTables(reader io.ReadSeeker, offset int64) ([]tableEntry, bool) {
	if _, err := reader.Seek(offset, io.SeekStart); err != nil {
		return nil, false
	}
	header := make([]byte, 12)
	if _, err := io.ReadFull(reader, header); err != nil || !isSFNTSignature(header[:4]) {
		return nil, false
	}
	tableCount := int(binary.BigEndian.Uint16(header[4:6]))
	if tableCount == 0 || tableCount > 512 {
		return nil, false
	}
	records := make([]byte, tableCount*16)
	if _, err := io.ReadFull(reader, records); err != nil {
		return nil, false
	}
	return decodeTableEntries(records), true
}

func decodeTableEntries(records []byte) []tableEntry {
	entries := make([]tableEntry, 0, len(records)/16)
	for position := 0; position+16 <= len(records); position += 16 {
		entries = append(entries, tableEntry{
			tag:    string(records[position : position+4]),
			offset: binary.BigEndian.Uint32(records[position+8 : position+12]),
			length: binary.BigEndian.Uint32(records[position+12 : position+16]),
		})
	}
	return entries
}

func isSFNTSignature(signature []byte) bool {
	tag := string(signature)
	return tag == "\x00\x01\x00\x00" || tag == "OTTO" || tag == "true" || tag == "typ1"
}

func hasAnyTable(entries []tableEntry, tags []string) bool {
	return slices.ContainsFunc(entries, func(entry tableEntry) bool {
		return slices.Contains(tags, entry.tag)
	})
}

func findTable(entries []tableEntry, tag string) (tableEntry, bool) {
	index := slices.IndexFunc(entries, func(entry tableEntry) bool { return entry.tag == tag })
	if index < 0 {
		return tableEntry{}, false
	}
	return entries[index], true
}

func ReadFamilyName(path string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	entries, valid := readSFNTTables(file, 0)
	if !valid {
		return ""
	}
	nameTable, found := findTable(entries, "name")
	if !found || nameTable.length < 6 || nameTable.length > 1<<20 {
		return ""
	}
	if _, err := file.Seek(int64(nameTable.offset), io.SeekStart); err != nil {
		return ""
	}
	raw := make([]byte, nameTable.length)
	if _, err := io.ReadFull(file, raw); err != nil {
		return ""
	}
	return extractFamilyFromNameTable(raw)
}

func extractFamilyFromNameTable(raw []byte) string {
	count := int(binary.BigEndian.Uint16(raw[2:4]))
	storageOffset := int(binary.BigEndian.Uint16(raw[4:6]))
	if 6+count*12 > len(raw) || storageOffset > len(raw) {
		return ""
	}
	preferred := findNameRecord(raw, count, storageOffset, 3)
	if preferred != "" {
		return preferred
	}
	return findNameRecord(raw, count, storageOffset, 1)
}

func findNameRecord(raw []byte, count, storageOffset int, wantedPlatform uint16) string {
	return scanNameRecord(raw, 0, count, storageOffset, wantedPlatform)
}

func scanNameRecord(raw []byte, index, count, storageOffset int, wantedPlatform uint16) string {
	if index >= count {
		return ""
	}
	base := 6 + index*12
	platform := binary.BigEndian.Uint16(raw[base : base+2])
	nameID := binary.BigEndian.Uint16(raw[base+6 : base+8])
	length := int(binary.BigEndian.Uint16(raw[base+8 : base+10]))
	offset := int(binary.BigEndian.Uint16(raw[base+10 : base+12]))
	start := storageOffset + offset
	if platform == wantedPlatform && nameID == 1 && length > 0 && start+length <= len(raw) {
		return decodeNameString(platform, raw[start:start+length])
	}
	return scanNameRecord(raw, index+1, count, storageOffset, wantedPlatform)
}

func decodeNameString(platform uint16, raw []byte) string {
	if platform == 1 {
		return strings.TrimSpace(string(raw))
	}
	units := make([]uint16, 0, len(raw)/2)
	for position := 0; position+2 <= len(raw); position += 2 {
		units = append(units, binary.BigEndian.Uint16(raw[position:position+2]))
	}
	return strings.TrimSpace(string(utf16.Decode(units)))
}

func KnownMonochromeEmojiFamily(path string) string {
	lower := strings.ToLower(filepath.Base(path))
	if strings.Contains(lower, "color") || InspectColorFormat(path) != NoColor {
		return ""
	}
	switch {
	case strings.Contains(lower, "symbola"):
		return "Symbola"
	case strings.Contains(lower, "notoemoji") || strings.Contains(lower, "noto-emoji"):
		return "Noto Emoji"
	case lower == "dejavusans.ttf":
		return "DejaVu Sans"
	}
	return ""
}
