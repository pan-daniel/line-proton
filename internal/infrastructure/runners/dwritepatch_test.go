package runners

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestPatchDWriteColorEnumReplacesGuardAndIsIdempotent(test *testing.T) {
	sampleHex := "5556534883ec30488d6c24304889cb4889d6" +
		"f605878b040008751d" +
		"8b432c85c074464883c32031c048891e4883c4305b5e5dc3" +
		"0f1f44000048895424284c8d0d40b404004c8d054567050048894c2420488d15498b0400b903000000e88f690400ebb8" +
		"0f1f44000031dbb89f130780ebb790909090"
	sample, err := hex.DecodeString(sampleHex)
	if err != nil {
		test.Fatal(err)
	}
	binary := append(append([]byte{0x90, 0x90}, sample...), 0x90, 0x90)
	binary = append(binary, sample...)
	binary = append(binary, 0x90, 0x90)

	patched, changed := PatchDWriteColorEnumBytes(binary)
	if !changed {
		test.Fatal("expected colorglyphenum_GetCurrentRun sample to be patched")
	}
	if len(patched) != len(binary) {
		test.Fatalf("length changed from %d to %d", len(binary), len(patched))
	}
	_, changedAgain := PatchDWriteColorEnumBytes(patched)
	if changedAgain {
		test.Error("patching an already-patched binary should be a no-op")
	}
}

func TestPatchDWriteColorEnumFileHandlesMissingFile(test *testing.T) {
	changed, err := PatchDWriteColorEnumFile(filepath.Join(test.TempDir(), "missing.dll"))
	if err != nil || changed {
		test.Errorf("PatchDWriteColorEnumFile = (%v, %v), want (false, nil)", changed, err)
	}
	unmatched := filepath.Join(test.TempDir(), "other.dll")
	if err := os.WriteFile(unmatched, []byte("not dwrite"), 0o644); err != nil {
		test.Fatal(err)
	}
	changed, err = PatchDWriteColorEnumFile(unmatched)
	if err != nil || changed {
		test.Errorf("PatchDWriteColorEnumFile(unmatched) = (%v, %v), want (false, nil)", changed, err)
	}
}
