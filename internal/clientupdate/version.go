// Package clientupdate checks public releases only on explicit user request.
// It has no dependencies on the quota service or the local account settings.
package clientupdate

import (
	"errors"
	"slices"
	"strconv"
	"strings"
)

// Version matches the four unsigned 16-bit components of a Windows file version.
type Version struct{ parts [4]uint16 }

var errVersion = errors.New("无法识别版本号，已停止检查更新")

// ParseVersion accepts v0.1 and 0.1.0-style stable builds, never development tags.
func ParseVersion(s string) (Version, error) {
	var v Version
	if len(s) > len("v65535.65535.65535.65535") {
		return v, errVersion
	}
	parts := strings.Split(strings.TrimPrefix(s, "v"), ".")
	if len(parts) < 2 || len(parts) > len(v.parts) {
		return v, errVersion
	}
	for i, part := range parts {
		n, err := strconv.ParseUint(part, 10, 16)
		if err != nil || (len(part) > 1 && part[0] == '0') {
			return Version{}, errVersion
		}
		v.parts[i] = uint16(n)
	}
	return v, nil
}

func (v Version) Compare(other Version) int {
	return slices.Compare(v.parts[:], other.parts[:])
}

func (v Version) String() string {
	parts := make([]string, 0, len(v.parts))
	for _, n := range v.parts {
		parts = append(parts, strconv.Itoa(int(n)))
	}
	for len(parts) > 2 && parts[len(parts)-1] == "0" {
		parts = parts[:len(parts)-1]
	}
	return strings.Join(parts, ".")
}
