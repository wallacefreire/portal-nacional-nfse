package main

import (
	"encoding/csv"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

type Company struct {
	Name  string
	Root  string
	CNPJs []string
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

// Catalog é a lista de empresas da tela: a do CSV, mais as que forem ligadas no CertiSeguro
// sem estar nele. As rotas leem enquanto o /ativa acrescenta, por isso o mutex.
type Catalog struct {
	mu        sync.RWMutex
	companies map[string]*Company
}

func newCatalog(companies map[string]*Company) *Catalog {
	return &Catalog{companies: companies}
}

func (c *Catalog) find(root string) *Company {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.companies[root]
}

// add acrescenta a empresa se a raiz ainda não existe. A do CSV sempre ganha: ela tem as filiais.
func (c *Catalog) add(company *Company) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.companies[company.Root] == nil {
		c.companies[company.Root] = company
	}
}

// sorted devolve as empresas em ordem de nome, que é a ordem da tela.
func (c *Catalog) sorted() []*Company {
	c.mu.RLock()
	list := make([]*Company, 0, len(c.companies))
	for _, company := range c.companies {
		list = append(list, company)
	}
	c.mu.RUnlock()
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list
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
