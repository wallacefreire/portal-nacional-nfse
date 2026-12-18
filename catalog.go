package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"
)

// Catalog é a lista de empresas da tela, guardada em empresas.json ao lado do nsu.json.
// Ela nasce do Clientes.csv uma única vez e depois cresce sozinha: a empresa ligada no
// CertiSeguro entra com o nome do certificado, e as filiais vêm do ADN (branches.go).
// As rotas leem enquanto o /ativa e o download acrescentam, por isso o mutex.
type Catalog struct {
	mu        sync.RWMutex
	companies map[string]*Company
	path      string // vazio nos testes: não grava
}

func newCatalog(companies map[string]*Company) *Catalog {
	return &Catalog{companies: companies}
}

func catalogPath(config Config) string {
	return filepath.Join(filepath.Dir(config.StatePath), "empresas.json")
}

func catalogExists(config Config) bool {
	_, err := os.Stat(catalogPath(config))
	return err == nil
}

// openCatalog lê o empresas.json. Se ele ainda não existe, importa o Clientes.csv e grava,
// e daí em diante o CSV não é mais lido.
func openCatalog(config Config) (*Catalog, error) {
	path := catalogPath(config)

	data, err := os.ReadFile(path)
	if err == nil {
		var list []*Company
		if err := json.Unmarshal(data, &list); err != nil {
			return nil, fmt.Errorf("erro ao interpretar a lista de empresas %s: %w", path, err)
		}
		catalog := &Catalog{companies: map[string]*Company{}, path: path}
		for _, company := range list {
			catalog.companies[company.Root] = company
		}
		return catalog, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("lendo a lista de empresas %s: %w", path, err)
	}

	companies := map[string]*Company{}
	if config.ClientsCSV != "" {
		companies, err = loadCompanies(config.ClientsCSV)
		if err != nil {
			return nil, err
		}
	}
	catalog := &Catalog{companies: companies, path: path}
	catalog.mu.Lock()
	defer catalog.mu.Unlock()
	if err := catalog.save(); err != nil {
		return nil, err
	}
	log.Printf("lista de empresas criada em %s com %d empresas do CSV; o CSV não será mais lido", path, len(companies))
	return catalog, nil
}

// save grava com escrita atômica, como o nsu.json. Quem chama segura o mutex.
func (c *Catalog) save() error {
	if c.path == "" {
		return nil
	}
	list := make([]*Company, 0, len(c.companies))
	for _, company := range c.companies {
		list = append(list, company)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Root < list[j].Root })

	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return fmt.Errorf("erro ao gerar a lista de empresas: %w", err)
	}
	temp := c.path + ".tmp"
	if err := os.WriteFile(temp, data, 0o644); err != nil {
		return fmt.Errorf("erro ao gravar a lista de empresas: %w", err)
	}
	if err := os.Rename(temp, c.path); err != nil {
		return fmt.Errorf("erro ao gravar a lista de empresas: %w", err)
	}
	return nil
}

func (c *Catalog) find(root string) *Company {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.companies[root]
}

// add acrescenta a empresa se a raiz ainda não existe. A que já está na lista sempre ganha:
// ela pode ter filiais que o certificado não conhece.
func (c *Catalog) add(company *Company) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.companies[company.Root] != nil {
		return
	}
	c.companies[company.Root] = company
	if err := c.save(); err != nil {
		log.Println(err)
	}
}

// addBranches junta os CNPJs achados aos que a empresa já tinha (nunca tira nenhum) e,
// se a busca terminou sem erro, anota a hora. Devolve a empresa atualizada.
func (c *Catalog) addBranches(root string, found []string, checked time.Time) *Company {
	c.mu.Lock()
	defer c.mu.Unlock()

	current := c.companies[root]
	if current == nil {
		return nil
	}
	updated := *current
	updated.CNPJs = slices.Clone(current.CNPJs)
	for _, cnpj := range found {
		if !slices.Contains(updated.CNPJs, cnpj) {
			updated.CNPJs = append(updated.CNPJs, cnpj)
		}
	}
	slices.Sort(updated.CNPJs)
	if !checked.IsZero() {
		updated.BranchesChecked = checked
	}
	c.companies[root] = &updated
	if err := c.save(); err != nil {
		log.Println(err)
	}
	return &updated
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
