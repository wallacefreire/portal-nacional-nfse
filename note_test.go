package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServeNote(t *testing.T) {
	cnpj := "11111111000191"
	key := strings.Repeat("1", 50)
	company := &Company{Root: "11111111", Name: "EMPRESA FICTICIA", CNPJs: []string{cnpj}}
	companies := newCatalog(map[string]*Company{company.Root: company})
	companyDir := t.TempDir()

	tasks[company.Root] = &Task{Root: company.Root, Status: "pronto", Folder: companyDir}
	t.Cleanup(func() { delete(tasks, company.Root) })

	write := func(path, content string) {
		t.Helper()
		writeTestFile(t, path)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(companyDir, cnpj, "2026-11", folderTaken, key+".xml"),
		`<NFSe xmlns="http://www.sped.fazenda.gov.br/nfse"><infNFSe><nNFSe>77</nNFSe><emit><xNome>PRESTADOR &lt;b&gt;</xNome></emit><DPS><infDPS><valores><vServPrest><vServ>12639.00</vServ></vServPrest></valores></infDPS></DPS></infNFSe></NFSe>`)

	get := func(query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		serveNote(w, httptest.NewRequest(http.MethodGet, "/nota?raiz=11111111&competencia=2026-11&"+query, nil), companies.find)
		return w
	}
	valid := "cnpj=" + cnpj + "&tipo=tomadas&chave=" + key

	body := get(valid).Body.String()
	if !strings.Contains(body, "Nota 77") || !strings.Contains(body, "R$ 12.639,00") {
		t.Errorf("página sem os dados da nota: %s", body)
	}
	if strings.Contains(body, "PRESTADOR <b>") || strings.Contains(body, `class="cancelada"`) {
		t.Error("texto do XML devia sair escapado e a nota não está cancelada")
	}

	download := get(valid + "&baixar=xml")
	if !strings.Contains(download.Header().Get("Content-Disposition"), key+".xml") ||
		!strings.HasPrefix(download.Body.String(), "<NFSe") {
		t.Error("baixar=xml devia entregar o arquivo original")
	}

	write(filepath.Join(companyDir, cnpj, "_eventos", key+"-9.xml"), "<evento><e101101></e101101></evento>")
	if !strings.Contains(get(valid).Body.String(), `class="cancelada"`) {
		t.Error("com evento de cancelamento devia avisar")
	}

	for _, query := range []string{
		"cnpj=" + cnpj + "&tipo=tomadas&chave=../../segredo",
		"cnpj=" + cnpj + "&tipo=..&chave=" + key,
		"cnpj=22222222000172&tipo=tomadas&chave=" + key,
	} {
		if code := get(query).Code; code != http.StatusBadRequest {
			t.Errorf("%s: deu %d, esperava 400", query, code)
		}
	}
}

func TestFormatMoney(t *testing.T) {
	for value, want := range map[string]string{
		"": "-", "5": "R$ 5,00", "5.3": "R$ 5,30", "100.50": "R$ 100,50", "1234567.89": "R$ 1.234.567,89",
	} {
		if got := formatMoney(value); got != want {
			t.Errorf("%q: deu %q, esperava %q", value, got, want)
		}
	}
}
