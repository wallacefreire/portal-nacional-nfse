package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSavedFolder(t *testing.T) {
	base := t.TempDir()
	company := &Company{Root: "11111111", Name: "EMPRESA FICTICIA", CNPJs: []string{"11111111000191", "11111111000272"}}

	if _, err := savedFolder(base, company); !errors.Is(err, errNothingSaved) {
		t.Errorf("sem pasta no disco esperava errNothingSaved, veio %v", err)
	}

	want := filepath.Join(base, "NOME DO CERTIFICADO_11111111")
	writeTestFile(t, filepath.Join(want, company.CNPJs[0], "2026-11", folderTaken, "1.xml"))

	folder, err := savedFolder(base, company)
	if err != nil || folder != want {
		t.Fatalf("pasta %q, erro %v", folder, err)
	}
	if _, err := notesToReview(folder, company.CNPJs, "2026-11"); err != nil {
		t.Errorf("a conferência devia funcionar: %v", err)
	}
	if _, err := os.Stat(filepath.Join(folder, company.CNPJs[1])); !os.IsNotExist(err) {
		t.Error("não devia criar pasta de filial nunca baixada")
	}

	if err := os.Mkdir(filepath.Join(base, "OUTRO NOME_11111111"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := savedFolder(base, company); err == nil {
		t.Error("com duas pastas devia dar erro, não escolher uma")
	}
}

func TestReserveTaskOneAtATime(t *testing.T) {
	first := &Company{Root: "11111111", Name: "EMPRESA FICTICIA"}
	second := &Company{Root: "22222222", Name: "OUTRA FICTICIA"}
	t.Cleanup(func() { delete(tasks, first.Root); delete(tasks, second.Root) })

	if _, err := reserveTask(first); err != nil {
		t.Fatal(err)
	}
	if _, err := reserveTask(second); err == nil {
		t.Error("com uma busca rodando devia recusar a segunda")
	}
}
