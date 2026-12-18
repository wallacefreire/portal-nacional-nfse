package main

import (
	"errors"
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
