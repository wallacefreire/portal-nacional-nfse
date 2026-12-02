package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRegroupByIssueMonth(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "11111111000191")
	write := func(month, direction, name, content string) {
		t.Helper()
		path := filepath.Join(folder, month, direction, name)
		writeTestFile(t, path)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	november := `<NFSe><dhProc>2026-11-02T20:33:12-03:00</dhProc><dCompet>2026-10-31</dCompet></NFSe>`

	write("2026-10", folderTaken, "atrasada.xml", november)
	write("2026-11", folderTaken, "certa.xml", november)
	write("2026-09", folderProvided, "prestada.xml", november)
	write("2026-08", folderTaken, "sem-emissao.xml", "<NFSe/>")
	writeTestFile(t, filepath.Join(folder, "_eventos", "evento.xml"))

	if err := regroupByIssueMonth(folder); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{
		filepath.Join("2026-11", folderTaken, "atrasada.xml"),
		filepath.Join("2026-11", folderTaken, "certa.xml"),
		filepath.Join("2026-11", folderProvided, "prestada.xml"),
		filepath.Join("2026-08", folderTaken, "sem-emissao.xml"),
		filepath.Join("_eventos", "evento.xml"),
		regroupedMarker,
	} {
		if _, err := os.Stat(filepath.Join(folder, path)); err != nil {
			t.Errorf("devia existir %s: %v", path, err)
		}
	}

	for _, month := range []string{"2026-10", "2026-09"} {
		if _, err := os.Stat(filepath.Join(folder, month)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("a pasta %s ficou vazia e devia sumir", month)
		}
	}
}
