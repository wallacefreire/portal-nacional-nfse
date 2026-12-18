package main

import (
	"encoding/csv"
	"fmt"
	"os"
	"strings"
	"time"
)

// Company é uma empresa da lista. As tags são as do empresas.json em disco: não renomeie.
// Depois de entrar no Catalog, uma Company não é mais alterada (o download pode estar lendo);
// mudar é trocar por uma cópia.
type Company struct {
	Name  string   `json:"nome"`
	Root  string   `json:"raiz"`
	CNPJs []string `json:"cnpjs"`
	// BranchesChecked é quando as filiais foram procuradas no ADN pela última vez, sem erro.
	BranchesChecked time.Time `json:"filiaisProcuradas,omitzero"`
}

// csvWait is how long loadCompanies keeps trying: at logon the program starts before Google Drive
// has mounted G: (or downloaded the file), and the read fails with "file not found".
var csvWait = 5 * time.Minute

// loadCompanies reads the clients CSV, trying again every 10 seconds for up to csvWait.
func loadCompanies(path string) (map[string]*Company, error) {
	deadline := time.Now().Add(csvWait)
	for {
		companies, err := readCompanies(path)
		if err == nil || time.Now().After(deadline) {
			return companies, err
		}
		time.Sleep(10 * time.Second)
	}
}

func readCompanies(path string) (map[string]*Company, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("abrindo o CSV: %w", err)
	}
	defer file.Close()

	reader := csv.NewReader(file)
	reader.Comma = ';'
	reader.FieldsPerRecord = -1

	rows, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("lendo o CSV: %w", err)
	}

	companies := map[string]*Company{}

	for i, row := range rows {
		if i == 0 {
			continue
		}
		if len(row) < 3 {
			continue
		}

		cnpj := onlyDigits(row[1])
		name := cleanName(row[2])

		if len(cnpj) != 14 {
			continue
		}
		root := cnpj[:8]

		if companies[root] == nil {
			companies[root] = &Company{Name: name, Root: root}
		}
		if cnpj[8:12] == "0001" {
			companies[root].Name = name
		}
		companies[root].CNPJs = append(companies[root].CNPJs, cnpj)
	}

	return companies, nil
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteByte(byte(r))
		}
	}
	return b.String()
}

func cleanName(name string) string {
	name = strings.TrimSpace(name)

	for _, suffix := range []string{" - MATRIZ", " - FILIAL"} {
		if position := strings.Index(strings.ToUpper(name), suffix); position >= 0 {
			return strings.TrimSpace(name[:position])
		}
	}

	return name
}
