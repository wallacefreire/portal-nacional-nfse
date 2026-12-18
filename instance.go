package main

import (
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const errSharingViolation = syscall.Errno(32)

// Instance é o Portal de uma pessoa numa máquina usada por várias ao mesmo tempo.
// A trava é um arquivo no perfil dela, aberto sem compartilhamento: o Windows o solta sozinho quando o processo morre.
type Instance struct {
	dir      string
	lock     syscall.Handle
	lastPort int
}

func instanceDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("não consegui descobrir a pasta do perfil: %w", err)
	}
	return filepath.Join(base, "PortalNacional"), nil
}

func portFile(dir string) string {
	return filepath.Join(dir, "porta.txt")
}

// lockInstance devolve nil, sem erro, quando a pessoa já tem um Portal aberto.
func lockInstance(dir string, attempts int) (*Instance, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("não consegui criar a pasta %s: %w", dir, err)
	}

	path, err := syscall.UTF16PtrFromString(filepath.Join(dir, "instancia.lock"))
	if err != nil {
		return nil, err
	}

	for attempt := 1; ; attempt++ {
		lock, err := syscall.CreateFile(path, syscall.GENERIC_WRITE, 0, nil,
			syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
		if err == nil {
			// Apagar aqui garante que, com a trava presa, o arquivo só existe se a porta já está aberta.
			// Uma porta velha pode já ser do Portal de outra pessoa.
			lastPort := readPort(dir)
			if err := os.Remove(portFile(dir)); err != nil && !errors.Is(err, os.ErrNotExist) {
				syscall.CloseHandle(lock)
				return nil, fmt.Errorf("não consegui apagar a porta antiga: %w", err)
			}
			return &Instance{dir: dir, lock: lock, lastPort: lastPort}, nil
		}
		if !errors.Is(err, errSharingViolation) {
			return nil, fmt.Errorf("não consegui criar a trava do programa: %w", err)
		}
		if attempt >= attempts {
			return nil, nil
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func readPort(dir string) int {
	data, err := os.ReadFile(portFile(dir))
	if err != nil {
		return 0
	}
	port, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || port < 1 || port > 65535 {
		return 0
	}
	return port
}

// waitForPort espera a instância que está com a trava abrir a porta; devolve 0 se não abrir a tempo.
func waitForPort(dir string, limit time.Duration) int {
	deadline := time.Now().Add(limit)
	for {
		if port := readPort(dir); port != 0 || time.Now().After(deadline) {
			return port
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// listen repete a última porta quando dá, para a aba aberta e o tema sobreviverem ao reinício.
func (instance *Instance) listen() (net.Listener, int, error) {
	var listener net.Listener
	err := errors.New("sem porta anterior")
	if instance.lastPort != 0 {
		listener, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", instance.lastPort))
	}
	if err != nil {
		listener, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		return nil, 0, fmt.Errorf("não consegui abrir uma porta: %w", err)
	}

	port := listener.Addr().(*net.TCPAddr).Port
	if err := os.WriteFile(portFile(instance.dir), []byte(strconv.Itoa(port)), 0o644); err != nil {
		listener.Close()
		return nil, 0, fmt.Errorf("não consegui registrar a porta: %w", err)
	}
	return listener, port, nil
}

func (instance *Instance) serve(config Config, showPage bool) error {
	listener, port, err := instance.listen()
	if err != nil {
		return err
	}

	url := localURL(port)
	log.Println("servidor no ar em " + url)

	go keepAnnouncing(config.Doctracker, windowsUser(), port)

	if showPage {
		openBrowser(url)
	}
	return http.Serve(listener, nil)
}

func showRunningInstance(dir string) {
	port := waitForPort(dir, 15*time.Second)
	if port == 0 {
		showError("O Portal ainda está abrindo. Espere um pouco e tente de novo.")
		return
	}
	log.Println("Já existe uma instância no ar - abrindo " + localURL(port))
	openBrowser(localURL(port))
}

// localURL usa localhost, o mesmo endereço do link do doctracker: o tema fica salvo por endereço.
func localURL(port int) string {
	return fmt.Sprintf("http://localhost:%d", port)
}

func windowsUser() string {
	name := os.Getenv("USERNAME")
	if current, err := user.Current(); err == nil {
		name = current.Username
	}
	return withoutDomain(name)
}

func withoutDomain(name string) string {
	return name[strings.LastIndex(name, `\`)+1:]
}
