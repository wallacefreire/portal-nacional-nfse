package main

import (
	"fmt"
	"log"
	"os"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type fileAndScreen struct {
	file *os.File
}

func (writer fileAndScreen) Write(line []byte) (int, error) {
	os.Stdout.Write(line)
	return writer.file.Write(line)
}

const maxLogSize = 5 << 20

func startLog() {
	path := besideExe("portalnacional.log")

	if info, err := os.Stat(path); err == nil && info.Size() > maxLogSize {
		os.Rename(path, path+".old")
	}

	file, err := os.OpenFile(path,
		os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}

	log.SetOutput(fileAndScreen{file})
}

func main() {
	startLog()

	config, err := loadConfig(findConfig())
	if err != nil {
		fatal("Erro ao carregar a configuração: ", err)
	}

	config, err = applyDefaults(config)
	if err != nil {
		fatal(err)
	}

	retired, err := retireOldLayout(config, time.Now())
	if err != nil {
		fatal(err)
	}
	if retired != "" {
		log.Println("Notas no formato antigo guardadas em " + retired + " - o download começa do zero no formato novo")
	}

	if len(os.Args) == 1 || os.Args[1] == "--tela" || os.Args[1] == backgroundFlag {
		background := len(os.Args) > 1 && os.Args[1] == backgroundFlag

		var instance *Instance
		if config.Doctracker != "" {
			dir, err := instanceDir()
			if err != nil {
				fatal(err)
			}

			attempts := 1
			if os.Getenv(updatedEnv) == "1" {
				attempts = 30
			}
			instance, err = lockInstance(dir, attempts)
			if err != nil {
				fatal(err)
			}
			if instance == nil {
				if !background {
					showRunningInstance(dir)
				}
				return
			}
		}

		if background {
			config = waitForDrive(config, 3*time.Minute)
		}
		registerAutostart()
		go watchForUpdates(config)
		if err := serveWeb(config, config.Address, instance, !background); err != nil {
			fatal(err)
		}
		return
	}

	if len(os.Args) > 1 && os.Args[1] == "--scan" {
		scanCertificates(config.CertificatesDir)
		return
	}

	if len(os.Args) > 1 && os.Args[1] == "--cert" {
		root := os.Args[2]
		path, password, err := findCertificate(config.CertificatesDir, root)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println("Certificado:", path)
		fmt.Println("Senha......:", password)
		return
	}

	if len(os.Args) > 2 && os.Args[1] == "--resetar" {
		target := os.Args[2]

		state, err := loadState(config.StatePath)
		if err != nil {
			log.Fatal("Erro ao ler o arquivo de controle: ", err)
		}

		deleted := 0
		for cnpj, nsu := range state {
			if strings.HasPrefix(cnpj, target) {
				fmt.Printf(" %s estava no NSU %d\n", cnpj, nsu)
				delete(state, cnpj)
				deleted++
			}
		}

		if deleted == 0 {
			fmt.Printf("Nada encontrado no controle para %s\n", target)
			return
		}

		if err := saveState(config.StatePath, state); err != nil {
			log.Fatal(err)
		}

		fmt.Printf("\n%d ponteiro(s) apagado(s) - a proxima execucao baixa tudo de novo.\n", deleted)
		return
	}

	if len(os.Args) > 1 && os.Args[1] == "--todas" {
		companies, err := loadCompanies(config.ClientsCSV)
		if err != nil {
			log.Fatal("Erro ao ler o CSV de clientes: ", err)
		}

		roots := make([]string, 0, len(companies))
		for root := range companies {
			roots = append(roots, root)
		}
		sort.Strings(roots)

		if len(os.Args) > 2 {
			limit, err := strconv.Atoi(os.Args[2])
			if err != nil || limit < 1 {
				log.Fatalf("Limite inválido: %q", os.Args[2])
			}
			if limit < len(roots) {
				roots = roots[:limit]
			}
		}

		state, err := loadState(config.StatePath)
		if err != nil {
			log.Fatal("Erro ao ler o arquivo de controle: ", err)
		}

		var total Result

		for i, root := range roots {
			if i > 0 {
				time.Sleep(2 * time.Second)
			}

			fmt.Printf("\n[%d/%d]", i+1, len(roots))

			result, err := downloadRoot(config, state, root, companies[root].CNPJs, nil)
			total.Saved += result.Saved
			total.Failed += result.Failed
			total.Issues = append(total.Issues, result.Issues...)

			if err != nil {
				log.Printf("PARANDO: %v", err)
				break
			}
		}

		fmt.Printf("\n===== RESUMO =====\n")
		fmt.Printf("Empresas processadas: %d\n", len(roots))
		fmt.Printf("Documentos salvos...: %d\n", total.Saved)
		fmt.Printf("Documentos com falha: %d\n", total.Failed)
		fmt.Printf("Empresas com erro...: %d\n", len(total.Issues))

		for _, issue := range total.Issues {
			fmt.Printf("  [%s] %s %s - %s\n", issue.Kind, issue.Root, issue.Name, issue.Reason)
		}
		return
	}

	if len(os.Args) > 2 && os.Args[1] == "--empresa" {
		root := os.Args[2]

		var cnpjs []string
		if len(os.Args) > 3 {
			cnpjs = os.Args[3:]
		} else {
			companies, err := loadCompanies(config.ClientsCSV)
			if err != nil {
				log.Fatal("Erro ao ler o CSV de clientes: ", err)
			}

			company := companies[root]
			if company == nil {
				log.Fatalf("Raiz %s não está no CSV. Informe os CNPJs na mão :\n -- empresa %s <cnpj> <cnpj>", root, root)
			}
			cnpjs = company.CNPJs
		}

		state, err := loadState(config.StatePath)
		if err != nil {
			log.Fatal("Erro ao ler o arquivo de controle: ", err)
		}

		result, err := downloadRoot(config, state, root, cnpjs, nil)
		if err != nil {
			log.Fatalf("Raiz %s: %v", root, err)
		}

		fmt.Printf("\nTotal da raiz %s: %d salvos, %d falhas\n", root, result.Saved, result.Failed)
		for _, issue := range result.Issues {
			fmt.Printf("  PENDENTE [%s] %s\n", issue.Kind, issue.Reason)
		}
		return
	}

	certPath := os.Args[1]
	certPassword := os.Args[2]

	clientCertificate, companyCertificate, err := loadCertificate(certPath, certPassword, config.ConvertedDir)
	if err != nil {
		log.Fatal("Erro ao carregar o certificado: ", err)
	}

	fmt.Println("Empresa..:", companyCertificate.Subject.CommonName)
	fmt.Println("Validade.:", companyCertificate.NotAfter.Format("02/01/2006"))

	if time.Now().After(companyCertificate.NotAfter) {
		fmt.Println("Certificado expirado!")
	}

	httpClient := newHTTPClient(clientCertificate)
	commonNameParts := strings.Split(companyCertificate.Subject.CommonName, ":")
	companyCNPJ := commonNameParts[len(commonNameParts)-1]

	targetCNPJ := companyCNPJ
	if len(os.Args) > 3 {
		targetCNPJ = os.Args[3]
	}

	fmt.Println("Consultando:", targetCNPJ)

	companyName := strings.TrimSpace(commonNameParts[0])

	statePath := config.StatePath
	state, err := loadState(statePath)
	if err != nil {
		log.Fatal("Erro ao ler o arquivo de controle", err)
	}

	if _, _, err := downloadCNPJ(httpClient, config, state, companyName, targetCNPJ, nil); err != nil {
		log.Fatal("Erro ao baixar: ", err)
	}
}

func fatal(message ...any) {
	text := fmt.Sprint(message...)

	log.Println(text)
	showError(text)

	os.Exit(1)
}

func showError(text string) {
	user32 := syscall.NewLazyDLL("user32.dll")
	messageBox := user32.NewProc("MessageBoxW")

	title, _ := syscall.UTF16PtrFromString("NFS-e")
	body, _ := syscall.UTF16PtrFromString(text)

	messageBox.Call(0,
		uintptr(unsafe.Pointer(body)),
		uintptr(unsafe.Pointer(title)),
		0x10)
}
