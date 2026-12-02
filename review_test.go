package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestNotesToReview(t *testing.T) {
	companyDir := t.TempDir()
	cnpj := "11111111000191"
	write := func(folder, direction, number, issue, competence string) {
		t.Helper()
		path := filepath.Join(companyDir, cnpj, folder, direction, number+".xml")
		writeTestFile(t, path)
		content := fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?><NFSe xmlns="http://www.sped.fazenda.gov.br/nfse"><infNFSe><nNFSe>%s</nNFSe><dhProc>%sT09:00:00-03:00</dhProc><emit><xNome>PRESTADOR FICTICIO</xNome></emit><DPS><infDPS><dCompet>%s</dCompet><toma><xNome>TOMADOR FICTICIO</xNome></toma><valores><vServPrest><vServ>100.50</vServ></vServPrest></valores></infDPS></DPS></infNFSe></NFSe>`,
			number, issue, competence)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("2026-11", folderTaken, "1", "2026-11-02", "2026-10-31")
	write("2026-11", folderTaken, "2", "2026-11-05", "2026-11-05")
	write("2026-12", folderProvided, "3", "2026-12-01", "2026-11-30")
	write("2026-12", folderTaken, "4", "2026-12-02", "2026-10-31")
	write("2026-10", folderTaken, "5", "2026-10-02", "2026-09-30")

	if _, err := notesToReview(companyDir, []string{cnpj}, "2026-11"); err == nil {
		t.Error("sem as notas organizadas por emissão devia dar erro, não lista incompleta")
	}
	writeTestFile(t, filepath.Join(companyDir, cnpj, regroupedMarker))

	notes, err := notesToReview(companyDir, []string{cnpj, "11111111000272"}, "2026-11")
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 2 || notes[0].Number != "1" || notes[1].Number != "3" {
		t.Fatalf("esperava as notas 1 e 3, veio %+v", notes)
	}
	if notes[0].Partner != "PRESTADOR FICTICIO" || notes[1].Partner != "TOMADOR FICTICIO" {
		t.Errorf("parceiros: %q e %q", notes[0].Partner, notes[1].Partner)
	}
	if notes[0].Value != "100.50" || notes[0].IssueMonth != "2026-11" || notes[0].CompetenceMonth != "2026-10" {
		t.Errorf("nota 1: %+v", notes[0])
	}
}
