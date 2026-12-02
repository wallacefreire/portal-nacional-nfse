package main

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeADN func(*http.Request) (*http.Response, error)

func (fake fakeADN) RoundTrip(r *http.Request) (*http.Response, error) { return fake(r) }

func wrapXML(t *testing.T, content string) string {
	t.Helper()
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)
	if _, err := writer.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buffer.Bytes())
}

func TestRemoteNotes(t *testing.T) {
	cnpj := "11111111000191"
	cnpjFolder := filepath.Join(t.TempDir(), cnpj)
	divergent := `<NFSe><infNFSe><nNFSe>77</nNFSe><dhProc>2026-11-20T09:00:00-03:00</dhProc><DPS><infDPS><dCompet>2026-10-31</dCompet></infDPS></DPS></infNFSe></NFSe>`
	normal := `<NFSe><infNFSe><dhProc>2026-11-21T09:00:00-03:00</dhProc><DPS><infDPS><dCompet>2026-11-21</dCompet></infDPS></DPS></infNFSe></NFSe>`
	newKey, normalKey, savedKey := strings.Repeat("2", 50), strings.Repeat("3", 50), strings.Repeat("4", 50)
	savedPath := filepath.Join(cnpjFolder, "2026-11", folderTaken, savedKey+".xml")
	writeTestFile(t, savedPath)

	client := &http.Client{Transport: fakeADN(func(r *http.Request) (*http.Response, error) {
		answer := DistributionResponse{StatusProcessamento: "NENHUM_DOCUMENTO_LOCALIZADO"}
		if strings.HasSuffix(r.URL.Path, "/377") {
			answer = DistributionResponse{LoteDFe: []FiscalDocument{
				{NSU: 378, ChaveAcesso: newKey, TipoDocumento: "NFSE", ArquivoXml: wrapXML(t, divergent)},
				{NSU: 379, ChaveAcesso: normalKey, TipoDocumento: "NFSE", ArquivoXml: wrapXML(t, normal)},
				{NSU: 380, ChaveAcesso: savedKey, TipoDocumento: "NFSE", ArquivoXml: wrapXML(t, divergent)},
				{NSU: 381, ChaveAcesso: newKey, TipoDocumento: "EVENTO", ArquivoXml: wrapXML(t, "<evento><e101101></e101101></evento>")},
			}}
		}
		body, err := json.Marshal(answer)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body))}, err
	})}

	remote := &RemoteNotes{notes: map[remoteKey]remoteNote{}, cancelled: map[string]bool{}}
	if err := remote.fetch(client, 377, cnpjFolder, cnpj, nil); err != nil {
		t.Fatal(err)
	}

	summary := summarizeMonth(filepath.Dir(cnpjFolder), []string{cnpj}, "2026-11")
	remote.addCounts(summary, "2026-11")
	if summary[0].Taken != 3 || summary[0].Saved != 1 {
		t.Errorf("esperava 3 tomadas, 1 salva (a repetida não conta duas vezes): %+v", summary[0])
	}

	notes, err := remote.toReview("2026-11")
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || notes[0].Key != newKey || notes[0].Number != "77" {
		t.Errorf("notas para conferir: %+v", notes)
	}
	if remote.content(cnpj, newKey) == nil || !remote.isCancelled(newKey) || remote.isCancelled(normalKey) {
		t.Error("a nota nova devia abrir da memória e aparecer cancelada")
	}

	files := 0
	filepath.WalkDir(cnpjFolder, func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			files++
		}
		return err
	})
	if files != 1 {
		t.Errorf("a consulta não pode gravar nada: %d arquivos", files)
	}
}

func TestFinishIncomplete(t *testing.T) {
	task := &Task{Status: "rodando"}
	finishIncomplete(task, "pasta", IssueExpired, errors.New("vencido"))
	if task.Status != "pronto" || !strings.Contains(task.Warning, IssueExpired) {
		t.Errorf("com notas salvas devia mostrar com aviso: %+v", task)
	}

	task = &Task{Status: "rodando"}
	finishIncomplete(task, "", IssueExpired, errors.New("vencido"))
	if task.Status != "pendente" || task.Issue != IssueExpired {
		t.Errorf("sem notas salvas devia ser pendência: %+v", task)
	}
}
