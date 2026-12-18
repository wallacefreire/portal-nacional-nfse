package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBelongsToRoot(t *testing.T) {
	cases := []struct {
		commonName string
		want       bool
	}{
		{"EMPRESA EXEMPLO LTDA:11111111000191", true},
		{"EMPRESA EXEMPLO LTDA:22222222000172", false},
		{"JOAO EXEMPLO:11111111111", false},
		{"11111111000191 SEM SEPARADOR", false},
		{"EMPRESA EXEMPLO LTDA", false},
	}
	for _, test := range cases {
		if got := belongsToRoot(test.commonName, "11111111"); got != test.want {
			t.Errorf("belongsToRoot(%q) deu %v, esperava %v", test.commonName, got, test.want)
		}
	}
	if belongsToRoot("EMPRESA EXEMPLO LTDA:11111111000191", "") {
		t.Error("raiz vazia não pode casar com qualquer certificado")
	}
}

func TestCompanyOf(t *testing.T) {
	company := companyOf("EMPRESA NOVA LTDA:44444444000144")
	if company == nil || company.Name != "EMPRESA NOVA LTDA" || company.Root != "44444444" ||
		len(company.CNPJs) != 1 || company.CNPJs[0] != "44444444000144" {
		t.Errorf("companyOf deu %+v", company)
	}
	if company := companyOf("JOAO EXEMPLO:11111111111"); company != nil {
		t.Errorf("e-CPF não é empresa, veio %+v", company)
	}
	if company := companyOf(":44444444000144"); company == nil || company.Name != "44444444" {
		t.Errorf("sem nome, esperava a raiz no lugar, veio %+v", company)
	}
}

func TestCatalogKeepsCSVCompany(t *testing.T) {
	fromCSV := &Company{Name: "DO CSV", Root: "44444444", CNPJs: []string{"44444444000144", "44444444000225"}}
	catalog := newCatalog(map[string]*Company{fromCSV.Root: fromCSV})

	catalog.add(companyOf("NOME DO CERTIFICADO:44444444000144"))
	catalog.add(companyOf("ALFA NOVA LTDA:55555555000155"))

	if catalog.find("44444444") != fromCSV {
		t.Error("o certificado não pode trocar a empresa do CSV, que tem as filiais")
	}
	list := catalog.sorted()
	if len(list) != 2 || list[0].Name != "ALFA NOVA LTDA" {
		t.Errorf("esperava a nova na lista, em ordem de nome: %+v", list)
	}
}

func TestMissingPowerShellIsExplained(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "EMPRESA EXEMPLO 11111111000191 senha abcd1234.pfx"), []byte("invalido"), 0o644)
	t.Setenv("PATH", "")

	_, _, err := clientForRoot(Config{CertificatesDir: dir, ConvertedDir: filepath.Join(dir, "conv")}, "11111111")
	if !errors.Is(err, ErrInvalidCertificate) || !strings.Contains(err.Error(), "PowerShell 7") {
		t.Errorf("deveria explicar que falta o PowerShell 7: %v", err)
	}
	if strings.Contains(err.Error(), "abcd1234") {
		t.Error("a senha apareceu na mensagem")
	}
}

func TestCompanyNotActiveAsksForCertiSeguro(t *testing.T) {
	dir := t.TempDir()
	for _, certDir := range []string{"", dir, filepath.Join(dir, "nao-existe")} {
		_, _, err := clientForRoot(Config{CertificatesDir: certDir, ConvertedDir: dir}, "11111111")
		if !errors.Is(err, ErrNoCertificate) {
			t.Errorf("pasta %q: esperava ErrNoCertificate, veio %v", certDir, err)
			continue
		}
		if issueKind(err) != IssueNoCertificate || !strings.Contains(err.Error(), "CertiSeguro") {
			t.Errorf("pasta %q: a mensagem não orienta a pessoa: %v", certDir, err)
		}
	}
}
