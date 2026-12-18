package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestBranchCNPJ(t *testing.T) {
	cases := map[int]string{1: "11222333000181", 2: "11222333000262"}
	for order, want := range cases {
		if got := branchCNPJ("11222333", order); got != want {
			t.Errorf("ordem %d deu %s, esperava %s", order, got, want)
		}
	}
}

func TestDiscoverBranches(t *testing.T) {
	root := "11222333"
	withNotes := map[string]bool{branchCNPJ(root, 3): true, branchCNPJ(root, 5): true, branchCNPJ(root, 20): true}
	var asked []string
	found, err := discoverBranches(root, []string{branchCNPJ(root, 1)}, func(cnpj string) (bool, error) {
		asked = append(asked, cnpj)
		return withNotes[cnpj], nil
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{branchCNPJ(root, 3), branchCNPJ(root, 5)}; !slices.Equal(found, want) {
		t.Errorf("achou %v, esperava %v (a 0020 fica depois de 10 vazios seguidos)", found, want)
	}
	if slices.Contains(asked, branchCNPJ(root, 1)) {
		t.Error("perguntou pela matriz, que já era conhecida")
	}
	if len(asked) != 14 { // 0002 a 0015: 0004 é buraco antes da 0005, depois 0006-0015 são os 10 vazios
		t.Errorf("fez %d perguntas, esperava 14", len(asked))
	}
}

func TestDiscoverBranchesStopsOnError(t *testing.T) {
	root := "11222333"
	calls := 0
	found, err := discoverBranches(root, nil, func(cnpj string) (bool, error) {
		calls++
		if calls == 2 {
			return false, ErrUnavailable
		}
		return true, nil
	}, 0)
	if !errors.Is(err, ErrUnavailable) || len(found) != 1 || calls != 2 {
		t.Errorf("erro não pode virar 'não existe': achou %v, err %v, %d perguntas", found, err, calls)
	}
}

func TestOpenCatalogImportsCSVOnce(t *testing.T) {
	dir := t.TempDir()
	csvPath := filepath.Join(dir, "clientes.csv")
	os.WriteFile(csvPath, []byte("id;cnpj;nome\n1;11.222.333/0001-81;EMPRESA FICTICIA LTDA\n"), 0o644)
	config := Config{StatePath: filepath.Join(dir, "nsu.json"), ClientsCSV: csvPath}

	catalog, err := openCatalog(config)
	if err != nil || catalog.find("11222333") == nil {
		t.Fatalf("não importou o CSV: %v", err)
	}

	checked := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	catalog.addBranches("11222333", []string{"11222333000262"}, checked)
	catalog.add(&Company{Name: "NOVA PELO CERTIFICADO", Root: "44444444", CNPJs: []string{"44444444000144"}})

	os.Remove(csvPath) // daqui em diante o CSV não pode fazer falta
	reopened, err := openCatalog(config)
	if err != nil {
		t.Fatal(err)
	}
	company := reopened.find("11222333")
	if company == nil || len(company.CNPJs) != 2 || !company.BranchesChecked.Equal(checked) {
		t.Errorf("a filial achada ou a hora da busca se perdeu: %+v", company)
	}
	if reopened.find("44444444") == nil {
		t.Error("a empresa nova se perdeu ao reabrir")
	}
}

func TestAddBranchesNeverRemoves(t *testing.T) {
	original := &Company{Name: "EMPRESA FICTICIA LTDA", Root: "11222333", CNPJs: []string{"11222333000181", "11222333000262"}}
	catalog := newCatalog(map[string]*Company{original.Root: original})

	updated := catalog.addBranches(original.Root, nil, time.Time{})
	if len(updated.CNPJs) != 2 || !updated.BranchesChecked.IsZero() {
		t.Errorf("sem achado e com erro, nada podia mudar: %+v", updated)
	}
	if len(original.CNPJs) != 2 {
		t.Error("a empresa antiga foi alterada no lugar; o download pode estar lendo ela")
	}
}
