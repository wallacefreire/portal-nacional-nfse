package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type Task struct {
	Root    string `json:"raiz"`
	Company string `json:"empresa"`
	Status  string `json:"situacao"`
	Saved   int    `json:"salvos"`
	Failed  int    `json:"falhas"`
	Step    int    `json:"etapa"`
	Steps   int    `json:"etapas"`
	Message string `json:"mensagem"`
	Folder  string `json:"pasta"`
	Issue   string `json:"pendencia"`
	Warning string `json:"aviso"`

	Remote *RemoteNotes `json:"-"`
}

var (
	tasksMutex sync.Mutex
	tasks      = map[string]*Task{}
)

func startDownload(config Config, catalog *Catalog, company *Company, competence string) (*Task, error) {
	task, err := reserveTask(company)
	if err != nil {
		return nil, err
	}
	clone := *task
	go func() {
		company := catalog.refreshBranches(config, company)
		runDownload(config, company, task, competence)
	}()
	return &clone, nil
}

// reserveTask garante uma busca por vez, download ou consulta: o ponteiro é um arquivo só e o ADN limita requisições.
func reserveTask(company *Company) (*Task, error) {
	tasksMutex.Lock()
	defer tasksMutex.Unlock()

	for _, running := range tasks {
		if running.Status == "rodando" {
			return nil, fmt.Errorf("Já existe uma busca rodando: %s", running.Company)
		}
	}

	task := &Task{
		Root:    company.Root,
		Company: company.Name,
		Status:  "rodando",
	}
	tasks[company.Root] = task

	return task, nil
}

// savedFolder acha a pasta pela raiz, porque o nome vem do certificado, e deixa as notas por mês de emissão.
func savedFolder(baseDir string, company *Company) (string, error) {
	var found []string
	for _, dir := range subdirs(baseDir) {
		if strings.HasSuffix(filepath.Base(dir), "_"+company.Root) {
			found = append(found, dir)
		}
	}

	if len(found) == 0 {
		return "", errNothingSaved
	}
	if len(found) > 1 {
		return "", fmt.Errorf("Essa empresa tem %d pastas de notas. Clique em Baixar para usar a atual", len(found))
	}

	for _, cnpj := range company.CNPJs {
		cnpjFolder := filepath.Join(found[0], cnpj)
		if _, err := os.Stat(cnpjFolder); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := regroupByIssueMonth(cnpjFolder); err != nil {
			log.Printf("consulta do CNPJ %s: %v", cnpj, err)
			return "", fmt.Errorf("Não consegui organizar as notas por emissão. Feche os arquivos abertos e tente de novo")
		}
	}
	return found[0], nil
}

func runDownload(config Config, company *Company, task *Task, competence string) {
	state, err := loadState(config.StatePath)
	if err != nil {
		finish(task, "erro", 0, 0, "", err.Error())
		return
	}

	result, err := downloadRoot(config, state, company.Root, company.CNPJs, task)
	if err != nil {
		finish(task, "erro", result.Saved, result.Failed, "", err.Error())
		return
	}

	if len(result.Issues) > 0 {
		issue := result.Issues[0]
		task.setIssue(issue.Kind)
		finish(task, "pendente", result.Saved, result.Failed, "", issue.Reason)
		return
	}

	finish(task, "pronto", result.Saved, result.Failed, result.Folder, "")

	if result.Saved > 0 {
		openFolder(folderToOpen(result.Folder, company.CNPJs, competence))
	}
}

func folderToOpen(companyDir string, cnpjs []string, competence string) string {
	if len(cnpjs) != 1 || !validCompetence(competence) {
		return companyDir
	}

	monthDir := filepath.Join(companyDir, cnpjs[0], competence)
	if _, err := os.Stat(monthDir); err != nil {
		return companyDir
	}
	return monthDir
}

func finish(task *Task, status string, saved, failed int, folder, message string) {
	tasksMutex.Lock()
	defer tasksMutex.Unlock()

	task.Folder = folder
	task.Status = status
	task.Saved = saved
	task.Failed = failed
	task.Message = message
}

func (task *Task) progress(saved, failed int) {
	if task == nil {
		return
	}

	tasksMutex.Lock()
	defer tasksMutex.Unlock()

	task.Saved += saved
	task.Failed += failed
}

func (task *Task) startStep(step, steps int) {
	if task == nil {
		return
	}

	tasksMutex.Lock()
	defer tasksMutex.Unlock()

	task.Step = step
	task.Steps = steps
}

func (task *Task) setIssue(kind string) {
	tasksMutex.Lock()
	defer tasksMutex.Unlock()
	task.Issue = kind
}

func downloadRunning() bool {
	tasksMutex.Lock()
	defer tasksMutex.Unlock()

	for _, task := range tasks {
		if task.Status == "rodando" {
			return true
		}
	}
	return false
}

func readTask(root string) *Task {
	tasksMutex.Lock()
	defer tasksMutex.Unlock()

	task := tasks[root]
	if task == nil {
		return nil
	}

	clone := *task
	return &clone
}
