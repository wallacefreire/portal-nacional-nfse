package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseCents(t *testing.T) {
	for value, want := range map[string]int64{"1234.50": 123450, "1234.5": 123450, "10": 1000, "0.07": 7} {
		if got, err := parseCents(value); err != nil || got != want {
			t.Errorf("%q: deu %d (%v), esperava %d", value, got, err, want)
		}
	}
	for _, value := range []string{"", "abc", "1,50", "-1.00", "1.234"} {
		if _, err := parseCents(value); err == nil {
			t.Errorf("%q devia dar erro", value)
		}
	}
}

func TestAddTotals(t *testing.T) {
	cnpj, month := "11111111000191", "2026-11"
	companyDir := t.TempDir()
	cnpjFolder := filepath.Join(companyDir, cnpj)
	noteWith := func(value string) string {
		return "<NFSe><infNFSe><DPS><infDPS><valores><vServPrest><vServ>" + value +
			"</vServ></vServPrest></valores></infDPS></DPS></infNFSe></NFSe>"
	}
	write := func(path, content string) {
		t.Helper()
		writeTestFile(t, path)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	key := func(digit string) string { return strings.Repeat(digit, 50) }
	taken := filepath.Join(cnpjFolder, month, folderTaken)
	provided := filepath.Join(cnpjFolder, month, folderProvided)

	write(filepath.Join(taken, key("1")+".xml"), noteWith("100.10"))
	write(filepath.Join(taken, key("2")+".xml"), noteWith("200.20"))
	write(filepath.Join(taken, key("3")+".xml"), noteWith("999.00"))
	write(filepath.Join(taken, key("4")+".xml"), noteWith("888.00"))
	write(filepath.Join(provided, key("5")+".xml"), "<NFSe/>")
	write(filepath.Join(cnpjFolder, "_eventos", key("3")+"-9.xml"), "<evento><e101101></e101101></evento>")
	write(filepath.Join(cnpjFolder, "_eventos", key("2")+"-8.xml"), "<evento><e202201></e202201></evento>")

	remote := &RemoteNotes{
		notes: map[remoteKey]remoteNote{
			{cnpj, key("6")}: {month: month, direction: folderTaken, cents: 1},
			{cnpj, key("7")}: {month: "2026-12", direction: folderTaken, cents: 5000},
		},
		cancelled: map[string]bool{key("4"): true},
	}

	summary := summarizeMonth(companyDir, []string{cnpj, "11111111000272"}, month)
	addTotals(summary, month, remote)

	if want := (MonthTotal{Cents: 30031, Cancelled: 2}); summary[0].TakenTotal != want {
		t.Errorf("tomadas: %+v, esperava %+v", summary[0].TakenTotal, want)
	}
	if want := (MonthTotal{Unread: 1}); summary[0].ProvidedTotal != want {
		t.Errorf("nota sem valor não pode virar zero calada: %+v", summary[0].ProvidedTotal)
	}
	if summary[1].TakenTotal != (MonthTotal{}) {
		t.Errorf("filial sem notas: %+v", summary[1].TakenTotal)
	}

	addTotals(summarizeMonth(companyDir, []string{cnpj}, month), month, nil)
}
