package main

import (
	"crypto/sha256"
	"errors"
	"io/fs"
	"testing"
)

func TestUpdateRecoveryDoesNotOverwriteUnrelatedFiles(t *testing.T) {
	old := sha256.Sum256([]byte("old"))
	candidate := sha256.Sum256([]byte("candidate"))
	unexpected := sha256.Sum256([]byte("unrelated"))
	empty := [sha256.Size]byte{}
	cases := []struct {
		name    string
		current [sha256.Size]byte
		err     error
		want    updateRecovery
	}{
		{"old already intact", old, nil, keepUpdateTarget},
		{"installed candidate failed", candidate, nil, restoreUpdateBackup},
		{"replacement missing", empty, &fs.PathError{Err: fs.ErrNotExist}, restoreUpdateBackup},
		{"external replacement", unexpected, nil, refuseUpdateRecovery},
		{"path unreadable", candidate, &fs.PathError{Err: fs.ErrPermission}, refuseUpdateRecovery},
		{"unexpected system error", empty, errors.New("device removed"), refuseUpdateRecovery},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := planUpdateRecovery(c.current, c.err, old, candidate); got != c.want {
				t.Fatalf("plan = %v, want %v", got, c.want)
			}
		})
	}
}
