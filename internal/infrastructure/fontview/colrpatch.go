package fontview

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"slices"

	"github.com/pan-daniel/line-proton/internal/infrastructure/filesystem"
)

const (
	sfntChecksumMagic     = uint32(0xB1B0AFBA)
	flagArgsAreXYValues   = uint16(0x0002)
	flagMoreComponents    = uint16(0x0020)
	maxpTrueTypeVersion   = uint32(0x00010000)
	compactEmojiUnitsPerM = uint16(512)
	scaledEmojiUnitsPerM  = uint16(400)
)

type rawTable struct {
	tag  string
	data []byte
}

type glyphSpan struct {
	start uint32
	end   uint32
}

type glyphMetrics struct {
	minimumX int16
	minimumY int16
	maximumX int16
	maximumY int16
	points   uint16
	contours uint16
}

type compositeStats struct {
	maxPoints     uint16
	maxContours   uint16
	maxComponents uint16
}

func PrepareColorFont(sourcePath, destinationPath string) error {
	raw, err := os.ReadFile(sourcePath)
	if err != nil {
		return err
	}
	patched, changed, err := SynthesizeBaseOutlines(raw)
	if err != nil || !changed {
		return cloneRegularFont(sourcePath, destinationPath)
	}
	return writeRegularFont(destinationPath, patched)
}

func NeedsColorFontPreparation(path string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	tables, valid := parseRawTables(raw)
	if !valid {
		return false
	}
	spans, colrData, usable := loadOutlineInputs(tables)
	if !usable {
		return false
	}
	return len(emptyBaseLayers(colrData, spans)) > 0 || hasCompactEmojiUPM(tables)
}

func hasCompactEmojiUPM(tables []rawTable) bool {
	headData := tablePayload(tables, "head")
	return len(headData) >= 20 && binary.BigEndian.Uint16(headData[18:20]) == compactEmojiUnitsPerM
}

func SynthesizeBaseOutlines(raw []byte) ([]byte, bool, error) {
	tables, valid := parseRawTables(raw)
	if !valid {
		return raw, false, nil
	}
	spans, colrData, usable := loadOutlineInputs(tables)
	if !usable {
		return raw, false, nil
	}
	baseLayers := emptyBaseLayers(colrData, spans)
	if len(baseLayers) == 0 && !hasCompactEmojiUPM(tables) {
		return raw, false, nil
	}
	glyfData := tablePayload(tables, "glyf")
	rebuiltGlyf, rebuiltLoca, stats := rebuildGlyfAndLoca(glyfData, spans, baseLayers)
	updated := replaceFontTables(tables, rebuiltGlyf, rebuiltLoca, stats)
	return assembleSFNT(raw[:4], updated), true, nil
}

func cloneRegularFont(sourcePath, destinationPath string) error {
	if err := os.MkdirAll(filepath.Dir(destinationPath), 0o755); err != nil {
		return err
	}
	_ = os.Remove(destinationPath)
	return filesystem.CloneFile(sourcePath, destinationPath, 0o644)
}

func writeRegularFont(destinationPath string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(destinationPath), 0o755); err != nil {
		return err
	}
	temporary := destinationPath + ".new"
	if err := os.WriteFile(temporary, content, 0o644); err != nil {
		return err
	}
	return os.Rename(temporary, destinationPath)
}

func parseRawTables(raw []byte) ([]rawTable, bool) {
	if len(raw) < 12 || !isTrueTypeSignature(raw[:4]) {
		return nil, false
	}
	tableCount := int(binary.BigEndian.Uint16(raw[4:6]))
	if tableCount == 0 || tableCount > 512 || 12+tableCount*16 > len(raw) {
		return nil, false
	}
	return extractRawTables(raw, tableCount)
}

func isTrueTypeSignature(signature []byte) bool {
	tag := string(signature)
	return tag == "\x00\x01\x00\x00" || tag == "true"
}

func extractRawTables(raw []byte, tableCount int) ([]rawTable, bool) {
	return collectRawTables(raw, 0, tableCount, make([]rawTable, 0, tableCount))
}

func collectRawTables(raw []byte, index, tableCount int, tables []rawTable) ([]rawTable, bool) {
	if index >= tableCount {
		return tables, true
	}
	entry, valid := extractSingleTable(raw, 12+index*16)
	if !valid {
		return nil, false
	}
	return collectRawTables(raw, index+1, tableCount, append(tables, entry))
}

func extractSingleTable(raw []byte, recordOffset int) (rawTable, bool) {
	offset := binary.BigEndian.Uint32(raw[recordOffset+8 : recordOffset+12])
	length := binary.BigEndian.Uint32(raw[recordOffset+12 : recordOffset+16])
	if uint64(offset)+uint64(length) > uint64(len(raw)) {
		return rawTable{}, false
	}
	return rawTable{
		tag:  string(raw[recordOffset : recordOffset+4]),
		data: slices.Clone(raw[offset : offset+length]),
	}, true
}

func loadOutlineInputs(tables []rawTable) ([]glyphSpan, []byte, bool) {
	headData := tablePayload(tables, "head")
	maxpData := tablePayload(tables, "maxp")
	locaData := tablePayload(tables, "loca")
	glyfData := tablePayload(tables, "glyf")
	colrData := tablePayload(tables, "COLR")
	if len(headData) < 54 || len(maxpData) < 32 || len(locaData) == 0 || len(glyfData) == 0 || len(colrData) < 14 {
		return nil, nil, false
	}
	if binary.BigEndian.Uint32(maxpData[:4]) != maxpTrueTypeVersion || binary.BigEndian.Uint16(colrData[:2]) != 0 {
		return nil, nil, false
	}
	glyphCount := int(binary.BigEndian.Uint16(maxpData[4:6]))
	locaFormat := int16(binary.BigEndian.Uint16(headData[50:52]))
	spans, valid := parseLocaSpans(locaData, glyphCount, locaFormat, uint32(len(glyfData)))
	return spans, colrData, valid
}

func tablePayload(tables []rawTable, tag string) []byte {
	index := slices.IndexFunc(tables, func(table rawTable) bool { return table.tag == tag })
	if index < 0 {
		return nil
	}
	return tables[index].data
}

func parseLocaSpans(locaData []byte, glyphCount int, locaFormat int16, glyfLength uint32) ([]glyphSpan, bool) {
	if glyphCount <= 0 {
		return nil, false
	}
	if locaFormat == 0 {
		return parseShortLoca(locaData, glyphCount, glyfLength)
	}
	if locaFormat == 1 {
		return parseLongLoca(locaData, glyphCount, glyfLength)
	}
	return nil, false
}

func parseShortLoca(locaData []byte, glyphCount int, glyfLength uint32) ([]glyphSpan, bool) {
	if (glyphCount+1)*2 > len(locaData) {
		return nil, false
	}
	return collectShortSpans(locaData, 0, glyphCount, glyfLength, make([]glyphSpan, glyphCount))
}

func collectShortSpans(locaData []byte, glyphIndex, glyphCount int, glyfLength uint32, spans []glyphSpan) ([]glyphSpan, bool) {
	if glyphIndex >= glyphCount {
		return spans, true
	}
	start := uint32(binary.BigEndian.Uint16(locaData[glyphIndex*2:glyphIndex*2+2])) * 2
	end := uint32(binary.BigEndian.Uint16(locaData[glyphIndex*2+2:glyphIndex*2+4])) * 2
	if start > end || end > glyfLength {
		return nil, false
	}
	spans[glyphIndex] = glyphSpan{start: start, end: end}
	return collectShortSpans(locaData, glyphIndex+1, glyphCount, glyfLength, spans)
}

func parseLongLoca(locaData []byte, glyphCount int, glyfLength uint32) ([]glyphSpan, bool) {
	if (glyphCount+1)*4 > len(locaData) {
		return nil, false
	}
	return collectLongSpans(locaData, 0, glyphCount, glyfLength, make([]glyphSpan, glyphCount))
}

func collectLongSpans(locaData []byte, glyphIndex, glyphCount int, glyfLength uint32, spans []glyphSpan) ([]glyphSpan, bool) {
	if glyphIndex >= glyphCount {
		return spans, true
	}
	start := binary.BigEndian.Uint32(locaData[glyphIndex*4 : glyphIndex*4+4])
	end := binary.BigEndian.Uint32(locaData[glyphIndex*4+4 : glyphIndex*4+8])
	if start > end || end > glyfLength {
		return nil, false
	}
	spans[glyphIndex] = glyphSpan{start: start, end: end}
	return collectLongSpans(locaData, glyphIndex+1, glyphCount, glyfLength, spans)
}

func emptyBaseLayers(colrData []byte, spans []glyphSpan) map[int][]uint16 {
	baseCount := int(binary.BigEndian.Uint16(colrData[2:4]))
	baseOffset := int(binary.BigEndian.Uint32(colrData[4:8]))
	layerOffset := int(binary.BigEndian.Uint32(colrData[8:12]))
	layerCount := int(binary.BigEndian.Uint16(colrData[12:14]))
	if baseOffset+baseCount*6 > len(colrData) || layerOffset+layerCount*4 > len(colrData) {
		return nil
	}
	result := map[int][]uint16{}
	for index := range baseCount {
		recordOffset := baseOffset + index*6
		recordEmptyBase(colrData, recordOffset, layerOffset, layerCount, spans, result)
	}
	return result
}

func recordEmptyBase(colrData []byte, recordOffset, layerOffset, layerCount int, spans []glyphSpan, result map[int][]uint16) bool {
	baseGlyph := int(binary.BigEndian.Uint16(colrData[recordOffset : recordOffset+2]))
	firstLayer := int(binary.BigEndian.Uint16(colrData[recordOffset+2 : recordOffset+4]))
	numLayers := int(binary.BigEndian.Uint16(colrData[recordOffset+4 : recordOffset+6]))
	if baseGlyph >= len(spans) || spans[baseGlyph].start != spans[baseGlyph].end || firstLayer+numLayers > layerCount {
		return false
	}
	layers := nonEmptyLayerGlyphs(colrData, layerOffset, firstLayer, numLayers, spans)
	if len(layers) == 0 {
		return false
	}
	result[baseGlyph] = layers
	return true
}

func nonEmptyLayerGlyphs(colrData []byte, layerOffset, firstLayer, numLayers int, spans []glyphSpan) []uint16 {
	layers := make([]uint16, 0, numLayers)
	for offset := range numLayers {
		position := layerOffset + (firstLayer+offset)*4
		layerGlyph := binary.BigEndian.Uint16(colrData[position : position+2])
		layers = appendNonEmptyGlyph(layers, layerGlyph, spans)
	}
	return layers
}

func appendNonEmptyGlyph(layers []uint16, layerGlyph uint16, spans []glyphSpan) []uint16 {
	if int(layerGlyph) >= len(spans) || spans[layerGlyph].start >= spans[layerGlyph].end {
		return layers
	}
	return append(layers, layerGlyph)
}

func rebuildGlyfAndLoca(glyfData []byte, spans []glyphSpan, baseLayers map[int][]uint16) ([]byte, []byte, compositeStats) {
	var glyfBuffer bytes.Buffer
	locaBuffer := make([]byte, (len(spans)+1)*4)
	stats := compositeStats{}
	for glyphIndex, span := range spans {
		binary.BigEndian.PutUint32(locaBuffer[glyphIndex*4:], uint32(glyfBuffer.Len()))
		record, updated := glyphRecordBytes(glyfData, spans, glyphIndex, span, baseLayers[glyphIndex], stats)
		stats = updated
		glyfBuffer.Write(record)
		padBufferToFour(&glyfBuffer)
	}
	binary.BigEndian.PutUint32(locaBuffer[len(spans)*4:], uint32(glyfBuffer.Len()))
	return glyfBuffer.Bytes(), locaBuffer, stats
}

func glyphRecordBytes(glyfData []byte, spans []glyphSpan, _ int, span glyphSpan, layers []uint16, stats compositeStats) ([]byte, compositeStats) {
	if len(layers) == 0 {
		return glyfData[span.start:span.end], stats
	}
	metrics := combinedLayerMetrics(glyfData, spans, layers)
	updated := compositeStats{
		maxPoints:     max(stats.maxPoints, metrics.points),
		maxContours:   max(stats.maxContours, metrics.contours),
		maxComponents: max(stats.maxComponents, uint16(len(layers))),
	}
	return buildCompositeGlyph(metrics, layers), updated
}

func combinedLayerMetrics(glyfData []byte, spans []glyphSpan, layers []uint16) glyphMetrics {
	combined := glyphMetrics{
		minimumX: math.MaxInt16,
		minimumY: math.MaxInt16,
		maximumX: math.MinInt16,
		maximumY: math.MinInt16,
	}
	for _, layerGlyph := range layers {
		combined = mergeMetrics(combined, inspectSimpleGlyph(glyfData[spans[layerGlyph].start:spans[layerGlyph].end]))
	}
	return normalizeEmptyBounds(combined)
}

func normalizeEmptyBounds(metrics glyphMetrics) glyphMetrics {
	if metrics.minimumX > metrics.maximumX {
		return glyphMetrics{}
	}
	return metrics
}

func mergeMetrics(left, right glyphMetrics) glyphMetrics {
	return glyphMetrics{
		minimumX: min(left.minimumX, right.minimumX),
		minimumY: min(left.minimumY, right.minimumY),
		maximumX: max(left.maximumX, right.maximumX),
		maximumY: max(left.maximumY, right.maximumY),
		points:   saturatingAddUint16(left.points, right.points),
		contours: saturatingAddUint16(left.contours, right.contours),
	}
}

func saturatingAddUint16(left, right uint16) uint16 {
	total := uint32(left) + uint32(right)
	if total > math.MaxUint16 {
		return math.MaxUint16
	}
	return uint16(total)
}

func inspectSimpleGlyph(record []byte) glyphMetrics {
	if len(record) < 10 {
		return glyphMetrics{}
	}
	contourCount := int16(binary.BigEndian.Uint16(record[0:2]))
	metrics := glyphMetrics{
		minimumX: int16(binary.BigEndian.Uint16(record[2:4])),
		minimumY: int16(binary.BigEndian.Uint16(record[4:6])),
		maximumX: int16(binary.BigEndian.Uint16(record[6:8])),
		maximumY: int16(binary.BigEndian.Uint16(record[8:10])),
	}
	if contourCount <= 0 || len(record) < 10+int(contourCount)*2 {
		return metrics
	}
	lastPointOffset := 10 + (int(contourCount)-1)*2
	metrics.contours = uint16(contourCount)
	metrics.points = binary.BigEndian.Uint16(record[lastPointOffset:lastPointOffset+2]) + 1
	return metrics
}

func buildCompositeGlyph(metrics glyphMetrics, layers []uint16) []byte {
	record := make([]byte, 10+len(layers)*6)
	binary.BigEndian.PutUint16(record[0:2], 0xFFFF)
	binary.BigEndian.PutUint16(record[2:4], uint16(metrics.minimumX))
	binary.BigEndian.PutUint16(record[4:6], uint16(metrics.minimumY))
	binary.BigEndian.PutUint16(record[6:8], uint16(metrics.maximumX))
	binary.BigEndian.PutUint16(record[8:10], uint16(metrics.maximumY))
	for index, layerGlyph := range layers {
		writeCompositeEntry(record[10+index*6:], layerGlyph, index+1 < len(layers))
	}
	return record
}

func writeCompositeEntry(target []byte, layerGlyph uint16, more bool) bool {
	flags := flagArgsAreXYValues
	if more {
		flags |= flagMoreComponents
	}
	binary.BigEndian.PutUint16(target[0:2], flags)
	binary.BigEndian.PutUint16(target[2:4], layerGlyph)
	target[4] = 0
	target[5] = 0
	return true
}

func replaceFontTables(tables []rawTable, glyfData, locaData []byte, stats compositeStats) []rawTable {
	updated := make([]rawTable, len(tables))
	for index, table := range tables {
		updated[index] = replaceSingleTable(table, glyfData, locaData, stats)
	}
	return updated
}

func replaceSingleTable(table rawTable, glyfData, locaData []byte, stats compositeStats) rawTable {
	switch table.tag {
	case "glyf":
		return rawTable{tag: "glyf", data: glyfData}
	case "loca":
		return rawTable{tag: "loca", data: locaData}
	case "head":
		return rawTable{tag: "head", data: patchHeadTable(table.data)}
	case "maxp":
		return rawTable{tag: "maxp", data: patchMaxpTable(table.data, stats)}
	}
	return table
}

func patchHeadTable(original []byte) []byte {
	copied := slices.Clone(original)
	binary.BigEndian.PutUint32(copied[8:12], 0)
	if binary.BigEndian.Uint16(copied[18:20]) == compactEmojiUnitsPerM {
		binary.BigEndian.PutUint16(copied[18:20], scaledEmojiUnitsPerM)
	}
	binary.BigEndian.PutUint16(copied[50:52], 1)
	return copied
}

func patchMaxpTable(original []byte, stats compositeStats) []byte {
	copied := slices.Clone(original)
	raiseUint16(copied[10:12], stats.maxPoints)
	raiseUint16(copied[12:14], stats.maxContours)
	raiseUint16(copied[28:30], stats.maxComponents)
	raiseUint16(copied[30:32], 1)
	return copied
}

func raiseUint16(target []byte, minimum uint16) bool {
	if binary.BigEndian.Uint16(target) < minimum {
		binary.BigEndian.PutUint16(target, minimum)
	}
	return true
}

func assembleSFNT(signature []byte, tables []rawTable) []byte {
	sorted := slices.Clone(tables)
	slices.SortFunc(sorted, func(left, right rawTable) int { return cmp.Compare(left.tag, right.tag) })
	header := sfntOffsetTable(signature, len(sorted))
	directorySize := 12 + len(sorted)*16
	var body bytes.Buffer
	directory := make([]byte, len(sorted)*16)
	headOffset := -1
	for index, table := range sorted {
		offset := uint32(directorySize + body.Len())
		headOffset = recordHeadOffset(headOffset, table.tag, int(offset))
		writeDirectoryEntry(directory[index*16:], table.tag, sfntTableChecksum(table.data), offset, uint32(len(table.data)))
		body.Write(table.data)
		padBufferToFour(&body)
	}
	assembled := slices.Concat(header, directory, body.Bytes())
	if headOffset >= 0 && headOffset+12 <= len(assembled) {
		adjustment := sfntChecksumMagic - sfntTableChecksum(assembled)
		binary.BigEndian.PutUint32(assembled[headOffset+8:headOffset+12], adjustment)
	}
	return assembled
}

func recordHeadOffset(current int, tag string, offset int) int {
	if tag == "head" {
		return offset
	}
	return current
}

func sfntOffsetTable(signature []byte, tableCount int) []byte {
	header := make([]byte, 12)
	copy(header[0:4], signature)
	searchRange, entrySelector := tableSearchParameters(tableCount)
	rangeShift := uint16(tableCount*16) - searchRange
	binary.BigEndian.PutUint16(header[4:6], uint16(tableCount))
	binary.BigEndian.PutUint16(header[6:8], searchRange)
	binary.BigEndian.PutUint16(header[8:10], entrySelector)
	binary.BigEndian.PutUint16(header[10:12], rangeShift)
	return header
}

func tableSearchParameters(tableCount int) (uint16, uint16) {
	return growPowerOfTwo(tableCount, 1, 0)
}

func growPowerOfTwo(limit, power, exponent int) (uint16, uint16) {
	if power*2 > limit {
		return uint16(power * 16), uint16(exponent)
	}
	return growPowerOfTwo(limit, power*2, exponent+1)
}

func writeDirectoryEntry(target []byte, tag string, checksum, offset, length uint32) bool {
	copy(target[0:4], tag)
	binary.BigEndian.PutUint32(target[4:8], checksum)
	binary.BigEndian.PutUint32(target[8:12], offset)
	binary.BigEndian.PutUint32(target[12:16], length)
	return true
}

func sfntTableChecksum(data []byte) uint32 {
	var total uint32
	for offset := 0; offset < len(data); offset += 4 {
		total += paddedUint32(data[offset:])
	}
	return total
}

func paddedUint32(slice []byte) uint32 {
	var chunk [4]byte
	copy(chunk[:], slice)
	return binary.BigEndian.Uint32(chunk[:])
}

func padBufferToFour(buffer *bytes.Buffer) bool {
	remainder := buffer.Len() % 4
	if remainder == 0 {
		return false
	}
	var padding [4]byte
	buffer.Write(padding[:4-remainder])
	return true
}
