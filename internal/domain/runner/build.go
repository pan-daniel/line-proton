package runner

import (
	"slices"
	"strings"
)

const (
	BuildRecordName = "line-proton-build"
	buildRevision   = "1"
	colorEmojiMark  = "color-emoji"
)

type Build struct {
	revision   string
	colorEmoji bool
}

func CurrentBuild(colorEmoji bool) Build {
	return Build{revision: buildRevision, colorEmoji: colorEmoji}
}

func ParseBuild(raw string) Build {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return Build{}
	}
	return Build{revision: fields[0], colorEmoji: slices.Contains(fields[1:], colorEmojiMark)}
}

func (build Build) ColorEmoji() bool {
	return build.colorEmoji
}

func (build Build) String() string {
	if build.colorEmoji {
		return build.revision + " " + colorEmojiMark
	}
	return build.revision
}

func (build Build) isCurrent() bool {
	return build.revision == buildRevision
}
