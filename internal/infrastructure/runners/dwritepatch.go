package runners

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	colorEnumBodyOffset = 0x12
	colorEnumWindowSize = 0x72
)

var (
	colorEnumPrologue = []byte{
		0x55, 0x56, 0x53,
		0x48, 0x83, 0xec, 0x30,
		0x48, 0x8d, 0x6c, 0x24, 0x30,
		0x48, 0x89, 0xcb,
		0x48, 0x89, 0xd6,
	}
	colorEnumCheckPrefix = []byte{0x8b, 0x43, 0x2c, 0x85, 0xc0, 0x74}
	colorEnumReturnRun   = []byte{0x48, 0x83, 0xc3, 0x20, 0x31, 0xc0, 0x48, 0x89, 0x1e}
	colorEnumInvalidErr  = []byte{0x31, 0xdb, 0xb8, 0x9f, 0x13, 0x07, 0x80}
	colorEnumAutoAdvance = []byte{
		0x8b, 0x43, 0x2c,
		0x85, 0xc0,
		0x75, 0x16,
		0x48, 0x89, 0xd9,
		0x48, 0x8d, 0x54, 0x24, 0x28,
		0x48, 0x8b, 0x03,
		0xff, 0x50, 0x18,
		0x8b, 0x43, 0x2c,
		0x85, 0xc0,
		0x74, 0x12,
		0x90,
		0x48, 0x83, 0xc3, 0x20,
		0x31, 0xc0,
		0x48, 0x89, 0x1e,
		0x48, 0x83, 0xc4, 0x30,
		0x5b, 0x5e, 0x5d, 0xc3,
		0x31, 0xdb,
		0xb8, 0x9f, 0x13, 0x07, 0x80,
		0xeb, 0xec,
	}
)

func PatchDWriteColorEnumFile(path string) (bool, error) {
	original, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	patched, changed := PatchDWriteColorEnumBytes(original)
	if !changed {
		return false, nil
	}
	return true, writeReplacedFile(path, patched)
}

func PatchDWriteColorEnumBytes(binary []byte) ([]byte, bool) {
	updated := bytes.Clone(binary)
	changed := patchAllColorEnum(updated, 0, false)
	if !changed {
		return binary, false
	}
	return updated, true
}

func patchAllColorEnum(binary []byte, start int, changed bool) bool {
	offset, found := findColorEnumGetCurrentRun(binary, start)
	if !found {
		return changed
	}
	bodyStart := offset + colorEnumBodyOffset
	bodyEnd := offset + colorEnumWindowSize
	copy(binary[bodyStart:], colorEnumAutoAdvance)
	fillWithNOP(binary[bodyStart+len(colorEnumAutoAdvance) : bodyEnd])
	return patchAllColorEnum(binary, bodyEnd, true)
}

func findColorEnumGetCurrentRun(binary []byte, start int) (int, bool) {
	if start >= len(binary) {
		return 0, false
	}
	relative := bytes.Index(binary[start:], colorEnumPrologue)
	if relative < 0 {
		return 0, false
	}
	candidate := start + relative
	if matchesColorEnumWindow(binary, candidate) {
		return candidate, true
	}
	return findColorEnumGetCurrentRun(binary, candidate+1)
}

func matchesColorEnumWindow(binary []byte, offset int) bool {
	if offset+colorEnumWindowSize > len(binary) {
		return false
	}
	window := binary[offset : offset+colorEnumWindowSize]
	checkPos := bytes.Index(window, colorEnumCheckPrefix)
	if checkPos < colorEnumBodyOffset || checkPos+len(colorEnumCheckPrefix)+1+len(colorEnumReturnRun) > len(window) {
		return false
	}
	afterBranch := checkPos + len(colorEnumCheckPrefix) + 1
	return bytes.HasPrefix(window[afterBranch:], colorEnumReturnRun) &&
		bytes.Contains(window[afterBranch:], colorEnumInvalidErr)
}

func fillWithNOP(slice []byte) bool {
	for index := range slice {
		slice[index] = 0x90
	}
	return true
}

func writeReplacedFile(path string, content []byte) error {
	temporary := path + ".patched"
	if err := os.WriteFile(temporary, content, 0o755); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}

func dwriteBinaryPath(runnerDirectory string) string {
	return filepath.Join(runnerDirectory, "files", "lib", "wine", "x86_64-windows", "dwrite.dll")
}
