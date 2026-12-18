package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"
)

//go:embed assets/logo-branco.png
var logoPNG []byte

//go:embed page.html
var pageHTML string

var page = template.Must(template.New("page").Parse(pageHTML))

func serveWeb(config Config, address string, instance *Instance, showPage bool) error {
	companies, err := loadCompanies(config.ClientsCSV)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("Não achei a lista de clientes. Abra o Google Drive, espere ele carregar e abra o Portal de novo.\n\n%w", err)
	}
	if err != nil {
		return err
	}

	catalog := newCatalog(companies)
	find := catalog.find

	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if err := page.Execute(w, catalog.sorted()); err != nil {
			log.Println("erro ao montar a página:", err)
		}
	})

	http.HandleFunc("/baixar", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Método não permitido", http.StatusMethodNotAllowed)
			return
		}

		company := find(r.URL.Query().Get("raiz"))
		if company == nil {
			http.Error(w, "Empresa não encontrada", http.StatusNotFound)
			return
		}

		task, err := startDownload(config, company, r.URL.Query().Get("competencia"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}

		respondJSON(w, task)
	})

	http.HandleFunc("/consultar", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Método não permitido", http.StatusMethodNotAllowed)
			return
		}

		company := find(r.URL.Query().Get("raiz"))
		if company == nil {
			http.Error(w, "Empresa não encontrada", http.StatusNotFound)
			return
		}

		task, err := startConsult(config, company)
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}

		respondJSON(w, task)
	})

	http.HandleFunc("/mes", func(w http.ResponseWriter, r *http.Request) {
		company, companyDir, competence, ok := monthRequest(w, r, find)
		if !ok {
			return
		}

		summary := summarizeMonth(companyDir, company.CNPJs, competence)
		remote := remoteNotes(company.Root)
		remote.addCounts(summary, competence)
		addTotals(summary, competence, remote)
		respondJSON(w, summary)
	})

	http.HandleFunc("/conferir", func(w http.ResponseWriter, r *http.Request) {
		company, companyDir, month, ok := monthRequest(w, r, find)
		if !ok {
			return
		}

		notes, err := notesToReview(companyDir, company.CNPJs, month)
		if err == nil {
			var remote []ReviewNote
			remote, err = remoteNotes(company.Root).toReview(month)
			notes = append(notes, remote...)
			sortByIssueDate(notes)
		}
		if err != nil {
			log.Println("erro ao procurar notas para conferir:", err)
			http.Error(w, "Não consegui ler as notas para conferir", http.StatusInternalServerError)
			return
		}

		respondJSON(w, notes)
	})

	http.HandleFunc("/nota", func(w http.ResponseWriter, r *http.Request) {
		serveNote(w, r, find)
	})

	http.HandleFunc("/abrir", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Método não permitido", http.StatusMethodNotAllowed)
			return
		}

		company, companyDir, competence, ok := monthRequest(w, r, find)
		if !ok {
			return
		}

		cnpj := r.URL.Query().Get("cnpj")
		if !slices.Contains(company.CNPJs, cnpj) {
			http.Error(w, "CNPJ não pertence à empresa", http.StatusBadRequest)
			return
		}

		monthDir := filepath.Join(companyDir, cnpj, competence)
		if _, err := os.Stat(monthDir); err != nil {
			http.Error(w, "Nenhuma nota nesse mês", http.StatusNotFound)
			return
		}

		openFolder(monthDir)
		w.WriteHeader(http.StatusNoContent)
	})

	// Empresa ligada no CertiSeguro que não está no CSV entra na lista com o nome do
	// certificado: cliente novo aparece sozinho, sem esperar alguém atualizar o CSV.
	http.HandleFunc("/ativa", func(w http.ResponseWriter, r *http.Request) {
		active := make([]ActiveCompany, 0, 1)
		for _, company := range activeCompanies() {
			catalog.add(company)
			company = catalog.find(company.Root)
			active = append(active, ActiveCompany{Root: company.Root, Name: company.Name, Establishments: len(company.CNPJs)})
		}
		respondJSON(w, active)
	})

	http.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		task := readTask(r.URL.Query().Get("raiz"))
		if task == nil {
			http.Error(w, "Nenhum download para essa empresa", http.StatusNotFound)
			return
		}

		respondJSON(w, task)
	})

	http.HandleFunc("/logo.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(logoPNG)
	})

	if instance != nil {
		return instance.serve(config, showPage)
	}

	url := "http://" + address

	listener, err := net.Listen("tcp", address)
	if err != nil && os.Getenv(updatedEnv) == "1" {
		for attempt := 0; attempt < 30 && err != nil; attempt++ {
			time.Sleep(500 * time.Millisecond)
			listener, err = net.Listen("tcp", address)
		}
	}
	if err != nil {
		running, dialErr := net.DialTimeout("tcp", address, time.Second)
		if dialErr != nil {
			return err
		}
		running.Close()

		if showPage {
			log.Println("Já existe uma instância no ar - abrindo " + url)
			openBrowser(url)
		}
		return nil
	}

	log.Println("servidor no ar em " + url + " - Ctrl+C para encerrar")
	if showPage {
		openBrowser(url)
	}

	return http.Serve(listener, nil)
}

// ActiveCompany é o que o /ativa devolve: o bastante para a página montar a linha
// de uma empresa que ainda não estava nela.
type ActiveCompany struct {
	Root           string `json:"raiz"`
	Name           string `json:"nome"`
	Establishments int    `json:"estab"`
}

func monthRequest(w http.ResponseWriter, r *http.Request, find func(string) *Company) (*Company, string, string, bool) {
	root := r.URL.Query().Get("raiz")
	company := find(root)
	if company == nil {
		http.Error(w, "Empresa não encontrada", http.StatusNotFound)
		return nil, "", "", false
	}

	competence := r.URL.Query().Get("competencia")
	if !validCompetence(competence) {
		http.Error(w, "Mês inválido", http.StatusBadRequest)
		return nil, "", "", false
	}

	task := readTask(root)
	if task == nil || task.Folder == "" {
		http.Error(w, "Baixe a empresa primeiro", http.StatusNotFound)
		return nil, "", "", false
	}

	return company, task.Folder, competence, true
}

func remoteNotes(root string) *RemoteNotes {
	if task := readTask(root); task != nil {
		return task.Remote
	}
	return nil
}

func respondJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(data); err != nil {
		log.Println("erro ao responder JSON:", err)
	}
}

func openBrowser(url string) {
	if err := exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start(); err != nil {
		log.Println("Não consegui abrir o navegador. Acesse " + url + " manualmente.")
	}
}

func openFolder(path string) {
	if err := exec.Command("explorer", path).Start(); err != nil {
		log.Println("Impedido de abrir a pasta:", path)
	}
}
