package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConsultSaved(t *testing.T) {
	config := Config{XMLBaseDir: t.TempDir()}
	company := &Company{Root: "11111111", Name: "EMPRESA FICTICIA", CNPJs: []string{"11111111000191", "11111111000272"}}
	t.Cleanup(func() { delete(tasks, company.Root) })

	if _, err := consultSaved(config, company); err == nil {
		t.Error("sem pasta no disco devia dar erro")
	}

	folder := filepath.Join(config.XMLBaseDir, "NOME DO CERTIFICADO_11111111")
	writeTestFile(t, filepath.Join(folder, company.CNPJs[0], "2026-11", folderTaken, "1.xml"))

	task, err := consultSaved(config, company)
	if err != nil {
		t.Fatal(err)
	}
	if task.Folder != folder || task.Status != "pronto" {
		t.Errorf("tarefa: %+v", task)
	}
	if _, err := notesToReview(task.Folder, company.CNPJs, "2026-11"); err != nil {
		t.Errorf("depois da consulta a conferência devia funcionar: %v", err)
	}
	if _, err := os.Stat(filepath.Join(folder, company.CNPJs[1])); !os.IsNotExist(err) {
		t.Error("consulta não devia criar pasta de filial nunca baixada")
	}

	tasks[company.Root].Status = "rodando"
	if _, err := consultSaved(config, company); err == nil {
		t.Error("com download da mesma empresa rodando devia recusar")
	}
	tasks[company.Root].Status = "pronto"

	if err := os.Mkdir(filepath.Join(config.XMLBaseDir, "OUTRO NOME_11111111"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := consultSaved(config, company); err == nil {
		t.Error("com duas pastas devia dar erro, não escolher uma")
	}
}
